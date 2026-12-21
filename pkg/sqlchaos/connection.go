package sqlchaos

import (
	"context"
	"database/sql/driver"
	"errors"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/CemAkan/pastaay/pkg/config"
	"github.com/CemAkan/pastaay/pkg/metrics"
	"github.com/CemAkan/pastaay/pkg/telemetry"
	"github.com/CemAkan/pastaay/pkg/tracing"
)

type chaosKey struct{}

const legacyChaosTimeout = 30 * time.Second

type WrapperConn struct {
	originalConn driver.Conn
	cfgManager   *config.Manager
}

type WrapperStmt struct {
	originalStmt driver.Stmt
	cleanQuery   string
	cfgManager   *config.Manager
}

type WrapperTx struct {
	originalTx driver.Tx
	cfgManager *config.Manager
}

// Commit and Rollback are never fault sites.
func (t *WrapperTx) Commit() error   { return t.originalTx.Commit() }
func (t *WrapperTx) Rollback() error { return t.originalTx.Rollback() }

func applySQLChaos(ctx context.Context, mgr *config.Manager, query string) (context.Context, error) {
	return checkStatement(ctx, mgr, query, "", false)
}

func checkStatement(ctx context.Context, mgr *config.Manager, rawQuery, preCleaned string, preLexed bool) (context.Context, error) {
	if mgr == nil || ctx.Value(chaosKey{}) != nil {
		return ctx, nil
	}
	if rawQuery != "" {
		if mgr.IsCommandIgnored("sql", rawQuery) {
			return ctx, nil
		}
	} else if mgr.IsCleanCommandIgnored("sql", preCleaned) {
		return ctx, nil
	}

	policies := mgr.GetActivePolicies("sql")
	if len(policies) == 0 {
		return ctx, nil
	}

	var fastTrimmed string
	needsLex := !preLexed
	if rawQuery != "" && !preLexed {
		fastTrimmed, needsLex = config.TrimSQL(rawQuery)
	} else if preLexed {
		fastTrimmed = preCleaned
		needsLex = false
	}
	lazyClean := preCleaned

	currentCtx := ctx
	shieldApplied := false

	for i := range policies {
		p := &policies[i]
		matched := false
		if strings.EqualFold(p.Target, "ALL") || strings.EqualFold(p.Target, "DATABASE") {
			matched = true
		} else if !needsLex && p.FastWordTarget != "" {
			matched = config.ContainsWordFoldASCII(fastTrimmed, p.FastWordTarget)
		} else if p.CompiledRegex != nil {
			if lazyClean == "" {
				if needsLex {
					lazyClean = config.CleanSQLCommand(rawQuery)
				} else {
					lazyClean = fastTrimmed
				}
			}
			matched = p.CompiledRegex.MatchString(lazyClean)
		}
		if !matched {
			continue
		}

		metricTag := p.MetricTag
		latencyHit := p.LatencyChance > 0 && rand.Float64() < p.LatencyChance
		errorHit := p.ErrorChance > 0 && rand.Float64() < p.ErrorChance
		if latencyHit && errorHit {
			latencyHit = false
		}

		// Mark injected calls so a fallback cannot inject again on the same context.
		if (latencyHit || errorHit) && !shieldApplied {
			currentCtx = context.WithValue(currentCtx, chaosKey{}, true)
			shieldApplied = true
		}

		if latencyHit {
			metrics.InjectedFaultsTotal.WithLabelValues(metricTag, "latency").Inc()
			spanCtx, span := tracing.StartChaosSpan(currentCtx, "pastaay.sql.latency", p.Target, "latency")

			telemetry.EmitInfo("sql", "SQL Latency Injected", map[string]interface{}{"duration": p.LatencyDuration.String(), "target": p.Target}, span)

			timer := time.NewTimer(p.LatencyDuration)
			select {
			case <-timer.C:
				timer.Stop()
				span.End()
			case <-spanCtx.Done():
				timer.Stop()
				span.End()
				return currentCtx, spanCtx.Err()
			}
		}

		if errorHit {
			metrics.InjectedFaultsTotal.WithLabelValues(metricTag, "error").Inc()
			_, span := tracing.StartChaosSpan(currentCtx, "pastaay.sql.error", p.Target, "error")
			defer span.End()

			msg := p.ErrorBody
			if msg == "" {
				msg = "sql: database connection is closed"
			}

			telemetry.EmitError("sql", p.Target, "SQL Fault Injected", msg, span)
			return currentCtx, errors.New(msg)
		}
	}
	return currentCtx, nil
}

