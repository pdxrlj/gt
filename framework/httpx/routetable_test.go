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
