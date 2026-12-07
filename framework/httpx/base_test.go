package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

type bindReq struct {
	ID   int    `param:"id" query:"id" json:"id"`
	Name string `query:"name" json:"name"`
}

type bindRes struct {
	Message string `json:"message"`
	ID      int    `json:"id"`
}

func serve(t *testing.T, e *Base, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestGETBindsRequestAndReturnsData(t *testing.T) {
	e := New()
	var got bindReq
	e.GET("/deals/:id", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		if ctx == nil || ctx.Context == nil {
			t.Fatal("request context must not be nil")
		}
		got = r
		return &Response[bindRes]{Data: bindRes{Message: "ok", ID: r.ID}}, nil
	})

	rec := serve(t, e, http.MethodGet, "/deals/42?name=abc", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got.ID != 42 || got.Name != "abc" {
		t.Fatalf("bound request = %+v, want id=42 name=abc", got)
	}
	env := decodeBody[Response[bindRes]](t, rec)
	if env.Code != http.StatusOK || env.Data != (bindRes{Message: "ok", ID: 42}) {
		t.Fatalf("envelope = %+v", env)
	}
	if ct := rec.Header().Get(echo.HeaderContentType); !strings.HasPrefix(ct, echo.MIMEApplicationJSON) {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestPOSTBindsJSONBody(t *testing.T) {
	e := New()
	var got bindReq
	e.POST("/deals", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		got = r
		return &Response[bindRes]{Data: bindRes{Message: "created", ID: r.ID}}, nil
	})

	rec := serve(t, e, http.MethodPost, "/deals", `{"id":7,"name":"b"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got.ID != 7 || got.Name != "b" {
		t.Fatalf("bound request = %+v", got)
	}
	env := decodeBody[Response[bindRes]](t, rec)
	if env.Data != (bindRes{Message: "created", ID: 7}) {
		t.Fatalf("envelope = %+v", env)
	}
}

func TestPUTPATCHDELETE(t *testing.T) {
	e := New()
	handler := func(tag string) Handler[bindReq, bindRes] {
		return func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			return &Response[bindRes]{Data: bindRes{Message: tag}}, nil
		}
	}
	e.PUT("/v", handler("put"))
	e.PATCH("/v", handler("patch"))
	e.DELETE("/v", handler("delete"))

	for _, tc := range []struct {
		method string
		want   string
	}{
		{http.MethodPut, "put"},
		{http.MethodPatch, "patch"},
		{http.MethodDelete, "delete"},
	} {
		rec := serve(t, e, tc.method, "/v", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", tc.method, rec.Code)
		}
		if env := decodeBody[Response[bindRes]](t, rec); env.Data.Message != tc.want {
			t.Fatalf("%s envelope = %+v, want message=%q", tc.method, env, tc.want)
		}
	}
}

func TestBindErrorReturns400Envelope(t *testing.T) {
	e := New()
	e.POST("/deals", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		t.Fatal("handler must not be called when binding fails")
		return &Response[bindRes]{}, nil
	})

	rec := serve(t, e, http.MethodPost, "/deals", `{"id":"not-int"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[bindRes]](t, rec)
	if env.Code != http.StatusBadRequest || !strings.Contains(env.Msg, "参数错误") {
		t.Fatalf("envelope = %+v", env)
	}
}

func TestHandlerErrorPropagates(t *testing.T) {
	e := New()
	e.GET("/unauth", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return nil, echo.NewHTTPError(http.StatusUnauthorized, "no token")
	})
	e.GET("/biz", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return nil, ErrNotFound("订单不存在")
	})
	e.GET("/boom", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return nil, errors.New("boom: select * from secret_table")
	})

	rec := serve(t, e, http.MethodGet, "/unauth", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	if env := decodeBody[Response[bindRes]](t, rec); env.Code != 401 || env.Msg != "no token" {
		t.Fatalf("envelope = %+v", env)
	}

	rec = serve(t, e, http.MethodGet, "/biz", "")
	if env := decodeBody[Response[bindRes]](t, rec); env.Code != 404 || env.Msg != "订单不存在" {
		t.Fatalf("biz envelope = %+v", env)
	}

	// 未知错误对外只返回统一文案，内部细节不得泄露到响应体。
	rec = serve(t, e, http.MethodGet, "/boom", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[bindRes]](t, rec)
	if env.Code != 500 || env.Msg != internalErrorMsg {
		t.Fatalf("envelope = %+v", env)
	}
	if strings.Contains(rec.Body.String(), "secret_table") || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("internal error leaked: %s", rec.Body.String())
	}
}

