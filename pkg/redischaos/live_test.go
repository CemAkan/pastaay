package redischaos

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestLiveRedisDispatch(t *testing.T) {
	socket := os.Getenv("PASTAAY_TEST_REDIS_SOCKET")
	if socket == "" {
		t.Skip("run scripts/test-redis.sh to start a private server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	open := func(target string) *redis.Client {
		c := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, MaxRetries: -1})
		if target != "" {
			c.AddHook(missHook(target))
		}
		t.Cleanup(func() { c.Close() })
		if err := c.Ping(ctx).Err(); err != nil {
			t.Fatal(err)
		}
		return c
	}
	plain := open("")
	for _, k := range []string{"vip:A", "vip:a"} {
		if err := plain.Set(ctx, k, "stored", time.Minute).Err(); err != nil {
			t.Fatal(err)
		}
	}
	if err := plain.RPush(ctx, "q", "first", "last").Err(); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		verb, key string
		args      []any
	}{
		{"lpop", "q", nil}, {"rpop", "q", nil}, {"getdel", "vip:A", nil}, {"getex", "vip:A", []any{"PERSIST"}},
	} {
		c := open(test.verb + ":" + test.key)
		args := append([]any{test.verb, test.key}, test.args...)
		if err := c.Do(ctx, args...).Err(); err == nil || errors.Is(err, redis.Nil) {
			t.Fatalf("%s: %v", test.verb, err)
		}
		batch := c.Pipeline()
		batch.Do(ctx, args...)
		inc := batch.Incr(ctx, "retry")
		if _, err := batch.Exec(ctx); err == nil || errors.Is(err, redis.Nil) || inc.Err() != err {
			t.Fatalf("%s batch: %v, %v", test.verb, err, inc.Err())
		}
	}
	c := open("get:vip:A")
	p := c.Pipeline()
	a, b := p.Get(ctx, "vip:A"), p.Get(ctx, "vip:a")
	if _, err := p.Exec(ctx); err != redis.Nil || a.Err() != redis.Nil || b.Err() != nil || b.Val() != "stored" {
		t.Fatalf("read pipeline: %v, %v, %v", err, a, b)
	}
	p.Get(ctx, "vip:A")
	p.Incr(ctx, "retry")
	if _, err := p.Exec(ctx); err == nil || errors.Is(err, redis.Nil) {
		t.Fatalf("mixed: %v", err)
	}
	if n, err := plain.Exists(ctx, "retry").Result(); err != nil || n != 0 {
		t.Fatalf("attempted write: %d, %v", n, err)
	}
	if x, err := plain.LRange(ctx, "q", 0, -1).Result(); err != nil || len(x) != 2 || x[0] != "first" || x[1] != "last" {
		t.Fatalf("queue: %v, %v", x, err)
	}
	if v, err := plain.Get(ctx, "vip:A").Result(); err != nil || v != "stored" {
		t.Fatalf("value: %q, %v", v, err)
	}
	if ttl, err := plain.PTTL(ctx, "vip:A").Result(); err != nil || ttl <= 0 {
		t.Fatalf("expiration: %v, %v", ttl, err)
	}
}
