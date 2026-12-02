package logging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// SlowQuery is how long a query may take before it is written as slow.
const SlowQuery = 200 * time.Millisecond

// GormLogger writes the database's lines: failed queries as errors, slow
// ones as warnings, and every query at debug. Query values (users' data) are
// shown only when withValues (development).
func GormLogger(withValues bool) gormlogger.Interface {
	return &gormLog{log: Component("db"), withValues: withValues}
}

type gormLog struct {
	log        *slog.Logger
	withValues bool
}

func (g *gormLog) LogMode(gormlogger.LogLevel) gormlogger.Interface { return g }

func (g *gormLog) Info(ctx context.Context, msg string, args ...any) {
	g.log.InfoContext(ctx, fmt.Sprintf(msg, args...))
}

func (g *gormLog) Warn(ctx context.Context, msg string, args ...any) {
	g.log.WarnContext(ctx, fmt.Sprintf(msg, args...))
}

func (g *gormLog) Error(ctx context.Context, msg string, args ...any) {
	g.log.ErrorContext(ctx, fmt.Sprintf(msg, args...))
}

// ParamsFilter keeps the values out of the SQL written, unless withValues.
func (g *gormLog) ParamsFilter(_ context.Context, sql string, params ...any) (string, []any) {
	if g.withValues {
		return sql, params
	}
	return sql, nil
}

func (g *gormLog) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	took := time.Since(begin)
	switch {
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		sql, rows := fc()
		g.log.ErrorContext(ctx, "query failed", "error", err, "sql", sql, "rows", rows, "took", took)
	case took > SlowQuery:
		sql, rows := fc()
		g.log.WarnContext(ctx, "slow query", "sql", sql, "rows", rows, "took", took)
	case g.log.Enabled(ctx, slog.LevelDebug):
		sql, rows := fc()
		g.log.DebugContext(ctx, "query", "sql", sql, "rows", rows, "took", took)
	}
}
