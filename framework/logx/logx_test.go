package logx

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type testError string

func (e testError) Error() string { return string(e) }

func errorsNew(s string) error { return testError(s) }

func decodeLines(t *testing.T, raw string) []map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("decode line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestInitAndContextFields(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	logger := Init(Config{App: "test", Level: "info", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })
	if logger == nil {
		t.Fatal("Init returned nil logger")
	}

	ctx := With(context.Background(), "tenant", "t1")
	ctx, id := EnsureRequestID(ctx)
	if id == "" {
		t.Fatal("request id is empty")
	}
	ctx = With(ctx, "step", "login")

	Info(ctx, "auth", Event("login.success"), "登录成功", "user", "u1")
	Error(ctx, "auth", Event("store.failed"), "落库失败", errorsNew("db down"))

	logs := decodeLines(t, buf.String())
	if len(logs) != 2 {
		t.Fatalf("log lines = %d, want 2: %q", len(logs), buf.String())
	}
	first, second := logs[0], logs[1]

	for _, m := range []map[string]any{first, second} {
		if m[KeyModule] != "auth" || m[KeyRequestID] != id || m["tenant"] != "t1" || m["step"] != "login" {
			t.Fatalf("context fields not inherited: %+v", m)
		}
	}
	if first[KeyEvent] != "login.success" || first["user"] != "u1" {
		t.Fatalf("first = %+v", first)
	}
	if second[KeyEvent] != "store.failed" || second[KeyErr] != "db down" {
		t.Fatalf("second = %+v", second)
	}
}

func TestNewDoesNotTouchDefault(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })

	logger := New(Config{App: "isolated", Format: "json", Output: &buf})
	if logger == slog.Default() {
		t.Fatal("New must not replace the default logger")
	}
	Info(context.Background(), "m", Event("e"), "still default")
	if buf.Len() != 0 {
		t.Fatalf("New logger wrote to its own buffer: %q", buf.String())
	}

	SetDefault(logger)
	Info(context.Background(), "m", Event("e"), "now custom")
	if !strings.Contains(buf.String(), "now custom") {
		t.Fatalf("SetDefault did not take effect: %q", buf.String())
	}
}

func TestEnsureRequestIDReusesExisting(t *testing.T) {
	ctx := With(context.Background(), KeyRequestID, "fixed-id")
	got, id := EnsureRequestID(ctx)
	if id != "fixed-id" || got != ctx {
		t.Fatalf("id = %q, same ctx = %v", id, got == ctx)
	}

	_, first := EnsureRequestID(context.Background())
	_, second := EnsureRequestID(context.Background())
	if first == "" || second == "" || first == second {
		t.Fatalf("request ids = %q, %q", first, second)
	}
}

func TestChainAPI(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "shop", Level: "debug", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	ctx := With(context.Background(), "tenant", "t1")
	Ctx(ctx).Module("order").Event("order.created").Msg("订单创建").
		Str("order_id", "o1").Int("amount", 42).Info()
	At(ctx, "order", Event("order.failed"), "订单失败").Err(errorsNew("boom")).Error()

	logs := decodeLines(t, buf.String())
	if len(logs) != 2 {
		t.Fatalf("log lines = %d, want 2: %q", len(logs), buf.String())
	}
	created, failed := logs[0], logs[1]

	if created["app"] != "shop" || created[KeyModule] != "order" || created[KeyEvent] != "order.created" {
		t.Fatalf("created = %+v", created)
	}
	if created["tenant"] != "t1" || created["order_id"] != "o1" || created["amount"] != float64(42) {
		t.Fatalf("created fields = %+v", created)
	}
	if failed[KeyErr] != "boom" || failed[KeyEvent] != "order.failed" {
		t.Fatalf("failed = %+v", failed)
	}
}

