package database

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/pdxrlj/gt/framework/trace"
)

const gormTraceSpanKey = "gt:trace_span"

// registerGormTracing 为 db.Gorm()/tx.Gorm() 的直接调用注册链路追踪回调。
// 框架内部 Model 与原生 SQL 已手工埋点并通过 trace.MarkInstrumented 标记，
// 这些调用会被跳过，避免出现重复 Span。
func registerGormTracing(g *gorm.DB) {
	if g == nil {
		return
	}
	cb := g.Callback()
	_ = cb.Create().Before("gorm:create").Register("gt:trace_before_create", gormTraceBefore("create"))
	_ = cb.Create().After("gorm:after_create").Register("gt:trace_after_create", gormTraceAfter())
	_ = cb.Query().Before("gorm:query").Register("gt:trace_before_query", gormTraceBefore("query"))
	_ = cb.Query().After("gorm:after_query").Register("gt:trace_after_query", gormTraceAfter())
	_ = cb.Update().Before("gorm:update").Register("gt:trace_before_update", gormTraceBefore("update"))
	_ = cb.Update().After("gorm:after_update").Register("gt:trace_after_update", gormTraceAfter())
	_ = cb.Delete().Before("gorm:delete").Register("gt:trace_before_delete", gormTraceBefore("delete"))
	_ = cb.Delete().After("gorm:after_delete").Register("gt:trace_after_delete", gormTraceAfter())
	_ = cb.Row().Before("gorm:row").Register("gt:trace_before_row", gormTraceBefore("query"))
	_ = cb.Row().After("gorm:row").Register("gt:trace_after_row", gormTraceAfter())
	_ = cb.Raw().Before("gorm:raw").Register("gt:trace_before_raw", gormTraceBefore("raw"))
	_ = cb.Raw().After("gorm:raw").Register("gt:trace_after_raw", gormTraceAfter())
}

func gormTraceBefore(op string) func(*gorm.DB) {
	return func(tx *gorm.DB) {
		if !trace.Enabled() || tx == nil || tx.Statement == nil {
			return
		}
		ctx := tx.Statement.Context
		if ctx == nil {
			ctx = context.Background()
		}
		if trace.IsInstrumented(ctx) {
			return
		}
		attrs := []any{"db.operation", strings.ToUpper(op)}
		if tx.Statement.Table != "" {
			attrs = append(attrs, "db.table", tx.Statement.Table)
		}
		ctx, span := trace.Start(ctx, "gorm."+op,
			trace.WithKind(trace.KindClient), trace.WithAttrs(attrs...))
		tx.Statement.Context = ctx
		tx.InstanceSet(gormTraceSpanKey, span)
	}
}

func gormTraceAfter() func(*gorm.DB) {
	return func(tx *gorm.DB) {
		if tx == nil || tx.Statement == nil {
			return
		}
		raw, ok := tx.InstanceGet(gormTraceSpanKey)
		if !ok {
			return
		}
		span, _ := raw.(*trace.Span)
		if span == nil {
			return
		}
		if tx.Statement.Table != "" {
			span.SetAttr("db.table", tx.Statement.Table)
		}
		if tx.Statement.SQL.Len() > 0 {
			span.SetAttr("db.statement", trace.SanitizeString(tx.Statement.SQL.String()))
			if trace.RecordDBArgsEnabled() && len(tx.Statement.Vars) > 0 {
				span.SetAttr("db.statement.parameters", trace.SanitizeString(formatArgs(tx.Statement.Vars)))
			}
		}
		if tx.Error != nil {
			span.MarkError(tx.Error)
		} else if tx.RowsAffected >= 0 {
			span.SetAttr("db.rows_affected", tx.RowsAffected)
		}
		span.End()
	}
}
