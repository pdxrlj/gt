package database

import (
	"context"
	"strings"

	"github.com/pdxrlj/gt/framework/trace"
)

// dbSystem 返回链路追踪使用的数据库类型标识（遵循 OTel 语义约定）。
func (db *DB) dbSystem() string {
	if db.gormDB != nil && db.gormDB.Dialector != nil {
		switch name := strings.ToLower(db.gormDB.Dialector.Name()); name {
		case "postgres":
			return "postgresql"
		case "mysql":
			return "mysql"
		case "sqlite":
			return "sqlite"
		default:
			if name != "" {
				return name
			}
		}
	}
	return db.driver
}

// startDBSpan 创建数据库子 Span，并标记 context 避免 GORM 回调重复埋点。
func (db *DB) startDBSpan(ctx context.Context, op string, attrs ...any) (context.Context, *trace.Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !trace.Enabled() {
		return ctx, nil
	}
	base := []any{
		"db.system", db.dbSystem(),
		"db.operation", strings.ToUpper(op),
		"db.group", db.group,
	}
	base = append(base, attrs...)
	ctx, span := trace.Start(ctx, "db."+strings.ToLower(op),
		trace.WithKind(trace.KindClient), trace.WithAttrs(base...))
	return trace.MarkInstrumented(ctx), span
}

// startDBSpan 是 Model 侧的便捷入口。
func (m *Model) startDBSpan(ctx context.Context, op string, attrs ...any) (context.Context, *trace.Span) {
	if m.db == nil {
		return ctx, nil
	}
	return m.db.startDBSpan(ctx, op, attrs...)
}

// startRawSpan 为原生 SQL 创建 Span；未启用追踪时返回 nil Span（方法均 nil 安全）。
func (db *DB) startRawSpan(ctx context.Context, spanName, operation, query string) (context.Context, *trace.Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !trace.Enabled() {
		return ctx, nil
	}
	ctx, span := trace.Start(ctx, "db."+spanName,
		trace.WithKind(trace.KindClient),
		trace.WithAttrs(
			"db.system", db.dbSystem(),
			"db.operation", operation,
			"db.group", db.group,
			"db.statement", trace.SanitizeString(query),
		))
	return trace.MarkInstrumented(ctx), span
}

// recordDBSpan 把 SQL、参数、影响行数与错误写入 Span（End 由调用方 defer 负责）。
func recordDBSpan(span *trace.Span, cap *captureLogger, err error, rows int64, rowsKey string) {
	if span == nil {
		return
	}
	if cap != nil && cap.sql != "" {
		span.SetAttr("db.statement", trace.SanitizeString(cap.sql))
		if trace.RecordDBArgsEnabled() && len(cap.vars) > 0 {
			span.SetAttr("db.statement.parameters", trace.SanitizeString(formatArgs(cap.vars)))
		}
	}
	if err != nil {
		span.MarkError(err)
		return
	}
	if rows >= 0 && rowsKey != "" {
		span.SetAttr(rowsKey, rows)
	}
}
