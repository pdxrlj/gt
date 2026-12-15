package trace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/pdxrlj/gt/framework/logx"
)

func boolPtr(v bool) *bool { return &v }

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Level: "debug", Output: &buf})
	t.Cleanup(func() {
		_ = Shutdown(context.Background())
		slog.SetDefault(previous)
	})
	return &buf
}

func decodeTraceLogs(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode log %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func findSpanLog(logs []map[string]any, name string) map[string]any {
	for _, m := range logs {
		if m[logx.KeyEvent] == string(logx.EventTraceSpan) && m["name"] == name {
			return m
		}
	}
	return nil
}

func TestLocalModeSpans(t *testing.T) {
	buf := captureLogs(t)
	if err := Init(Config{Enabled: true, Mode: ModeLocal, ServiceName: "demo"}); err != nil {
		t.Fatal(err)
	}
	if !Enabled() || Mode() != ModeLocal {
		t.Fatalf("enabled=%v mode=%q", Enabled(), Mode())
	}
	if !RecordRequestEnabled() {
		t.Fatal("默认应记录请求参数")
	}

	ctx, root := Start(context.Background(), "GET /demo",
		WithKind(KindServer), WithAttr("http.request.method", "GET"))
	if len(root.TraceID()) != 32 || len(root.SpanID()) != 16 {
		t.Fatalf("root ids: trace=%q span=%q", root.TraceID(), root.SpanID())
	}
	if TraceID(ctx) != root.TraceID() || SpanID(ctx) != root.SpanID() {
		t.Fatalf("context ids mismatch")
	}

	childCtx, child := Start(ctx, "db.query", WithKind(KindClient), WithAttr("db.statement", "SELECT 1"))
	if TraceID(childCtx) != root.TraceID() || SpanID(childCtx) != child.SpanID() {
		t.Fatalf("child context ids mismatch")
	}
	child.SetAttr("db.rows_returned", 3)
	child.MarkError(errors.New("boom"))
	child.End()
	root.SetAttrs("http.response.status_code", 200)
	root.End()

	logs := decodeTraceLogs(t, buf.String())
	rootLog := findSpanLog(logs, "GET /demo")
	if rootLog == nil {
		t.Fatalf("missing root span log: %s", buf.String())
	}
	if rootLog["trace_id"] != root.TraceID() || rootLog["span_id"] != root.SpanID() {
		t.Fatalf("root log ids = %+v", rootLog)
	}
	if rootLog["kind"] != "server" || rootLog["span_status"] != "ok" || rootLog["http.request.method"] != "GET" {
		t.Fatalf("root log = %+v", rootLog)
	}
	if _, ok := rootLog["cost_ms"]; !ok {
		t.Fatalf("root log missing cost_ms: %+v", rootLog)
	}

	childLog := findSpanLog(logs, "db.query")
	if childLog == nil {
		t.Fatalf("missing child span log: %s", buf.String())
	}
	if childLog["trace_id"] != root.TraceID() || childLog["parent_span_id"] != root.SpanID() {
		t.Fatalf("child parent mismatch: %+v", childLog)
	}
	if childLog["span_status"] != "error" || childLog["err"] != "boom" {
		t.Fatalf("child error = %+v", childLog)
	}
	if childLog["db.rows_returned"] != float64(3) || childLog["db.statement"] != "SELECT 1" {
		t.Fatalf("child attrs = %+v", childLog)
	}
}

func TestDisabledIsNoop(t *testing.T) {
	buf := captureLogs(t)
	if err := Init(Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if Enabled() || Mode() != "" || RecordRequestEnabled() {
		t.Fatalf("disabled state wrong: enabled=%v mode=%q", Enabled(), Mode())
	}
	ctx, span := Start(context.Background(), "op", WithAttr("k", "v"))
	if TraceID(ctx) != "" || SpanID(ctx) != "" {
		t.Fatal("disabled trace should not create ids")
	}
	span.SetAttr("a", 1)
	span.SetAttrs("b", 2)
	span.AddEvent("evt", "k", "v")
	span.RecordError(errors.New("ignored"))
	span.SetStatus(StatusError, "x")
	span.MarkError(errors.New("ignored"))
	span.End()
	span.End()
	if buf.Len() != 0 {
		t.Fatalf("disabled trace should not log: %s", buf.String())
	}
}

func TestSanitize(t *testing.T) {
	captureLogs(t)
	if err := Init(Config{
		Enabled:    true,
		Mode:       ModeLocal,
		MaxAttrLen: 200,
		RedactKeys: []string{"phone"},
	}); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{
		"name":     "alice",
		"password": "123456",
		"phone":    "13800000000",
		"nested":   map[string]any{"access_token": "secret-token-value", "ok": true},
		"zzz_long": strings.Repeat("x", 200),
	}
	got := SanitizeJSON(payload)
	for _, secret := range []string{"123456", "13800000000", "secret-token-value"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q not redacted: %s", secret, got)
		}
	}
	if !strings.Contains(got, "[REDACTED]") || !strings.Contains(got, `"name":"alice"`) {
		t.Fatalf("sanitize json = %s", got)
	}
	if !strings.Contains(got, "truncated") {
		t.Fatalf("long value should be truncated: %s", got)
	}

	query := SanitizeQuery("name=alice&token=abc&password=123&phone=138")
	if strings.Contains(query, "abc") || strings.Contains(query, "123") || strings.Contains(query, "138") {
		t.Fatalf("query not redacted: %s", query)
	}
	if !strings.Contains(query, "name=alice") {
		t.Fatalf("query normal value lost: %s", query)
	}
	if s := SanitizeString(strings.Repeat("y", 300)); !strings.Contains(s, "truncated") {
		t.Fatalf("string not truncated: %s", s)
	}
}

func TestLocalHTTPPropagation(t *testing.T) {
	captureLogs(t)
	if err := Init(Config{Enabled: true, Mode: ModeLocal}); err != nil {
		t.Fatal(err)
	}
	in := http.Header{}
	in.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	ctx := ExtractHTTP(context.Background(), in)
	ctx, span := Start(ctx, "root")
	defer span.End()
	if span.TraceID() != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("trace id = %q", span.TraceID())
	}
	if span.local.parentID != "00f067aa0ba902b7" {
		t.Fatalf("parent id = %q", span.local.parentID)
	}
	out := http.Header{}
	InjectHTTP(ctx, out)
	want := "00-4bf92f3577b34da6a3ce929d0e0e4736-" + span.SpanID() + "-01"
	if out.Get("traceparent") != want || out.Get("X-Trace-ID") != span.TraceID() {
		t.Fatalf("injected headers = %+v", out)
	}
}

