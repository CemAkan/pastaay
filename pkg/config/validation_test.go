package config

import (
	"gopkg.in/yaml.v3"
	"math"
	"testing"
)

func TestInvalidPolicyFields(t *testing.T) {
	for _, field := range []string{"errorChance: bad", "latencyDuration: later", "dropConnection: maybe", "ramInterval: never"} {
		var p Policy
		if err := yaml.Unmarshal([]byte(field), &p); err == nil {
			t.Errorf("accepted %q", field)
		}
	}
	for _, p := range []Policy{{Type: "http", Target: " "}, {Type: "redis", Target: "get", ErrorChance: math.NaN()}, {Type: "sql", Target: "all", LatencyChance: math.NaN()}} {
		c := PastaayConfig{Version: 1, Policies: []Policy{p}}
		if c.Validate() == nil {
			t.Errorf("accepted %+v", p)
		}
	}
}
