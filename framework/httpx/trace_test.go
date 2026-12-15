package httpx

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pdxrlj/gt/framework/logx"
	"github.com/pdxrlj/gt/framework/trace"
)

func initTraceTest(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Level: "debug", Output: &buf})
	if err := trace.Init(trace.Config{Enabled: true, Mode: trace.ModeLocal, ServiceName: "test"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = trace.Shutdown(context.Background())
		slog.SetDefault(previous)
	})
	return &buf
}

func findSpanByName(logs []map[string]any, name string) map[string]any {
	for _, m := range logs {
		if m[logx.KeyEvent] == string(logx.EventTraceSpan) && m["name"] == name {
			return m
		}
	}
	return nil
}

func TestHTTPTraceSpansAndParams(t *testing.T) {
	buf := initTraceTest(t)
	e := New(WithoutRouteTable())

	type req struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	type res struct {
		OK bool `json:"ok"`
	}
	auth := func(ctx *Context) error { return nil }
	e.POST("/trace/:id", func(ctx *Context, r req) (*Response[res], error) {
		ctx.Log("demo", logx.Event("demo.called"), "处理请求").Str("name", r.Name).Info()
		return OK(res{OK: true}), nil
	}, auth)

	body := `{"name":"alice","password":"123456"}`
	httpReq := httptest.NewRequest(http.MethodPost, "/trace/42?name=alice&token=secret-token", strings.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httpReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("X-Trace-ID"); got != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Fatalf("X-Trace-ID = %q", got)
	}

	logs := decodeLogLines(t, buf.String())
	root := findSpanByName(logs, "POST /trace/:id")
	if root == nil {
		t.Fatalf("missing root span: %s", buf.String())
	}
	if root["trace_id"] != "4bf92f3577b34da6a3ce929d0e0e4736" || root["parent_span_id"] != "00f067aa0ba902b7" {
		t.Fatalf("root trace context = %+v", root)
	}
	if root["kind"] != "server" || root["http.request.method"] != "POST" || root["http.response.status_code"] != float64(200) {
		t.Fatalf("root attrs = %+v", root)
	}
	query, _ := root["url.query"].(string)
	if strings.Contains(query, "secret-token") || !strings.Contains(query, "name=alice") {
		t.Fatalf("url.query not sanitized: %q", query)
	}
	params, _ := root["request.params"].(string)
	if strings.Contains(params, "123456") || !strings.Contains(params, "alice") {
		t.Fatalf("request.params not sanitized: %q", params)
	}
	pathParams, _ := root["request.path_params"].(string)
	if !strings.Contains(pathParams, `"id":"42"`) {
		t.Fatalf("request.path_params = %q", pathParams)
	}

	// 请求日志与业务日志都应携带 trace_id/span_id。
	done := findLog(logs, string(logx.EventRequestDone))
	if done == nil || done["trace_id"] != root["trace_id"] || done["span_id"] != root["span_id"] {
		t.Fatalf("request.done log = %+v", done)
	}
	biz := findLog(logs, "demo.called")
	if biz == nil || biz["trace_id"] != root["trace_id"] || biz["span_id"] != root["span_id"] {
		t.Fatalf("business log = %+v", biz)
	}

	// 中间件与 handler 各自有子 Span，父 Span 都是根 Span。
	rootID, _ := root["span_id"].(string)
	var middlewareSpan, handlerSpan map[string]any
	for _, m := range logs {
		if m[logx.KeyEvent] != string(logx.EventTraceSpan) {
			continue
		}
		name, _ := m["name"].(string)
		if strings.HasPrefix(name, "middleware ") && m["parent_span_id"] == rootID {
			middlewareSpan = m
		}
		if name != "POST /trace/:id" && !strings.HasPrefix(name, "middleware ") && m["parent_span_id"] == rootID {
			handlerSpan = m
		}
	}
	if middlewareSpan == nil {
		t.Fatalf("missing middleware span: %s", buf.String())
	}
	if handlerSpan == nil {
		t.Fatalf("missing handler span: %s", buf.String())
	}
}

func TestHTTPTraceErrorSpan(t *testing.T) {
	buf := initTraceTest(t)
	e := New(WithoutRouteTable())
	type emptyReq struct{}
	e.GET("/fail", func(ctx *Context, _ emptyReq) (*Response[struct{}], error) {
		return nil, NewError(http.StatusInternalServerError, "boom")
	})
	rec := serve(t, e, http.MethodGet, "/fail", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	logs := decodeLogLines(t, buf.String())
	root := findSpanByName(logs, "GET /fail")
	if root == nil {
		t.Fatalf("missing root span: %s", buf.String())
	}
	if root["span_status"] != "error" || root["err"] == nil {
		t.Fatalf("error span = %+v", root)
	}
	if root["app.biz_code"] != float64(http.StatusInternalServerError) {
		t.Fatalf("biz code = %+v", root)
	}
}
