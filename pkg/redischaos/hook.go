package redischaos

import (
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"strings"
	"time"

	"github.com/CemAkan/pastaay/pkg/config"
	"github.com/CemAkan/pastaay/pkg/metrics"
	"github.com/CemAkan/pastaay/pkg/telemetry"
	"github.com/CemAkan/pastaay/pkg/tracing"
	"github.com/redis/go-redis/v9"
)

type ChaosHook struct {
	mgr *config.Manager
}

func NewChaosHook(mgr *config.Manager) *ChaosHook {
	return &ChaosHook{mgr: mgr}
}

func matches(target string, cmd redis.Cmder) bool {
	verb, key, scoped := strings.Cut(target, ":")
	if !scoped {
		return strings.EqualFold(verb, "all") || strings.EqualFold(verb, cmd.Name())
	}
	if !strings.EqualFold(verb, cmd.Name()) || len(cmd.Args()) < 2 {
		return false
	}
	switch v := cmd.Args()[1].(type) {
	case string:
		return key == v
	case []byte:
		return key == string(v)
	}
	return false
}

func nullable(cmd redis.Cmder) bool {
	switch cmd.Name() {
	case "get", "hget", "zscore":
		return true
	}
	return false
}

func missing(p *config.Policy, cmd redis.Cmder) bool {
	return nullable(cmd) && (strings.EqualFold(p.ErrorBody, "redis: nil") || strings.EqualFold(p.ErrorBody, "nil"))
}

func (h *ChaosHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		policies := h.mgr.GetActivePolicies("redis")
		checked := false
		for i := range policies {
			p := &policies[i]
			if !matches(p.Target, cmd) {
				continue
			}

			if !checked {
				if h.mgr.IsCommandIgnored("redis", cmd.Name()) {
					return next(ctx, cmd)
				}
				checked = true
			}

			metricTag := p.MetricTag

			latencyHit := p.LatencyChance > 0 && rand.Float64() < p.LatencyChance
			errorHit := p.ErrorChance > 0 && rand.Float64() < p.ErrorChance
			if latencyHit && errorHit {
				latencyHit = false
			}

			if latencyHit {
				metrics.InjectedFaultsTotal.WithLabelValues(metricTag, "latency").Inc()
				spanCtx, span := tracing.StartChaosSpan(ctx, "pastaay.redis.latency", cmd.Name(), "latency")

				telemetry.EmitInfo("redis", "Redis Latency Injected", map[string]interface{}{"duration": p.LatencyDuration.String(), "target": cmd.Name()}, span)

				timer := time.NewTimer(p.LatencyDuration)
				select {
				case <-timer.C:
					timer.Stop()
					span.End()
				case <-spanCtx.Done():
					timer.Stop()
					span.End()
					return spanCtx.Err()
				}
			}

			if errorHit {
				metrics.InjectedFaultsTotal.WithLabelValues(metricTag, "error").Inc()
				_, span := tracing.StartChaosSpan(ctx, "pastaay.redis.error", cmd.Name(), "error")
				telemetry.EmitError("redis", cmd.Name(), "Redis Fault Injected", p.ErrorBody, span)
				span.End()
				if missing(p, cmd) {
					return redis.Nil
				}
				return errors.New("pastaay: synthetic redis fault")
			}
		}
		return next(ctx, cmd)
	}
}

func abortBatch(cmds []redis.Cmder, err error) error {
	for _, cmd := range cmds {
		cmd.SetErr(err)
	}
	return err
}

func (h *ChaosHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		policies := h.mgr.GetActivePolicies("redis")
		if len(policies) == 0 {
			return next(ctx, cmds)
		}
		var maxLatency time.Duration
		var latencyTag string
		var misses map[int]string
		readOnly := true
		for _, cmd := range cmds {
			if !nullable(cmd) {
				readOnly = false
				break
			}
		}
		for i := range policies {
			p := &policies[i]
			rolled, fail := false, false
			for j, cmd := range cmds {
				if !matches(p.Target, cmd) || h.mgr.IsCommandIgnored("redis", cmd.Name()) {
					continue
				}
				// One decision per policy, even for repeated keys.
				if !rolled {
					rolled = true
					fail = p.ErrorChance > 0 && rand.Float64() < p.ErrorChance
					if !fail {
						if p.LatencyDuration > maxLatency && rand.Float64() < p.LatencyChance {
							maxLatency, latencyTag = p.LatencyDuration, p.MetricTag
						}
						break
					}
				}
				// A failed Exec may be retried. Never send writes in a failed batch.
				if !readOnly || !missing(p, cmd) {
					metrics.InjectedFaultsTotal.WithLabelValues(p.MetricTag, "error").Inc()
					_, span := tracing.StartChaosSpan(ctx, "pastaay.redis.pipeline_error", "pipeline", "error")
					telemetry.EmitError("redis", "pipeline", "Redis Pipeline Batch Aborted", p.ErrorBody, span)
					span.End()
					return abortBatch(cmds, errors.New("pastaay: redis pipeline batch aborted due to chaos policy"))
				}
				if misses == nil {
					misses = make(map[int]string)
				}
				misses[j] = p.MetricTag
			}
		}
		if maxLatency > 0 {
			metrics.InjectedFaultsTotal.WithLabelValues(latencyTag, "latency").Inc()
			spanCtx, span := tracing.StartChaosSpan(ctx, "pastaay.redis.pipeline_latency", "pipeline", "latency")
			telemetry.EmitInfo("redis", "Redis Pipeline Latency Injected", map[string]interface{}{
				"duration": maxLatency.String(), "target": "pipeline",
			}, span)
			timer := time.NewTimer(maxLatency)
			select {
			case <-timer.C:
				timer.Stop()
				span.End()
			case <-spanCtx.Done():
				timer.Stop()
				span.End()
				return abortBatch(cmds, spanCtx.Err())
			}
		}

		if len(misses) == 0 {
			return next(ctx, cmds)
		}
		pending := make([]redis.Cmder, 0, len(cmds)-len(misses))
		for i, cmd := range cmds {
			if tag, ok := misses[i]; ok {
				cmd.SetErr(redis.Nil)
				metrics.InjectedFaultsTotal.WithLabelValues(tag, "error").Inc()
			} else {
				pending = append(pending, cmd)
			}
		}
		if len(pending) > 0 {
			if err := next(ctx, pending); err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
		}
		for _, cmd := range pending {
			if err := cmd.Err(); err != nil && !errors.Is(err, redis.Nil) {
				return err
			}
		}
		return redis.Nil
	}
}

// DialHook drops connections when drop_connection policy matches.
func (h *ChaosHook) DialHook(next redis.DialHook) redis.DialHook {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if h == nil || h.mgr == nil {
			return next(ctx, network, addr)
		}
		policies := h.mgr.GetActivePolicies("redis")
		for _, p := range policies {
			if p.DropConnection && (strings.EqualFold(p.Target, "all") || strings.EqualFold(p.Target, "database")) {
				chance := p.ErrorChance
				if chance == 0 {
					chance = 1.0
				}
				if rand.Float64() < chance {
					metrics.InjectedFaultsTotal.WithLabelValues(p.MetricTag, "drop").Inc()
					return nil, errors.New("[Pastaay-Redis] Chaos: TCP connection forcefully dropped (hook)")
				}
			}
		}
		return next(ctx, network, addr)
	}
}