func (c *WrapperConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if q, ok := c.originalConn.(driver.QueryerContext); ok {
		newCtx, err := applySQLChaos(ctx, c.cfgManager, query)
		if err != nil {
			return nil, err
		}
		return q.QueryContext(newCtx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *WrapperConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if e, ok := c.originalConn.(driver.ExecerContext); ok {
		newCtx, err := applySQLChaos(ctx, c.cfgManager, query)
		if err != nil {
			return nil, err
		}
		return e.ExecContext(newCtx, query, args)
	}
	return nil, driver.ErrSkip
}

func (c *WrapperConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if _, err := applySQLChaos(ctx, c.cfgManager, "BEGIN"); err != nil {
		return nil, err
	}
	if bt, ok := c.originalConn.(driver.ConnBeginTx); ok {
		tx, err := bt.BeginTx(ctx, opts)
		if err != nil {
			return nil, err
		}
		return &WrapperTx{originalTx: tx, cfgManager: c.cfgManager}, nil
	}
	if opts.ReadOnly || opts.Isolation != 0 {
		return nil, errors.New("sql: driver does not support requested transaction options")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tx, err := c.originalConn.Begin()
	if err != nil {
		return nil, err
	}
	return &WrapperTx{originalTx: tx, cfgManager: c.cfgManager}, nil
}

func newWrapperStmt(stmt driver.Stmt, query string, mgr *config.Manager) *WrapperStmt {
	trimmed, needsLex := config.TrimSQL(query)
	clean := trimmed
	if needsLex {
		clean = config.CleanSQLCommand(query)
	}
	return &WrapperStmt{
		originalStmt: stmt,
		cleanQuery:   clean,
		cfgManager:   mgr,
	}
}

func (c *WrapperConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if pc, ok := c.originalConn.(driver.ConnPrepareContext); ok {
		stmt, err := pc.PrepareContext(ctx, query)
		if err != nil {
			return nil, err
		}
		return newWrapperStmt(stmt, query, c.cfgManager), nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.Prepare(query)
}

func (c *WrapperConn) Prepare(query string) (driver.Stmt, error) {
	stmt, err := c.originalConn.Prepare(query)
	if err != nil {
		return nil, err
	}
	return newWrapperStmt(stmt, query, c.cfgManager), nil
}

func (c *WrapperConn) Close() error { return c.originalConn.Close() }
func (c *WrapperConn) Begin() (driver.Tx, error) {
	ctx, cancel := context.WithTimeout(context.Background(), legacyChaosTimeout)
	defer cancel()
	return c.BeginTx(ctx, driver.TxOptions{})
}

func (s *WrapperStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if ec, ok := s.originalStmt.(driver.StmtExecContext); ok {
		newCtx, err := checkStatement(ctx, s.cfgManager, "", s.cleanQuery, true)
		if err != nil {
			return nil, err
		}
		return ec.ExecContext(newCtx, args)
	}
	values, err := legacyArgs(ctx, args)
	if err != nil {
		return nil, err
	}
	if _, err = checkStatement(ctx, s.cfgManager, "", s.cleanQuery, true); err != nil {
		return nil, err
	}
	return s.originalStmt.Exec(values)
}

func (s *WrapperStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if qc, ok := s.originalStmt.(driver.StmtQueryContext); ok {
		newCtx, err := checkStatement(ctx, s.cfgManager, "", s.cleanQuery, true)
		if err != nil {
			return nil, err
		}
		return qc.QueryContext(newCtx, args)
	}
	values, err := legacyArgs(ctx, args)
	if err != nil {
		return nil, err
	}
	if _, err = checkStatement(ctx, s.cfgManager, "", s.cleanQuery, true); err != nil {
		return nil, err
	}
	return s.originalStmt.Query(values)
}

func legacyArgs(ctx context.Context, args []driver.NamedValue) ([]driver.Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		if arg.Name != "" {
			return nil, errors.New("sql: driver does not support named parameters")
		}
		values[i] = arg.Value
	}
	return values, nil
}

func (s *WrapperStmt) Exec(args []driver.Value) (driver.Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), legacyChaosTimeout)
	defer cancel()
	if _, err := checkStatement(ctx, s.cfgManager, "", s.cleanQuery, true); err != nil {
		return nil, err
	}
	return s.originalStmt.Exec(args)
}

func (s *WrapperStmt) Query(args []driver.Value) (driver.Rows, error) {
	ctx, cancel := context.WithTimeout(context.Background(), legacyChaosTimeout)
	defer cancel()
	if _, err := checkStatement(ctx, s.cfgManager, "", s.cleanQuery, true); err != nil {
		return nil, err
	}
	return s.originalStmt.Query(args)
}

func (s *WrapperStmt) Close() error  { return s.originalStmt.Close() }
func (s *WrapperStmt) NumInput() int { return s.originalStmt.NumInput() }

// Optional driver.Conn & driver.Stmt interface delegations for pgx/stdlib and lib/pq compatibility
func (c *WrapperConn) Ping(ctx context.Context) error {
	if p, ok := c.originalConn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *WrapperConn) IsValid() bool {
	if v, ok := c.originalConn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

func (c *WrapperConn) ResetSession(ctx context.Context) error {
	if rs, ok := c.originalConn.(driver.SessionResetter); ok {
		return rs.ResetSession(ctx)
	}
	return nil
}

func (c *WrapperConn) CheckNamedValue(nv *driver.NamedValue) error {
	if cnv, ok := c.originalConn.(driver.NamedValueChecker); ok {
		return cnv.CheckNamedValue(nv)
	}
	return driver.ErrSkip
}
