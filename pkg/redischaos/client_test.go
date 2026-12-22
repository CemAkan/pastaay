package redischaos

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"

	"github.com/redis/go-redis/v9"
)

func TestClientDoesNotDispatch(t *testing.T) {
	ctx := t.Context()
	var dials atomic.Int32
	client := redis.NewClient(&redis.Options{
		Dialer: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("unexpected dial")
		},
		MaxRetries: -1,
	})
	defer client.Close()
	client.AddHook(missHook("all"))
	if err := client.Get(ctx, "k").Err(); err != redis.Nil {
		t.Fatalf("GET: %v", err)
	}
	if err := client.GetDel(ctx, "k").Err(); err == nil || err == redis.Nil {
		t.Fatalf("GETDEL: %v", err)
	}
	reads := client.Pipeline()
	a, b, c := reads.Get(ctx, "k"), reads.HGet(ctx, "h", "f"), reads.ZScore(ctx, "z", "m")
	if _, err := reads.Exec(ctx); err != redis.Nil || a.Err() != redis.Nil || b.Err() != redis.Nil || c.Err() != redis.Nil {
		t.Fatalf("read misses: %v, %v, %v, %v", err, a.Err(), b.Err(), c.Err())
	}
	for _, pipe := range []redis.Pipeliner{client.Pipeline(), client.TxPipeline()} {
		read := pipe.Get(ctx, "k")
		pop := pipe.LPop(ctx, "queue")
		_, err := pipe.Exec(ctx)
		if err == nil || err == redis.Nil || read.Err() != err || pop.Err() != err {
			t.Fatalf("mixed pipeline: %v, %v, %v", err, read.Err(), pop.Err())
		}
	}
	if n := dials.Load(); n != 0 {
		t.Fatalf("client attempted %d dials", n)
	}
}
