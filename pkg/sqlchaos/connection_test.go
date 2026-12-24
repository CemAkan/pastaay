package sqlchaos

import (
	"context"
	"database/sql/driver"
	"errors"
	"regexp"
	_ "strings"
	"testing"
	"time"

	"github.com/CemAkan/pastaay/pkg/config"
)

// Mock objects for high-fidelity testing
type MockConn struct{ driver.Conn }

func (m *MockConn) Prepare(query string) (driver.Stmt, error) { return &MockStmt{query: query}, nil }
func (m *MockConn) Close() error                              { return nil }
func (m *MockConn) Begin() (driver.Tx, error)                 { return nil, nil }

type MockStmt struct {
	driver.Stmt
	query string
}

func (m *MockStmt) Close() error                                    { return nil }
func (m *MockStmt) Exec(args []driver.Value) (driver.Result, error) { return nil, nil }
func (m *MockStmt) Query(args []driver.Value) (driver.Rows, error)  { return nil, nil }

// TestWordBoundaryMatch ensures that "UPDATE_LOGS" table doesn't trigger "UPDATE" policy
func TestWordBoundaryMatch(t *testing.T) {
	updateRegex := regexp.MustCompile(`(?i)\bUPDATE\b`)
	mgr := config.NewManager(&config.PastaayConfig{
		Version: 1,
		Policies: []config.Policy{
			{
				Type:          "sql",
				Target:        "UPDATE",
				ErrorChance:   1.0,
				CompiledRegex: updateRegex,
			},
		},
	})

	// 1. False Positive Check: Tablename contains "UPDATE"
	query1 := "SELECT * FROM user_updates"
	ctx1, err1 := applySQLChaos(context.Background(), mgr, query1)
	if err1 != nil {
		t.Errorf("Should NOT inject chaos into substring matches: %v", err1)
	}
	if ctx1.Value(chaosKey{}) != nil {
		t.Error("Context should NOT be marked for false positive matches")
	}

	// 2. True Positive Check: Real UPDATE command
	query2 := "UPDATE users SET status = 1"
	_, err2 := applySQLChaos(context.Background(), mgr, query2)
	if err2 == nil {
		t.Error("Should inject chaos for exact word match")
	}
}

// TestDoubleChaosPrevention verifies the Fallback Shield (chaosKey)
func TestDoubleChaosPrevention(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{
		Version: 1,
		Policies: []config.Policy{
			{
				Type:        "sql",
				Target:      "ALL",
				ErrorChance: 1.0,
			},
		},
	})

	// Initial chaos application
	ctx := context.Background()
	markedCtx, err := applySQLChaos(ctx, mgr, "SELECT 1")
	if err == nil {
		t.Fatal("Initial chaos should have been triggered")
	}

	// Verify that second application on the same marked context returns nil (shield works)
	// We simulate a fallback where the same context is reused
	shieldedCtx, err2 := applySQLChaos(markedCtx, mgr, "SELECT 1")
	if err2 != nil {
		t.Errorf("Double chaos prevention failed: %v", err2)
	}
	if shieldedCtx != markedCtx {
		t.Error("Shielded context should be identical to marked context")
	}
}

// TestLatencyContextAwareness ensures delays are cancelled when context is done
func TestLatencyContextAwareness(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{
		Version: 1,
		Policies: []config.Policy{
			{
				Type:            "sql",
				Target:          "all",
				LatencyChance:   1.0,
				LatencyDuration: 30 * time.Minute,
			},
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := applySQLChaos(ctx, mgr, "SELECT 1")
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Expected context timeout, got %v", err)
	}

	if elapsed > 100*time.Millisecond {
		t.Error("Chaos delay was not interrupted by context cancellation")
	}
}

func TestPreDispatchCancel(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{Version: 1, Policies: []config.Policy{{Type: "sql", Target: "orders", LatencyChance: 1, LatencyDuration: time.Second}}})
	c := &WrapperConn{originalConn: &countConn{}, cfgManager: mgr}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.ExecContext(ctx, "update orders set paid=true", nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := c.ExecContext(t.Context(), "update old_orders set paid=true", nil); err != nil {
		t.Fatal(err)
	}
	if n := c.originalConn.(*countConn).calls; n != 1 {
		t.Fatalf("driver calls %d", n)
	}
}

type countConn struct {
	MockConn
	calls int
}

func (c *countConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	c.calls++
	return driver.RowsAffected(1), nil
}

func TestLegacyStatement(t *testing.T) {
	c := &WrapperConn{originalConn: &MockConn{}}
	stmt, err := c.PrepareContext(t.Context(), "update orders set paid=?")
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	if _, err := stmt.(driver.StmtExecContext).ExecContext(t.Context(), []driver.NamedValue{{Ordinal: 1, Value: true}}); err != nil {
		t.Fatal(err)
	}
}

type countedTx struct{ commits, rollbacks int }

func (tx *countedTx) Commit() error   { tx.commits++; return nil }
func (tx *countedTx) Rollback() error { tx.rollbacks++; return nil }
func TestTxPassThrough(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{Version: 1, Policies: []config.Policy{{Type: "sql", Target: "all", ErrorChance: 1}}})
	c := &WrapperConn{originalConn: &MockConn{}, cfgManager: mgr}
	if _, err := c.BeginTx(t.Context(), driver.TxOptions{}); err == nil {
		t.Fatal("BEGIN escaped policy")
	}
	a, b := &countedTx{}, &countedTx{}
	if err := (&WrapperTx{originalTx: a, cfgManager: mgr}).Commit(); err != nil || a.commits != 1 {
		t.Fatal("commit not forwarded")
	}
	if err := (&WrapperTx{originalTx: b, cfgManager: mgr}).Rollback(); err != nil || b.rollbacks != 1 {
		t.Fatal("rollback not forwarded")
	}
}

func TestStatementNormalization(t *testing.T) {
	mgr := config.NewManager(&config.PastaayConfig{
		Version: 1, EnableDefaultIgnored: true,
		Policies: []config.Policy{{Type: "sql", Target: "orders", ErrorChance: 1}},
	})
	for _, tc := range []struct {
		query string
		hit   bool
	}{
		{"/* migration */ CREATE TABLE orders (id int)", false},
		{"SELECT id FROM catalog /* orders */", false},
		{" (select id from ORDERS); ", true},
		{"-- query\nSELECT id FROM orders", true},
		{"SELECT id FROM backorders", false},
	} {
		_, err := applySQLChaos(t.Context(), mgr, tc.query)
		if (err != nil) != tc.hit {
			t.Errorf("query %q: %v", tc.query, err)
		}
	}
}
