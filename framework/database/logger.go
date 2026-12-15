package database

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/pdxrlj/gt/framework/logx"
	"github.com/pdxrlj/gt/framework/trace"
)

func (db *DB) logSQL(ctx context.Context, query string, args []any, cost time.Duration, dryRun bool, affected int64, err error) {
	if err == nil && !db.debug && !dryRun {
		return
	}
	msg := "执行 SQL"
	if err != nil {
		msg = "SQL 执行失败"
	}
	entry := logx.At(ctx, logModule, logx.EventDBSQL, msg).
		Str("group", db.group).
		Str("sql", query).
		Int64(logx.KeyCostMS, cost.Milliseconds())
	if len(args) > 0 {
		entry = entry.Str("args", formatArgs(args))
	}
	if affected >= 0 {
		entry = entry.Int64("affected", affected)
	}
	if dryRun {
		entry = entry.Bool("dry_run", true)
	}
	if err != nil {
		entry.Err(err).Error()
		return
	}
	entry.Info()
}

func formatArgs(args []any) string {
	parts := make([]string, len(args))
	for i, arg := range args {
		if s, ok := arg.(string); ok && (s == "" || strings.ContainsAny(s, " ,[]\t\r\n")) {
			parts[i] = strconv.Quote(s)
			continue
		}
		parts[i] = fmt.Sprint(arg)
	}
	return "[" + strings.Join(parts, " ") + "]"
}

// silentLogger 让框架自管日志的 GORM 会话保持静默，避免重复输出。
type silentLogger struct{}

func (silentLogger) LogMode(gormlogger.LogLevel) gormlogger.Interface { return silentLogger{} }
func (silentLogger) Info(context.Context, string, ...any)             {}
func (silentLogger) Warn(context.Context, string, ...any)             {}
func (silentLogger) Error(context.Context, string, ...any)            {}
func (silentLogger) Trace(context.Context, time.Time, func() (string, int64), error) {
}

var discardGormLogger gormlogger.Interface = silentLogger{}

// gormLogger 把 db.Gorm() 直接调用的 SQL 日志接入 logx，debug 或 dryRun 时输出 database.sql 事件。
type gormLogger struct {
	group  string
	debug  bool
	dryRun bool
}

func (l *gormLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	nl := *l
	if level >= gormlogger.Info {
		nl.debug = true
	} else if level <= gormlogger.Silent {
		nl.debug = false
	}
	return &nl
}

func (l *gormLogger) Info(ctx context.Context, msg string, data ...any) {
	if !l.debug {
		return
	}
	logx.At(ctx, logModule, logx.EventDBSQL, fmt.Sprintf(msg, data...)).Str("group", l.group).Info()
}

func (l *gormLogger) Warn(ctx context.Context, msg string, data ...any) {
	logx.At(ctx, logModule, logx.EventDBSQL, fmt.Sprintf(msg, data...)).Str("group", l.group).Warn()
}

func (l *gormLogger) Error(ctx context.Context, msg string, data ...any) {
	logx.At(ctx, logModule, logx.EventDBSQL, fmt.Sprintf(msg, data...)).Str("group", l.group).Error()
}

func (l *gormLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		sqlText, _ := fc()
		logx.At(ctx, logModule, logx.EventDBSQL, "SQL 执行失败").
			Str("group", l.group).
			Str("sql", sqlText).
			Int64(logx.KeyCostMS, time.Since(begin).Milliseconds()).
			Err(err).Error()
		return
	}
	if !l.debug && !l.dryRun {
		return
	}
	sqlText, rows := fc()
	entry := logx.At(ctx, logModule, logx.EventDBSQL, "执行 SQL").
		Str("group", l.group).
		Str("sql", sqlText).
		Int64(logx.KeyCostMS, time.Since(begin).Milliseconds())
	if l.dryRun {
		entry = entry.Bool("dry_run", true)
	} else if rows >= 0 {
		entry = entry.Int64("affected", rows)
	}
	entry.Info()
}

// captureLogger 供框架内部 Model / 原生 SQL 使用：不直接写日志，
// 而是捕获 GORM 生成的原始 SQL（? 占位符）与参数，交由 DB.logSQL 统一输出。
type captureLogger struct {
	db   *DB
	sql  string
	vars []any
	rows int64
	cost time.Duration
}

func newCaptureLogger(db *DB) *captureLogger { return &captureLogger{db: db} }

func (l *captureLogger) LogMode(gormlogger.LogLevel) gormlogger.Interface { return l }
func (l *captureLogger) Info(context.Context, string, ...any)             {}
func (l *captureLogger) Warn(context.Context, string, ...any)             {}
func (l *captureLogger) Error(context.Context, string, ...any)            {}

// ParamsFilter 实现 gorm.ParamsFilter，在 GORM 解释 SQL 前截获原始 SQL 与参数。
func (l *captureLogger) ParamsFilter(_ context.Context, sqlText string, params ...any) (string, []any) {
	l.sql = sqlText
	l.vars = append([]any(nil), params...)
	return sqlText, params
}

func (l *captureLogger) Trace(_ context.Context, begin time.Time, fc func() (string, int64), err error) {
	// 即使不输出 SQL 日志，链路追踪也需要调用 fc 触发 ParamsFilter 捕获 SQL。
	if err == nil && !l.db.debug && !l.db.dryRun && !trace.Enabled() {
		return
	}
	_, rows := fc()
	l.rows = rows
	l.cost = time.Since(begin)
}

// logCaptured 输出 captureLogger 捕获的 SQL 日志。
func (db *DB) logCaptured(ctx context.Context, cap *captureLogger, err error) {
	if cap == nil || (err == nil && !db.debug && !db.dryRun) {
		return
	}
	affected := cap.rows
	if db.dryRun {
		affected = -1
	}
	db.logSQL(ctx, cap.sql, cap.vars, cap.cost, db.dryRun, affected, err)
}
