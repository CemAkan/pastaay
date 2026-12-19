package config

import (
	"testing"
	"time"
)

func TestSnapshotOwnership(t *testing.T) {
	cfg := &PastaayConfig{Version: 1, IgnoredCommands: map[string][]string{"http": {"/metrics"}}, Policies: []Policy{{Type: "http", Target: "/a", MatchHeaders: map[string]string{"x-id": "a"}}}}
	m := NewManager(cfg)
	for _, c := range []*PastaayConfig{cfg, m.GetRawConfig()} {
		c.Policies[0].MatchHeaders["x-id"] = "b"
		c.IgnoredCommands["http"][0] = "/other"
	}
	if m.GetActivePolicies("http")[0].MatchHeaders["x-id"] != "a" || m.GetRawConfig().IgnoredCommands["http"][0] != "/metrics" {
		t.Fatal("snapshot aliases caller state")
	}
	cfg.WarmupDuration = time.Hour
	m.Update(cfg)
	if len(m.GetActivePolicies("http")) != 0 {
		t.Fatal("warmup inherited from previous snapshot")
	}
	cfg.WarmupDuration = 0
	m.Update(cfg)
	if len(m.GetActivePolicies("http")) != 1 {
		t.Fatal("unexpected warmup after reload")
	}
}

func TestIgnoreBoundaries(t *testing.T) {
	m := NewManager(&PastaayConfig{Version: 1, EnableDefaultIgnored: true})
	for _, tc := range []struct {
		proto, cmd string
		want       bool
	}{
		{"http", "/metrics/report", true}, {"http", "/metrics_billing", false},
		{"sql", "/* ignore */ create table x", true}, {"sql", "create_orders", false},
		{"grpc", "/grpc.health.v1.Health/Check", true}, {"redis", "pingpong", false},
	} {
		if m.IsCommandIgnored(tc.proto, tc.cmd) != tc.want {
			t.Error(tc.cmd)
		}
	}
	if got := CleanSQLCommand("select 'O''Reilly -- text' /* gone */ from t"); got != "SELECT 'O''REILLY -- TEXT'   FROM T" {
		t.Fatal(got)
	}
}