func TestOTelModeInitAndShutdown(t *testing.T) {
	captureLogs(t)
	if err := Init(Config{
		Enabled:     true,
		Mode:        ModeOTel,
		ServiceName: "demo",
		Endpoint:    "http://127.0.0.1:4318",
		SampleRatio: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if !Enabled() || Mode() != ModeOTel {
		t.Fatalf("otel state wrong: enabled=%v mode=%q", Enabled(), Mode())
	}
	// 不结束 Span，避免测试期间真正发起网络导出；仅校验 Span 上下文创建。
	ctx, span := Start(context.Background(), "otel.op", WithAttr("k", "v"))
	if TraceID(ctx) == "" || SpanID(ctx) == "" || span.TraceID() == "" {
		t.Fatalf("otel span ids empty: trace=%q span=%q", TraceID(ctx), SpanID(ctx))
	}
	// 重新 Init 为关闭状态，确保旧 Provider 被替换且不阻塞。
	if err := Init(Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if Enabled() {
		t.Fatal("trace should be disabled")
	}
}

func TestOTelModeExportsSpanAndPropagates(t *testing.T) {
	captureLogs(t)
	var (
		mu       sync.Mutex
		requests int
		path     string
		size     int
	)
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests++
		path = r.URL.Path
		size = len(body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	if err := Init(Config{
		Enabled:     true,
		Mode:        ModeOTel,
		ServiceName: "demo",
		Endpoint:    collector.URL,
		SampleRatio: 1,
	}); err != nil {
		t.Fatal(err)
	}
	in := http.Header{}
	in.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	ctx := ExtractHTTP(context.Background(), in)
	ctx, span := Start(ctx, "otel.op", WithKind(KindServer), WithAttr("http.request.method", "GET"))
	if span.TraceID() != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("trace id = %q", span.TraceID())
	}
	out := http.Header{}
	InjectHTTP(ctx, out)
	if out.Get("X-Trace-ID") != "4bf92f3577b34da6a3ce929d0e0e4736" ||
		!strings.HasPrefix(out.Get("traceparent"), "00-4bf92f3577b34da6a3ce929d0e0e4736-") {
		t.Fatalf("injected headers = %+v", out)
	}
	span.SetAttr("app.biz_code", 200)
	span.End()
	if err := Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if requests == 0 || path != "/v1/traces" || size == 0 {
		t.Fatalf("collector requests=%d path=%q size=%d", requests, path, size)
	}
}

func TestInitRejectsUnknownMode(t *testing.T) {
	captureLogs(t)
	if err := Init(Config{Enabled: true, Mode: "zipkin"}); err == nil {
		t.Fatal("unknown mode should fail")
	}
	if Enabled() {
		t.Fatal("failed init should not enable trace")
	}
}