// 验证 Entry 是值语义：复用的基础 Entry 不会被后续链式调用污染。
func TestEntryIsImmutable(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "shop", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	base := At(context.Background(), "order", Event("order.base"), "基础")
	first := base.Str("order_id", "o1").Info()
	second := base.Str("order_id", "o2").Info()
	if first == second {
		t.Fatal("chained entries must be distinct instances")
	}

	logs := decodeLines(t, buf.String())
	if len(logs) != 2 {
		t.Fatalf("log lines = %d, want 2: %q", len(logs), buf.String())
	}
	if logs[0]["order_id"] != "o1" || logs[1]["order_id"] != "o2" {
		t.Fatalf("entries leaked into each other: %+v %+v", logs[0], logs[1])
	}
	for _, m := range logs {
		if m[KeyEvent] != "order.base" || m[KeyModule] != "order" {
			t.Fatalf("base fields changed: %+v", m)
		}
	}
}

// 验证 Logger 预设 module 后，链上不再需要重复写 module。
func TestForPresetModule(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "shop", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	ctx := With(context.Background(), KeyRequestID, "rid-1")
	lg := For(ctx, "hello")
	lg.Event(Event("hello.greeted"), "生成问候").Str("name", "gt").Info()
	lg.Error(Event("hello.failed"), "生成失败", errorsNew("boom"))

	logs := decodeLines(t, buf.String())
	if len(logs) != 2 {
		t.Fatalf("log lines = %d, want 2: %q", len(logs), buf.String())
	}
	for _, m := range logs {
		if m[KeyModule] != "hello" || m[KeyRequestID] != "rid-1" {
			t.Fatalf("preset module/ctx not applied: %+v", m)
		}
	}
	if logs[1][KeyErr] != "boom" {
		t.Fatalf("error field = %+v", logs[1])
	}
}

// 验证收尾方法返回自身，可以继续追加字段再输出一次。
func TestTerminalReturnsEntry(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "shop", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	entry := At(context.Background(), "order", Event("order.created"), "订单创建").Str("id", "o1")
	entry.Info()
	entry.Int("retry", 1).Warn()

	logs := decodeLines(t, buf.String())
	if len(logs) != 2 {
		t.Fatalf("log lines = %d, want 2: %q", len(logs), buf.String())
	}
	if _, ok := logs[0]["retry"]; ok {
		t.Fatalf("first log must not contain later field: %+v", logs[0])
	}
	if logs[1]["retry"] != float64(1) || logs[1]["id"] != "o1" {
		t.Fatalf("second log = %+v", logs[1])
	}
}

// 验证文本日志的时间格式与级别对齐，且不输出 ANSI 控制码。
func TestPrettyTextFormat(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "test", Format: "text", Color: "never", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	Info(context.Background(), "m", Event("e"), "格式化日志")
	Error(context.Background(), "m", Event("e2"), "错误日志", errorsNew("boom"))

	got := buf.String()
	// 新格式：主信息一行，字段缩进一行，不再有 time=/level= 前缀。
	if !strings.Contains(got, "INFO     格式化日志") || !strings.Contains(got, "ERROR    错误日志") {
		t.Fatalf("主信息排版不符: %q", got)
	}
	if !strings.Contains(got, "  └─ ") || !strings.Contains(got, "module=m") {
		t.Fatalf("字段行缺失: %q", got)
	}
	if strings.Contains(got, "T1") || strings.Contains(got, "+08:00") {
		t.Fatalf("时间仍是 RFC3339: %q", got)
	}
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("Color=never 不应有 ANSI: %q", got)
	}
	// 形如 2026-12-07 17:04:49.123
	re := `\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3}`
	if matched, _ := regexp.MatchString(re, got); !matched {
		t.Fatalf("时间格式不符: %q", got)
	}
}

// 验证 Color=always 时级别使用色块，err 字段标红。
func TestPrettyColorAlways(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "test", Format: "text", Color: "always", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	Info(context.Background(), "m", Event("e"), "信息")
	Error(context.Background(), "m", Event("e2"), "错误", errorsNew("boom"))

	got := buf.String()
	if !strings.Contains(got, badgeInfo) {
		t.Fatalf("INFO 色块缺失: %q", got)
	}
	if !strings.Contains(got, badgeError) {
		t.Fatalf("ERROR 色块缺失: %q", got)
	}
	if !strings.Contains(got, colorRed+"boom") {
		t.Fatalf("err 未标红: %q", got)
	}
}