// 验证框架不再遮蔽原生路由注册：健康检查等非泛型处理器可以直接注册。
func TestRawRouteRegistration(t *testing.T) {
	e := New()
	e.Raw(http.MethodGet, "/healthz", Health)
	// 泛型动词方法与原生方法可以共存。
	e.GET("/typed", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return OK(bindRes{Message: "typed"}), nil
	})

	rec := serve(t, e, http.MethodGet, "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d", rec.Code)
	}
	if env := decodeBody[Response[map[string]string]](t, rec); env.Data["status"] != "ok" {
		t.Fatalf("healthz envelope = %+v", env)
	}

	rec = serve(t, e, http.MethodGet, "/typed", "")
	if env := decodeBody[Response[bindRes]](t, rec); env.Data.Message != "typed" {
		t.Fatalf("typed envelope = %+v", env)
	}

	// 底层 echo 实例仍然可用。
	if e.Echo() == nil {
		t.Fatal("Echo() must expose the underlying instance")
	}
}

// 验证响应构造器与业务码。
func TestResponseConstructors(t *testing.T) {
	e := New()
	e.GET("/ok", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return OK(bindRes{Message: "ok"}), nil
	})
	e.GET("/created", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return Created(bindRes{Message: "created"}), nil
	})
	e.GET("/custom", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return WithCode(202, bindRes{Message: "accepted"}), nil
	})
	e.GET("/fail", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return Fail[bindRes](409, "状态冲突"), nil
	})

	for _, tc := range []struct {
		path string
		code int
		msg  string
	}{
		{"/ok", 200, ""},
		{"/created", 201, ""},
		{"/custom", 202, ""},
		{"/fail", 409, "状态冲突"},
	} {
		rec := serve(t, e, http.MethodGet, tc.path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s http status = %d, want 200", tc.path, rec.Code)
		}
		env := decodeBody[Response[bindRes]](t, rec)
		if env.Code != tc.code || env.Msg != tc.msg {
			t.Fatalf("%s envelope = %+v, want code=%d msg=%q", tc.path, env, tc.code, tc.msg)
		}
	}
}

func TestGROUPRegistersUnderPrefix(t *testing.T) {
	e := New()
	g := e.GROUP("/api/v1", func(g *BaseRouter) {
		if g == nil {
			t.Fatal("group must not be nil")
		}
		g.GET("/deals/:id", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			return &Response[bindRes]{Data: bindRes{Message: "group", ID: r.ID}}, nil
		})
	})
	if g == nil {
		t.Fatal("GROUP returned nil")
	}

	rec := serve(t, e, http.MethodGet, "/api/v1/deals/9", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if env := decodeBody[Response[bindRes]](t, rec); env.Data.ID != 9 || env.Data.Message != "group" {
		t.Fatalf("envelope = %+v", env)
	}

	rec = serve(t, e, http.MethodGet, "/deals/9", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("route outside prefix http status = %d, want 200", rec.Code)
	}
	if env := decodeBody[Response[any]](t, rec); env.Code != http.StatusNotFound {
		t.Fatalf("envelope = %+v, want code 404", env)
	}

	e.GROUP("/empty", nil)
}

func TestGROUPMiddlewareChain(t *testing.T) {
	e := New()
	var order []string
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(
			func(r *Context) error {
				order = append(order, "mw1")
				r.Context.Set("user", "u1")
				return nil
			},
			func(r *Context) error {
				order = append(order, "mw2")
				return nil
			},
		)
		g.GET("/me", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			order = append(order, "handler")
			user, _ := ctx.Context.Get("user").(string)
			return &Response[bindRes]{Data: bindRes{Message: user}}, nil
		})
	})

	rec := serve(t, e, http.MethodGet, "/api/me", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if want := []string{"mw1", "mw2", "handler"}; strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", order, want)
	}
	if env := decodeBody[Response[bindRes]](t, rec); env.Data.Message != "u1" {
		t.Fatalf("envelope = %+v, middleware context value not visible", env)
	}
}

func TestGROUPMiddlewareAbortsBeforeBind(t *testing.T) {
	e := New()
	called := false
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			return echo.NewHTTPError(http.StatusUnauthorized, "denied")
		})
		g.POST("/x", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			called = true
			return &Response[bindRes]{}, nil
		})
	})

	// 请求体本身不合法，如果先绑定会得到 400；中间件应优先中断。
	rec := serve(t, e, http.MethodPost, "/api/x", `{"id":"not-int"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	if called {
		t.Fatal("handler must not be called after middleware error")
	}
	if env := decodeBody[Response[any]](t, rec); env.Code != 401 || env.Msg != "denied" {
		t.Fatalf("envelope = %+v", env)
	}
}

func TestGROUPMiddlewareOnlyAffectsRoutesRegisteredAfter(t *testing.T) {
	e := New()
	var hits int
	handler := func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
	}
	e.GROUP("/api", func(g *BaseRouter) {
		g.GET("/before", handler)
		g.Middleware(func(r *Context) error {
			hits++
			return nil
		})
		g.GET("/after", handler)
	})

	serve(t, e, http.MethodGet, "/api/before", "")
	if hits != 0 {
		t.Fatalf("middleware hits after /before = %d, want 0", hits)
	}
	serve(t, e, http.MethodGet, "/api/after", "")
	if hits != 1 {
		t.Fatalf("middleware hits after /after = %d, want 1", hits)
	}
}
