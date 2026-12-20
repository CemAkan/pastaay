package guard

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/CemAkan/pastaay/pkg/config"
)

type PlanResult struct {
	TotalRisk float64  `json:"total_risk"`
	Status    string   `json:"status"`
	Issues    []string `json:"issues"`
	Score     int      `json:"score"`
}

func isGlobalScope(target string) bool {
	t := strings.TrimSpace(target)
	return strings.EqualFold(t, "all") || strings.EqualFold(t, "database") || t == "*" || t == "/*" || t == ""
}

func isActivePolicy(p *config.Policy) bool {
	return p.LatencyChance > 0 || p.ErrorChance > 0 || p.DropConnection || p.RAMChunkMB > 0 || p.ThrottleThreshold > 0
}

func scopeKey(p *config.Policy) string {
	proto := strings.ToLower(p.Type)
	if proto == "redis" {
		if verb, key, ok := strings.Cut(p.Target, ":"); ok {
			return proto + ":" + strings.ToLower(verb) + ":" + key
		}
	}
	return proto + ":" + strings.ToLower(strings.TrimSpace(p.Target))
}

// Count collisions before scoring so each rule on a target gets the same weight.
func Analyze(cfg *config.PastaayConfig) PlanResult {
	res := PlanResult{Issues: make([]string, 0)}

	if cfg == nil || len(cfg.Policies) == 0 {
		return PlanResult{Status: "SAFE", Score: 0, TotalRisk: 0.0, Issues: []string{}}
	}

	systemSurvival := 1.0
	if !cfg.EnableDefaultIgnored {
		res.Issues = append(res.Issues, "CORE GUARD DISABLED: System base vulnerability increased.")
		systemSurvival *= (1.0 - 0.15)
	}

	counts := make(map[string]int, len(cfg.Policies))
	firstOwner := make(map[string]string, len(cfg.Policies))
	for i := range cfg.Policies {
		p := &cfg.Policies[i]
		if !isActivePolicy(p) {
			continue
		}
		key := scopeKey(p)
		counts[key]++
		if _, ok := firstOwner[key]; !ok {
			firstOwner[key] = p.Name
		} else {
			res.Issues = append(res.Issues, fmt.Sprintf("[%s] Collision: Overlaps with '%s'. Cascading failure probability increased.", p.Name, firstOwner[key]))
		}
	}

	policyRisks := make([]float64, 0, len(cfg.Policies))
	for i := range cfg.Policies {
		p := &cfg.Policies[i]
		if !isActivePolicy(p) {
			continue
		}

		scopeWeight := 0.4
		if isGlobalScope(p.Target) {
			scopeWeight = 1.0
			res.Issues = append(res.Issues, fmt.Sprintf("[%s] Global Target: Exposes entire '%s' infrastructure layer.", p.Name, p.Type))
		} else {
			key := scopeKey(p)
			if c := counts[key]; c > 1 {
				scopeWeight = math.Min(1.0, 0.4+0.2*float64(c-1))
			}
		}

		maxSeverity := 0.0
		if p.DropConnection {
			maxSeverity = math.Max(maxSeverity, 1.0)
			res.Issues = append(res.Issues, fmt.Sprintf("[%s] Hard TCP Drop: Triggers immediate network circuit-breakers.", p.Name))
		}
		if p.ErrorChance > 0 {
			maxSeverity = math.Max(maxSeverity, p.ErrorChance)
		}
		if p.LatencyChance > 0 {
			latMultiplier := 0.3
			if p.LatencyDuration >= 5*time.Second {
				latMultiplier = 1.0
				res.Issues = append(res.Issues, fmt.Sprintf("[%s] 5s+ Timeout: Causes severe thread-pool exhaustion.", p.Name))
			} else if p.LatencyDuration >= 1*time.Second {
				latMultiplier = 0.6
			}
			maxSeverity = math.Max(maxSeverity, p.LatencyChance*latMultiplier)
		}
		if strings.EqualFold(strings.TrimSpace(p.Type), "resource") {
			resSeverity := 0.0
			if p.RAMChunkMB >= 1024 {
				resSeverity = 0.9
				res.Issues = append(res.Issues, fmt.Sprintf("[%s] OOM Risk: >1GB physical RAM allocation detected.", p.Name))
			} else if p.RAMChunkMB >= 256 {
				resSeverity = 0.5
			} else if p.RAMChunkMB > 0 {
				resSeverity = 0.2
			}
			if p.ThrottleThreshold >= 100000 {
				resSeverity = math.Max(resSeverity, 0.8)
				res.Issues = append(res.Issues, fmt.Sprintf("[%s] CPU Lock: High cryptographic throttle ceiling.", p.Name))
			} else if p.ThrottleThreshold > 0 {
				resSeverity = math.Max(resSeverity, 0.4)
			}
			maxSeverity = math.Max(maxSeverity, resSeverity)
		}

		policyRisks = append(policyRisks, math.Min(0.95, maxSeverity*scopeWeight))
	}

	sort.Float64s(policyRisks)
	for _, r := range policyRisks {
		systemSurvival *= (1.0 - r)
	}

	finalRisk := 1.0 - systemSurvival
	res.TotalRisk = finalRisk
	res.Score = int(math.Floor(finalRisk*100.0 + 1e-12))

	switch {
	case res.Score >= 75:
		res.Status = "CRITICAL"
	case res.Score >= 50:
		res.Status = "HIGH"
	case res.Score >= 25:
		res.Status = "ELEVATED"
	default:
		res.Status = "SAFE"
	}

	return res
}
