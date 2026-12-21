package config

import (
	"log"
	"maps"
	"math"
	"net/textproto"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Warmup is relative to manager startup. Reloads may extend it.
type snapshot struct {
	cfg            *PastaayConfig
	typedPolicies  map[string][]Policy
	ignoredUpper   map[string][]string
	ignoreRootHTTP bool
	hasAnyShields  bool
	warmupDone     atomic.Bool
}

type Manager struct {
	mu           sync.Mutex
	snap         atomic.Pointer[snapshot]
	startTime    time.Time
	sensorStatus sync.Map // map[string]string
}

func NewManager(initialConfig *PastaayConfig) *Manager {
	m := &Manager{startTime: time.Now()}
	empty := &snapshot{
		typedPolicies: make(map[string][]Policy),
		ignoredUpper:  make(map[string][]string),
	}
	empty.warmupDone.Store(true)
	m.snap.Store(empty)
	if initialConfig != nil {
		m.Update(initialConfig)
	}
	return m
}

func (m *Manager) SetSensorStatus(name, status string) {
	m.sensorStatus.Store(name, status)
}

func (m *Manager) GetSensorStatuses() map[string]string {
	res := make(map[string]string)
	m.sensorStatus.Range(func(k, v interface{}) bool {
		ks, kok := k.(string)
		vs, vok := v.(string)
		if kok && vok {
			res[ks] = vs
		}
		return true
	})
	return res
}

func canonicalFloat64Bits(v float64) uint64 {
	if math.IsNaN(v) {
		return 0x7FF8000000000001
	}
	if v == 0 {
		return 0
	}
	return math.Float64bits(v)
}

func generateStableHash(p *Policy) uint64 {
	const prime uint64 = 1099511628211
	var h uint64 = 14695981039346656037
	sep := func() { h *= prime }

	for _, s := range []string{p.Name, p.Target, p.Type, p.ErrorBody, p.StreamRollMode} {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= prime
		}
		sep()
	}

	if p.DropConnection {
		h ^= 1
	}
	h *= prime

	h ^= uint64(p.ThrottleThreshold)
	h *= prime
	h ^= uint64(p.RAMChunkMB)
	h *= prime
	h ^= uint64(p.RAMInterval)
	h *= prime
	h ^= uint64(p.LatencyDuration)
	h *= prime
	h ^= uint64(p.ErrorCode)
	h *= prime
	h ^= canonicalFloat64Bits(p.LatencyChance)
	h *= prime
	h ^= canonicalFloat64Bits(p.ErrorChance)
	h *= prime

	if len(p.MatchHeaders) > 0 {
		keys := make([]string, 0, len(p.MatchHeaders))
		for k := range p.MatchHeaders {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := p.MatchHeaders[k]
			for i := 0; i < len(k); i++ {
				h ^= uint64(k[i])
				h *= prime
			}
			sep()
			for i := 0; i < len(v); i++ {
				h ^= uint64(v[i])
				h *= prime
			}
			sep()
		}
	}
	return h
}

