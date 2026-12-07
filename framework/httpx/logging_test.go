package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/pdxrlj/gt_template/framework/logx"
)

func decodeLogLines(t *testing.T, raw string) []map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func findLog(logs []map[string]any, event string) map[string]any {
	for _, m := range logs {
		if m[logx.KeyEvent] == event {
			return m
		}
	}
	return nil
}

func TestRequestLoggingFollowsEventSpec(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	e := New()
	e.GET("/log/:id", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		ctx.Log("demo", logx.Event("demo.called"), "业务事件").Str("name", r.Name).Info()
		return OK(bindRes{Message: ctx.RequestID()}), nil
	})

	rec := serve(t, e, http.MethodGet, "/log/7?name=n", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	logs := decodeLogLines(t, buf.String())
	done := findLog(logs, string(logx.EventRequestDone))
	if done == nil {
		t.Fatalf("missing request.done log: %s", buf.String())
	}
	if done[logx.KeyModule] != logModule || done[logx.KeyCode] != float64(http.StatusOK) {
		t.Fatalf("done log = %+v", done)
	}
	if done[logx.KeyHTTPStatus] != float64(http.StatusOK) {
		t.Fatalf("done log http_status = %+v", done)
	}
	requestID, _ := done[logx.KeyRequestID].(string)
	if requestID == "" {
		t.Fatalf("missing request_id: %+v", done)
	}
	if body := decodeBody[Response[bindRes]](t, rec); body.Data.Message != requestID {
		t.Fatalf("handler request_id = %q, want %q", body.Data.Message, requestID)
	}

	biz := findLog(logs, "demo.called")
	if biz == nil || biz[logx.KeyModule] != "demo" || biz[logx.KeyRequestID] != requestID || biz["name"] != "n" {
		t.Fatalf("business log = %+v", biz)
	}
	if _, ok := done[logx.KeyCostMS]; !ok {
		t.Fatalf("done log missing cost_ms: %+v", done)
	}
}

// 验证 Context.Logger 预设 module 后，链上不需要重复写 module。
func TestContextLoggerPresetModule(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	e := New()
	e.GET("/lg", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		ctx.Logger("demo").Event(logx.Event("demo.logged"), "预设模块").Info()
		return OK(bindRes{}), nil
	})

	if rec := serve(t, e, http.MethodGet, "/lg", ""); rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	logs := decodeLogLines(t, buf.String())
	biz := findLog(logs, "demo.logged")
	if biz == nil || biz[logx.KeyModule] != "demo" {
		t.Fatalf("preset module log = %+v", biz)
	}
}

// 验证业务错误记 warn、未知错误记 error。
func TestErrorLogLevelByErrorKind(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	e := New()
	e.GET("/biz", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return nil, ErrConflict("冲突")
	})
	e.GET("/boom", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return nil, errors.New("boom")
	})

	serve(t, e, http.MethodGet, "/biz", "")
	serve(t, e, http.MethodGet, "/boom", "")

	logs := decodeLogLines(t, buf.String())
	var bizLevel, boomLevel string
	for _, m := range logs {
		if m[logx.KeyEvent] != string(logx.EventHandlerError) {
			continue
		}
		switch m[logx.KeyPath] {
		case "/biz":
			bizLevel, _ = m["level"].(string)
		case "/boom":
			boomLevel, _ = m["level"].(string)
		}
	}
	if bizLevel != "WARN" {
		t.Fatalf("biz error level = %q, want WARN", bizLevel)
	}
	if boomLevel != "ERROR" {
		t.Fatalf("unknown error level = %q, want ERROR", boomLevel)
	}
}

// 验证 request.start 不会重复输出 request_id。
func TestRequestStartDoesNotDuplicateRequestID(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Level: "debug", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	e := New()
	e.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return OK(bindRes{}), nil
	})
	serve(t, e, http.MethodGet, "/v", "")

	raw := buf.String()
	if n := strings.Count(raw, `"request_id"`); n == 0 {
		t.Fatalf("request_id missing: %s", raw)
	}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if !strings.Contains(line, string(logx.EventRequestStart)) {
			continue
		}
		if strings.Count(line, `"request_id"`) != 1 {
			t.Fatalf("request.start duplicated request_id: %s", line)
		}
	}
}

func TestErrorLogsCarryEventAndErrField(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	logx.Init(logx.Config{App: "test", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	e := New()
	e.GET("/boom", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return nil, errors.New("boom")
	})

	rec := serve(t, e, http.MethodGet, "/boom", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	logs := decodeLogLines(t, buf.String())
	handlerErr := findLog(logs, string(logx.EventHandlerError))
	if handlerErr == nil || handlerErr[logx.KeyErr] != "boom" {
		t.Fatalf("handler error log = %+v", handlerErr)
	}
	done := findLog(logs, string(logx.EventRequestDone))
	if done == nil || done[logx.KeyCode] != float64(http.StatusInternalServerError) {
		t.Fatalf("done log = %+v", done)
	}
	// 内部错误细节只出现在日志里，响应体不得包含。
	if strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("error detail leaked to client: %s", rec.Body.String())
	}
}
