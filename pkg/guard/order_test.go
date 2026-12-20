package guard

import (
	"testing"

	"github.com/CemAkan/pastaay/pkg/config"
)

func TestCollisionOrder(t *testing.T) {
	cfg := &config.PastaayConfig{EnableDefaultIgnored: true, Policies: []config.Policy{
		{Type: "redis", Target: "get:A", ErrorChance: .2}, {Type: "redis", Target: "GET:A", ErrorChance: .9}, {Type: "redis", Target: "get:a", ErrorChance: .3},
	}}
	before := Analyze(cfg)
	cfg.Policies[0], cfg.Policies[1] = cfg.Policies[1], cfg.Policies[0]
	if after := Analyze(cfg); len(after.Issues) != 1 || before.TotalRisk != after.TotalRisk {
		t.Fatalf("%+v vs %+v", before, after)
	}
}