// Update validates and atomically swaps an immutable configuration snapshot without mutating caller slices.
func (m *Manager) Update(newCfg *PastaayConfig) {
	m.mu.Lock()
	defer m.mu.Unlock()

	newSnap := &snapshot{
		typedPolicies: make(map[string][]Policy),
		ignoredUpper:  make(map[string][]string),
	}

	if newCfg == nil {
		newSnap.warmupDone.Store(true)
		m.snap.Store(newSnap)
		return
	}

	if err := newCfg.Validate(); err != nil {
		log.Printf("[Pastaay-Config] Update rejected: %v", err)
		return
	}

	addShield := func(proto, item string) {
		pk := strings.ToLower(strings.TrimSpace(proto))
		raw := strings.TrimSpace(item)
		if raw == "" {
			return
		}
		if pk == "http" && raw == "/" {
			newSnap.ignoreRootHTTP = true
			newSnap.hasAnyShields = true
			return
		}
		norm := strings.TrimLeft(strings.ToUpper(raw), "/")
		if norm != "" {
			newSnap.ignoredUpper[pk] = append(newSnap.ignoredUpper[pk], norm)
			newSnap.hasAnyShields = true
		}
	}

	if newCfg.EnableDefaultIgnored {
		for proto, list := range DefaultProtectedCommands {
			for _, item := range list {
				addShield(proto, item)
			}
		}
	}
	for proto, list := range newCfg.IgnoredCommands {
		for _, item := range list {
			addShield(proto, item)
		}
	}

	cfgCopy := cloneConfig(newCfg)

	for i := range cfgCopy.Policies {
		p := &cfgCopy.Policies[i]
		if !strings.EqualFold(p.Type, "redis") {
			p.Target = strings.TrimSpace(p.Target)
		}
		p.CompiledRegex = nil
		p.FastWordTarget = ""
		p.CanonicalHeaders = nil
		p.IsWildcard = false
		p.WildcardPrefix = ""

		if p.Target == "*" || (strings.EqualFold(p.Type, "http") && p.Target == "/*") {
			p.Target = "all"
		}

		label := p.Target
		if strings.EqualFold(p.Type, "redis") {
			label, _, _ = strings.Cut(label, ":")
		}
		tag := p.Type + ":" + label
		if len(tag) > 64 {
			tag = tag[:61] + "..."
		}
		p.MetricTag = tag

		if strings.HasSuffix(p.Target, "*") && len(p.Target) > 1 {
			p.IsWildcard = true
			p.WildcardPrefix = strings.ToUpper(p.Target[:len(p.Target)-1])
		}

		if strings.EqualFold(p.Type, "sql") && !strings.EqualFold(p.Target, "ALL") && !strings.EqualFold(p.Target, "DATABASE") {
			targetPattern := p.Target
			isAlphaNum := true
			for _, char := range targetPattern {
				if !((char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '_') {
					isAlphaNum = false
					break
				}
			}
			if isAlphaNum {
				p.FastWordTarget = strings.ToUpper(targetPattern)
				targetPattern = `\b` + targetPattern + `\b`
			}
			re, err := regexp.Compile(`(?i)` + targetPattern)
			if err != nil {
				log.Printf("[Pastaay-Config] WARN: policy %q target regex compile failed: %v", p.Name, err)
			} else {
				p.CompiledRegex = re
			}
		}

		if len(p.MatchHeaders) > 0 {
			p.CanonicalHeaders = make(map[string]string, len(p.MatchHeaders))
			for hk, hv := range p.MatchHeaders {
				p.CanonicalHeaders[textproto.CanonicalMIMEHeaderKey(hk)] = hv
			}
		}

		p.PolicyHash = generateStableHash(p)
	}

	newSnap.cfg = cfgCopy
	for _, p := range cfgCopy.Policies {
		key := strings.ToLower(p.Type)
		newSnap.typedPolicies[key] = append(newSnap.typedPolicies[key], p)
	}

	if cfgCopy.WarmupDuration <= 0 || time.Since(m.startTime) >= cfgCopy.WarmupDuration {
		newSnap.warmupDone.Store(true)
	}
	m.snap.Store(newSnap)
}

// GetActivePolicies returns a shared, read-only slice.
func (m *Manager) GetActivePolicies(policyType string) []Policy {
	s := m.snap.Load()
	if s == nil {
		return nil
	}
	if s.cfg != nil && s.cfg.WarmupDuration > 0 && !s.warmupDone.Load() {
		if time.Since(m.startTime) < s.cfg.WarmupDuration {
			return nil
		}
		s.warmupDone.Store(true)
	}
	return s.typedPolicies[strings.ToLower(policyType)]
}

// HasPrefixFoldASCII checks whether s begins with upperPrefix (ASCII case-insensitive).
func HasPrefixFoldASCII(s, upperPrefix string) bool {
	if len(s) < len(upperPrefix) {
		return false
	}
	for i := 0; i < len(upperPrefix); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c != upperPrefix[i] {
			return false
		}
	}
	return true
}

func isWordByteASCII(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// matchShieldBoundary enforces protocol-appropriate token/segment boundaries after a prefix match.
func matchShieldBoundary(protoLower, s, shieldUpper string) bool {
	if !HasPrefixFoldASCII(s, shieldUpper) {
		return false
	}
	if len(s) == len(shieldUpper) {
		return true
	}
	lastShield := shieldUpper[len(shieldUpper)-1]
	if lastShield == '/' || lastShield == '.' || lastShield == '_' || lastShield == ':' {
		return true
	}
	next := s[len(shieldUpper)]
	switch protoLower {
	case "http", "grpc":
		return next == '/' || next == '?'
	case "sql", "redis", "mongo":
		return !isWordByteASCII(next)
	default:
		return next == '/' || next == '.' || next == ':'
	}
}

// ContainsWordFoldASCII matches an ASCII identifier token at word boundaries.
func ContainsWordFoldASCII(s, upperWord string) bool {
	n, m := len(s), len(upperWord)
	if m == 0 || n < m {
		return false
	}
	for i := 0; i <= n-m; i++ {
		c0 := s[i]
		if c0 >= 'a' && c0 <= 'z' {
			c0 -= 'a' - 'A'
		}
		if c0 != upperWord[0] {
			continue
		}
		if i > 0 && isWordByteASCII(s[i-1]) {
			continue
		}
		if i+m < n && isWordByteASCII(s[i+m]) {
			continue
		}
		if HasPrefixFoldASCII(s[i:], upperWord) {
			return true
		}
	}
	return false
}

// TrimSQL trims outer whitespace/parens/semicolons and reports whether SQL comments/literals exist.
func TrimSQL(cmd string) (trimmed string, needsFullLexer bool) {
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if c == '\'' || c == '"' {
			return "", true
		}
		if i+1 < len(cmd) && ((c == '-' && cmd[i+1] == '-') || (c == '/' && cmd[i+1] == '*')) {
			return "", true
		}
	}
	return strings.Trim(cmd, " \r\n\t;()"), false
}

