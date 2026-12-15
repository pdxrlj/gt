package trace

import (
	"context"
	"strings"
	"time"

	"github.com/pdxrlj/gt/framework/logx"
)

// localData 保存本地轻量模式下一个 Span 的完整信息，End 时输出为一条 trace.span 日志。
type localData struct {
	traceID   string
	spanID    string
	parentID  string
	name      string
	kind      SpanKind
	start     time.Time
	attrs     []any
	events    []string
	errs      []error
	status    StatusCode
	statusMsg string
}

func (d *localData) emit() {
	if d == nil {
		return
	}
	entry := logx.At(context.Background(), "trace", logx.EventTraceSpan, "链路 Span").
		Str(logx.KeyTraceID, d.traceID).
		Str(logx.KeySpanID, d.spanID).
		Str("name", d.name).
		Str("kind", d.kind.String()).
		Int64(logx.KeyCostMS, time.Since(d.start).Milliseconds())
	if d.parentID != "" {
		entry = entry.Str("parent_span_id", d.parentID)
	}
	if d.status == StatusError {
		entry = entry.Str("span_status", "error")
	} else {
		entry = entry.Str("span_status", "ok")
	}
	if d.statusMsg != "" {
		entry = entry.Str("status_message", SanitizeString(d.statusMsg))
	}
	if len(d.attrs) > 0 {
		entry = entry.Fields(d.attrs...)
	}
	if len(d.events) > 0 {
		entry = entry.Str("events", SanitizeString(strings.Join(d.events, "; ")))
	}
	if len(d.errs) > 0 {
		entry = entry.Err(d.errs[len(d.errs)-1])
	}
	if d.status == StatusError || len(d.errs) > 0 {
		entry.Error()
		return
	}
	entry.Info()
}
