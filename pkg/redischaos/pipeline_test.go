package redischaos

import (
	"context"
	"errors"
	"testing"

	"github.com/CemAkan/pastaay/pkg/config"
	"github.com/redis/go-redis/v9"
)

func missHook(target string) *ChaosHook {
	return NewChaosHook(config.NewManager(&config.PastaayConfig{Version: 1, Policies: []config.Policy{
		{Type: "redis", Target: target, ErrorChance: 1, ErrorBody: "redis: nil"},
	}}))
}

func TestPipelineAbortBeforeWrite(t *testing.T) {
	ctx := t.Context()
	for _, verb := range []string{"lpop", "rpop", "getdel", "getex", "incr", "set", "mget", "custom"} {
		t.Run(verb, func(t *testing.T) {
			hook := missHook(verb + ":k")
			cmd := redis.NewCmd(ctx, verb, "k")
			err := hook.ProcessHook(func(context.Context, redis.Cmder) error { t.Fatal("sent command"); return nil })(ctx, cmd)
			if err == nil || errors.Is(err, redis.Nil) {
				t.Fatalf("unexpected error %v", err)
			}
			cmds := []redis.Cmder{cmd, redis.NewCmd(ctx, "get", "a")}
			err = hook.ProcessPipelineHook(func(context.Context, []redis.Cmder) error { t.Fatal("sent batch"); return nil })(ctx, cmds)
			if err == nil || errors.Is(err, redis.Nil) || cmd.Err() != err || cmds[1].Err() != err {
				t.Fatalf("batch error %v", err)
			}
		})
	}
}

func TestPipelineMiss(t *testing.T) {
	ctx := t.Context()
	hook := missHook("GET:vip:A")
	a, b, c := redis.NewStringCmd(ctx, "get", "vip:A"), redis.NewStringCmd(ctx, "get", "vip:a"), redis.NewStringCmd(ctx, "get", []byte("vip:A"))
	err := hook.ProcessPipelineHook(func(_ context.Context, cmds []redis.Cmder) error {
		if len(cmds) != 1 || cmds[0] != b {
			t.Fatalf("sent %v", cmds)
		}
		b.SetVal("ok")
		return nil
	})(ctx, []redis.Cmder{a, b, c})
	if err != redis.Nil || a.Err() != redis.Nil || c.Err() != redis.Nil || b.Err() != nil || b.Val() != "ok" {
		t.Fatalf("%v: %v %v %v", err, a, b, c)
	}
}

func TestPipelineMissWithWrite(t *testing.T) {
	ctx := t.Context()
	err := missHook("get:k").ProcessPipelineHook(func(context.Context, []redis.Cmder) error { t.Fatal("sent mixed batch"); return nil })(ctx, []redis.Cmder{redis.NewStringCmd(ctx, "get", "k"), redis.NewCmd(ctx, "incr", "x")})
	if err == nil || err == redis.Nil {
		t.Fatalf("got %v", err)
	}
}

func TestPipelineMissPreservesFailure(t *testing.T) {
	ctx := t.Context()
	failure := errors.New("read failed")
	err := missHook("get:k").ProcessPipelineHook(func(context.Context, []redis.Cmder) error { return failure })(ctx, []redis.Cmder{redis.NewStringCmd(ctx, "get", "k"), redis.NewStringCmd(ctx, "get", "x")})
	if err != failure {
		t.Fatal(err)
	}
}

func TestSingleCommandExclusions(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{
		Version: 1, EnableDefaultIgnored: true,
		IgnoredCommands: map[string][]string{"redis": {"get"}},
		Policies: []config.Policy{
			{Type: "redis", Target: "get:other", ErrorChance: 1},
			{Type: "redis", Target: "all", ErrorChance: 1},
		},
	})
	calls := 0
	run := NewChaosHook(mgr).ProcessHook(func(context.Context, redis.Cmder) error {
		calls++
		return nil
	})
	for _, verb := range []string{"ping", "get", "set"} {
		err := run(t.Context(), redis.NewCmd(t.Context(), verb, "item"))
		if (err != nil) != (verb == "set") {
			t.Errorf("%s: %v", verb, err)
		}
	}
	if calls != 2 {
		t.Fatalf("dispatched %d commands", calls)
	}
}