// CleanSQLCommand removes comments outside quoted strings.
func CleanSQLCommand(cmd string) string {
	if cmd == "" {
		return ""
	}
	var result strings.Builder
	result.Grow(len(cmd))
	inString := false
	var stringChar byte
	for i := 0; i < len(cmd); i++ {
		char := cmd[i]
		if inString {
			result.WriteByte(char)
			if char == stringChar {
				if i+1 < len(cmd) && cmd[i+1] == stringChar {
					i++
					result.WriteByte(cmd[i])
					continue
				}
				isEscaped := false
				for j := i - 1; j >= 0 && cmd[j] == '\\'; j-- {
					isEscaped = !isEscaped
				}
				if !isEscaped {
					inString = false
				}
			}
			continue
		}
		if char == '\'' || char == '"' {
			inString = true
			stringChar = char
			result.WriteByte(char)
			continue
		}
		if char == '-' && i+1 < len(cmd) && cmd[i+1] == '-' {
			for i < len(cmd) && cmd[i] != '\n' {
				i++
			}
			result.WriteByte(' ')
			continue
		}
		if char == '/' && i+1 < len(cmd) && cmd[i+1] == '*' {
			endIdx := strings.Index(cmd[i+2:], "*/")
			if endIdx != -1 {
				i += endIdx + 3
				result.WriteByte(' ')
				continue
			}
		}
		result.WriteByte(char)
	}
	clean := strings.Trim(result.String(), " \r\n\t;()")
	return strings.ToUpper(clean)
}

func (m *Manager) IsCleanCommandIgnored(protocol string, cleanCmd string) bool {
	s := m.snap.Load()
	if s == nil || !s.hasAnyShields {
		return false
	}
	pk := strings.ToLower(protocol)
	shields := s.ignoredUpper[pk]
	for _, p := range shields {
		if matchShieldBoundary(pk, cleanCmd, p) {
			return true
		}
	}
	return false
}

func (m *Manager) IsCommandIgnored(protocol, cmd string) bool {
	s := m.snap.Load()
	if s == nil || !s.hasAnyShields {
		return false
	}
	pk := strings.ToLower(protocol)
	if pk == "sql" {
		shields := s.ignoredUpper["sql"]
		if len(shields) == 0 {
			return false
		}
		if fast, needsLex := TrimSQL(cmd); !needsLex {
			for _, p := range shields {
				if matchShieldBoundary("sql", fast, p) {
					return true
				}
			}
			return false
		}
		cleaned := CleanSQLCommand(cmd)
		for _, p := range shields {
			if matchShieldBoundary("sql", cleaned, p) {
				return true
			}
		}
		return false
	}
	i := 0
	for i < len(cmd) && (cmd[i] == ' ' || cmd[i] == '\t' || cmd[i] == '/') {
		i++
	}
	trimmed := cmd[i:]
	if trimmed == "" {
		return pk == "http" && s.ignoreRootHTTP
	}
	shields := s.ignoredUpper[pk]
	for _, p := range shields {
		if matchShieldBoundary(pk, trimmed, p) {
			return true
		}
	}
	return false
}

func (m *Manager) GetRawConfig() *PastaayConfig {
	s := m.snap.Load()
	if s == nil || s.cfg == nil {
		return nil
	}
	return cloneConfig(s.cfg)
}

func cloneConfig(cfg *PastaayConfig) *PastaayConfig {
	cp := *cfg
	cp.IgnoredCommands = maps.Clone(cfg.IgnoredCommands)
	for proto, commands := range cp.IgnoredCommands {
		cp.IgnoredCommands[proto] = slices.Clone(commands)
	}
	cp.Policies = slices.Clone(cfg.Policies)
	for i := range cp.Policies {
		p := &cp.Policies[i]
		p.MatchHeaders = maps.Clone(p.MatchHeaders)
		p.CanonicalHeaders = maps.Clone(p.CanonicalHeaders)
		if p.CompiledRegex != nil {
			p.CompiledRegex = p.CompiledRegex.Copy()
		}
	}
	return &cp
}