// 验证 JSON 模式时间被格式化但不注入颜色，仍是合法 JSON。
// 重定向到普通文件时，即使处于 Windows Terminal（WT_SESSION 存在）也不应着色。
func TestAutoColorDisabledForRedirectedFile(t *testing.T) {
	t.Setenv("WT_SESSION", "test-session")
	path := filepath.Join(t.TempDir(), "out.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	logger := New(Config{App: "test", Format: "text", Color: "auto", Output: f})
	logger.Info("重定向到文件")
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\x1b[") {
		t.Fatalf("重定向到文件不应包含 ANSI: %q", string(data))
	}
}

func TestJSONTimeFormatWithoutColor(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "test", Format: "json", Color: "always", TimeFormat: "2006-01-02 15:04:05.000", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	Info(context.Background(), "m", Event("e"), "json 日志")

	logs := decodeLines(t, buf.String())
	if len(logs) != 1 {
		t.Fatalf("log lines = %d, want 1", len(logs))
	}
	tm, _ := logs[0]["time"].(string)
	if matched, _ := regexp.MatchString(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3}$`, tm); !matched {
		t.Fatalf("time = %q", tm)
	}
	if strings.Contains(buf.String(), "\x1b[") {
		t.Fatalf("JSON 不应有 ANSI: %q", buf.String())
	}
}
func TestNilContextAndEntryAreSafe(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "safe", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	//nolint:staticcheck // 故意传 nil 验证兜底
	Ctx(nil).Module("m").Event("e").Msg("nil ctx").Info()
	var nilEntry *Entry
	nilEntry.Info()

	if !strings.Contains(buf.String(), "nil ctx") {
		t.Fatalf("nil ctx log missing: %q", buf.String())
	}
}

// 验证 caller 自动指向业务代码的书写位置，而不是 logx 内部栈帧。
func TestCallerPointsToBusinessCode(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "test", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	Info(context.Background(), "m", Event("pkg"), "包级函数")
	At(context.Background(), "m", Event("at"), "合并入口").Info()
	Ctx(context.Background()).Module("m").Event(Event("chain")).Msg("链式").Info()
	For(context.Background(), "m").Event(Event("logger"), "预设 module").Info()

	logs := decodeLines(t, buf.String())
	if len(logs) != 4 {
		t.Fatalf("log lines = %d, want 4: %q", len(logs), buf.String())
	}
	for _, m := range logs {
		caller, _ := m[KeyCaller].(string)
		if !strings.Contains(caller, "logx_test.go:") {
			t.Fatalf("caller = %q, want 本测试文件", caller)
		}
		if strings.Contains(caller, "/logx.go:") {
			t.Fatalf("caller 落在了 logx 内部: %q", caller)
		}
	}
}

// 验证显式传入 caller 时不会被自动值覆盖。
func TestExplicitCallerWins(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "test", Format: "json", Output: &buf})
	t.Cleanup(func() { slog.SetDefault(previous) })

	Info(context.Background(), "m", Event("e"), "手动指定", KeyCaller, "custom:1")

	logs := decodeLines(t, buf.String())
	if len(logs) != 1 || logs[0][KeyCaller] != "custom:1" {
		t.Fatalf("caller = %+v", logs)
	}
}

// 验证 Config.DisableCaller 能关掉 caller 字段。
func TestCallerCanBeDisabled(t *testing.T) {
	var buf bytes.Buffer
	previous := slog.Default()
	Init(Config{App: "test", Format: "json", Output: &buf, DisableCaller: true})
	t.Cleanup(func() {
		SetCallerEnabled(true)
		slog.SetDefault(previous)
	})

	if CallerEnabled() {
		t.Fatal("DisableCaller 未生效")
	}
	Info(context.Background(), "m", Event("e"), "无 caller")

	logs := decodeLines(t, buf.String())
	if len(logs) != 1 {
		t.Fatalf("log lines = %d, want 1", len(logs))
	}
	if _, ok := logs[0][KeyCaller]; ok {
		t.Fatalf("caller 不应出现: %+v", logs[0])
	}
}
