package httpx

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// 测试期间把默认路由表输出静音，避免污染 go test 的输出。
func TestMain(m *testing.M) {
	SetDefaultRouteWriter(io.Discard)
	os.Exit(m.Run())
}

// 验证路由表中间件默认开启：首个请求打印一次，之后不再重复。
func TestRouteTableMiddlewarePrintsOnce(t *testing.T) {
	var buf bytes.Buffer
	e := New(WithRouteWriter(&buf))
	if !e.RouteTableEnabled() {
		t.Fatal("路由表中间件应默认开启")
	}
	e.GET("/deals/:id", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return OK(bindRes{Message: "ok"}), nil
	})
	e.Raw(http.MethodGet, "/healthz", Health)

	serve(t, e, http.MethodGet, "/healthz", "")

	first := buf.String()
	for _, want := range []string{"ADDRESS", "METHOD", "ROUTE", "HANDLER", "MIDDLEWARE", "/deals/:id", "/healthz", "example.com"} {
		if !strings.Contains(first, want) {
			t.Fatalf("路由表缺少 %q:\n%s", want, first)
		}
	}

	serve(t, e, http.MethodGet, "/deals/1?name=x", "")
	if buf.String() != first {
		t.Fatalf("路由表只应打印一次:\n%s", buf.String())
	}
}

// 验证 PrintRoutesOnce 只输出一次，Server 启动时已打印则请求不再重复。
func TestPrintRoutesOnce(t *testing.T) {
	var buf bytes.Buffer
	e := New(WithRouteWriter(&buf))
	e.Raw(http.MethodGet, "/healthz", Health)

	e.PrintRoutesOnce(":8080")
	first := buf.String()
	if !strings.Contains(first, "/healthz") || !strings.Contains(first, ":8080") {
		t.Fatalf("首次打印失败:\n%s", first)
	}
	e.PrintRoutesOnce("127.0.0.1:9999")
	serve(t, e, http.MethodGet, "/healthz", "")
	if buf.String() != first {
		t.Fatalf("PrintRoutesOnce 后不应重复打印:\n%s", buf.String())
	}
}

// 验证原生路由与未注册路由同样会触发路由表打印。
func TestRouteTableTriggeredByRawAndNotFound(t *testing.T) {
	var buf bytes.Buffer
	e := New(WithRouteWriter(&buf))
	e.Raw(http.MethodGet, "/healthz", Health)

	serve(t, e, http.MethodGet, "/nope", "")

	if !strings.Contains(buf.String(), "/healthz") {
		t.Fatalf("未注册路由也应触发路由表:\n%s", buf.String())
	}
}

// 验证 WithoutRouteTable 关闭自动打印，但手工 PrintRoutes 仍然可用。
func TestWithoutRouteTable(t *testing.T) {
	var buf bytes.Buffer
	e := New(WithoutRouteTable(), WithRouteWriter(&buf))
	if e.RouteTableEnabled() {
		t.Fatal("WithoutRouteTable 未生效")
	}
	e.Raw(http.MethodGet, "/healthz", Health)

	serve(t, e, http.MethodGet, "/healthz", "")
	if buf.Len() != 0 {
		t.Fatalf("关闭后不应自动打印:\n%s", buf.String())
	}

	e.PrintRoutes(":8080")
	if !strings.Contains(buf.String(), "/healthz") || !strings.Contains(buf.String(), ":8080") {
		t.Fatalf("手工打印路由表失败:\n%s", buf.String())
	}
}

// 验证路由表对齐：所有表格行显示宽度一致、表头下仅一条数据分隔线、
// 短路径行也会补齐列宽（历史 bug：/healthz 行不补空格导致错位）。
func TestRenderRouteTableAlignment(t *testing.T) {
	e := New(WithoutRouteTable())
	e.GET("/api/v1/hello", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return OK(bindRes{Message: "ok"}), nil
	})
	e.Raw(http.MethodGet, "/healthz", Health)

	table, count := e.renderRouteTable(":18099")
	if count != 2 {
		t.Fatalf("路由条数 = %d，应为 2", count)
	}
	lines := strings.Split(strings.TrimRight(table, "\n"), "\n")
	// 标题行 + 上边框 + 表头 + 表头分隔线 + 2 行数据 + 下边框
	if len(lines) != 7 {
		t.Fatalf("表格行数 = %d，应为 7:\n%s", len(lines), table)
	}
	if !strings.HasPrefix(lines[0], "ADDRESS") || !strings.Contains(lines[0], ":18099") {
		t.Errorf("标题行缺少监听地址: %q", lines[0])
	}

	separators := 0
	for _, line := range lines[1:] {
		if strings.Contains(line, "├") {
			separators++
		}
		if w := displayWidth(line); w != displayWidth(lines[1]) {
			t.Errorf("行显示宽度 %d 与表体 %d 不一致: %q", w, displayWidth(lines[1]), line)
		}
	}
	if separators != 1 {
		t.Errorf("表头下分隔线 = %d 条，应为 1 条", separators)
	}
	for _, line := range lines[4:6] {
		if !strings.HasPrefix(line, "│ ") || !strings.HasSuffix(line, " │") {
			t.Errorf("数据行未正确补齐列宽: %q", line)
		}
	}
}

// 验证 displayWidth：ANSI 转义不计宽，CJK 全角字符计 2。
func TestDisplayWidth(t *testing.T) {
	cases := map[string]int{
		"hello":             5,
		"│":                 1,
		"\x1b[36mOK\x1b[0m": 2,
		"路由表":               6,
		"混合abc":             7,
	}
	for in, want := range cases {
		if got := displayWidth(in); got != want {
			t.Errorf("displayWidth(%q) = %d，应为 %d", in, got, want)
		}
	}
}

// 验证路由注册之后再开启路由表中间件依然生效（echo 的中间件链在请求时组装）。
func TestEnableRouteTableAfterRoutesRegistered(t *testing.T) {
	var buf bytes.Buffer
	e := New(WithoutRouteTable(), WithRouteWriter(&buf))
	e.Raw(http.MethodGet, "/healthz", Health)

	e.EnableRouteTable()
	if !e.RouteTableEnabled() {
		t.Fatal("EnableRouteTable 未生效")
	}

	serve(t, e, http.MethodGet, "/healthz", "")
	if !strings.Contains(buf.String(), "/healthz") {
		t.Fatalf("事后开启未打印路由表:\n%s", buf.String())
	}
}
