package grpcchaos

import (
	"context"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/CemAkan/pastaay/pkg/config"
	"github.com/CemAkan/pastaay/pkg/metrics"
	"github.com/CemAkan/pastaay/pkg/telemetry"
	"github.com/CemAkan/pastaay/pkg/tracing"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type PolicyDecision struct {
	Latency time.Duration
	Err     error
	Hash    uint64
}

type chaosServerStream struct {
	grpc.ServerStream
	method          string
	cfgManager      *config.Manager
	mu              sync.Mutex
	decidedPolicies map[uint64]PolicyDecision
	isIgnored       bool
	mdLoaded        bool
	incomingMD      metadata.MD
}

func (s *chaosServerStream) SendMsg(m interface{}) error {
	return s.evaluate(s.Context(), func() error { return s.ServerStream.SendMsg(m) })
}

func (s *chaosServerStream) RecvMsg(m interface{}) error {
	return s.evaluate(s.Context(), func() error { return s.ServerStream.RecvMsg(m) })
}

func (s *chaosServerStream) getIncomingMD(ctx context.Context) metadata.MD {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.mdLoaded {
		s.incomingMD, _ = metadata.FromIncomingContext(ctx)
		s.mdLoaded = true
	}
	return s.incomingMD
}

func (s *chaosServerStream) evaluate(ctx context.Context, next func() error) error {
	if s.isIgnored {
		return next()
	}

	policies := s.cfgManager.GetActivePolicies("grpc")
	for i := range policies {
		p := &policies[i]
		if !(strings.EqualFold(p.Target, "all") || strings.EqualFold(p.Target, s.method)) {
			continue
		}
		if len(p.MatchHeaders) > 0 && !matchMetadataPure(s.getIncomingMD(ctx), p.MatchHeaders) {
			continue
		}

		decision := s.decide(p)
		metricTag := p.MetricTag
		if decision.Latency > 0 {
			metrics.InjectedFaultsTotal.WithLabelValues(metricTag, "latency").Inc()
			spanCtx, span := tracing.StartChaosSpan(ctx, "pastaay.grpc.latency", s.method, "latency")
			telemetry.EmitInfo("grpc", "gRPC Latency Injected", map[string]interface{}{"duration": decision.Latency.String(), "target": s.method}, span)
			if err := waitContext(spanCtx, decision.Latency); err != nil {
				span.End()
				return err
			}
			span.End()
		}
		if decision.Err != nil {
			metrics.InjectedFaultsTotal.WithLabelValues(metricTag, "error").Inc()
			_, span := tracing.StartChaosSpan(ctx, "pastaay.grpc.error", s.method, "error")
			telemetry.EmitError("grpc", s.method, "gRPC Fault Injected", decision.Err.Error(), span)
			span.End()
			return decision.Err
		}
	}
	return next()
}

func (s *chaosServerStream) decide(p *config.Policy) PolicyDecision {
	pinned := strings.EqualFold(p.StreamRollMode, "stream") || strings.EqualFold(p.StreamRollMode, "per-call")
	if pinned {
		s.mu.Lock()
		defer s.mu.Unlock()
		if d, ok := s.decidedPolicies[p.PolicyHash]; ok {
			return d
		}
		if s.decidedPolicies == nil {
			s.decidedPolicies = make(map[uint64]PolicyDecision)
		}
	}
	d := PolicyDecision{Hash: p.PolicyHash}
	if p.ErrorChance > 0 && rand.Float64() < p.ErrorChance {
		d.Err = generateError(*p)
	} else if p.LatencyChance > 0 && rand.Float64() < p.LatencyChance {
		d.Latency = p.LatencyDuration
	}
	if pinned {
		s.decidedPolicies[p.PolicyHash] = d
	}
	return d
}

func waitContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	select {
	case <-timer.C:
		timer.Stop()
		return nil
	case <-ctx.Done():
		timer.Stop()
		return status.FromContextError(ctx.Err()).Err()
	}
}

func matchMetadataPure(md metadata.MD, required map[string]string) bool {
	if len(required) == 0 {
		return true
	}
	if md == nil {
		return false
	}
	for reqK, reqV := range required {
		found := false
		for mdK, vals := range md {
			if strings.EqualFold(mdK, reqK) {
				for _, v := range vals {
					if strings.EqualFold(v, reqV) {
						found = true
						break
					}
				}
			}
			if found {
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func generateError(p config.Policy) error {
	msg := p.ErrorBody
	if msg == "" {
		msg = "Pastaay Chaos Injected"
	}
	grpcCode := codes.Unavailable
	if p.ErrorCode > 0 {
		grpcCode = codes.Code(p.ErrorCode)
	}
	return status.Error(grpcCode, msg)
}

func UnaryInterceptor(mgr *config.Manager) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		if mgr.IsCommandIgnored("grpc", info.FullMethod) {
			return handler(ctx, req)
		}
		policies := mgr.GetActivePolicies("grpc")
		if len(policies) == 0 {
			return handler(ctx, req)
		}
		stream := chaosServerStream{method: info.FullMethod, cfgManager: mgr}
		if err := stream.evaluate(ctx, func() error { return nil }); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

func StreamInterceptor(mgr *config.Manager) grpc.StreamServerInterceptor {
	return func(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if mgr.IsCommandIgnored("grpc", info.FullMethod) {
			return handler(srv, ss)
		}
		wrapper := &chaosServerStream{
			ServerStream: ss,
			method:       info.FullMethod,
			cfgManager:   mgr,
		}
		return handler(srv, wrapper)
	}
}
