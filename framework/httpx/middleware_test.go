package httpx

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// 验证：组内 5 个动词方法注册的路由都会执行自定义中间件。
func TestMiddlewareAppliesToAllTypedVerbs(t *testing.T) {
	e := New()
	var hits int
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			hits++
			return nil
		})
		h := func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
		}
		g.GET("/v", h)
		g.POST("/v", h)
		g.PUT("/v", h)
		g.PATCH("/v", h)
		g.DELETE("/v", h)
	})

	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		hits = 0
		rec := serve(t, e, method, "/api/v", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", method, rec.Code)
		}
		if hits != 1 {
			t.Fatalf("%s middleware hits = %d, want 1", method, hits)
		}
	}
}

// 验证：多次调用 Middleware 会按注册顺序累积。
func TestMiddlewareAccumulatesInOrder(t *testing.T) {
	e := New()
	var order []string
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			order = append(order, "a")
			return nil
		})
		g.Middleware(func(r *Context) error {
			order = append(order, "b")
			return nil
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			order = append(order, "handler")
			return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
		})
	})

	serve(t, e, http.MethodGet, "/api/v", "")

	if got := strings.Join(order, ","); got != "a,b,handler" {
		t.Fatalf("order = %s", got)
	}
}

// 验证：echo 全局中间件先于框架中间件执行。
func TestEchoGlobalMiddlewareRunsBeforeCustomMiddleware(t *testing.T) {
	e := New()
	var order []string
	e.Echo().Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			order = append(order, "echo")
			return next(c)
		}
	})
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			order = append(order, "custom")
			return nil
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			order = append(order, "handler")
			return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
		})
	})

	serve(t, e, http.MethodGet, "/api/v", "")

	if got := strings.Join(order, ","); got != "echo,custom,handler" {
		t.Fatalf("order = %s", got)
	}
}

// 验证：组级 echo 中间件先于框架中间件执行。
func TestEchoGroupUseRunsBeforeCustomMiddleware(t *testing.T) {
	e := New()
	var order []string
	e.GROUP("/api", func(g *BaseRouter) {
		g.EchoGroup().Use(func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c echo.Context) error {
				order = append(order, "echo-group")
				return next(c)
			}
		})
		g.Middleware(func(r *Context) error {
			order = append(order, "custom")
			return nil
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			order = append(order, "handler")
			return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
		})
	})

	serve(t, e, http.MethodGet, "/api/v", "")

	if got := strings.Join(order, ","); got != "echo-group,custom,handler" {
		t.Fatalf("order = %s", got)
	}
}

// 验证：中间件返回未知错误时走统一信封，且不泄露内部细节。
func TestMiddlewarePlainErrorUsesUnifiedEnvelope(t *testing.T) {
	e := New()
	called := false
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			return errors.New("mw failed: token=secret")
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			called = true
			return &Response[bindRes]{}, nil
		})
	})

	rec := serve(t, e, http.MethodGet, "/api/v", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	if called {
		t.Fatal("handler must not run after middleware error")
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != 500 || env.Msg != internalErrorMsg {
		t.Fatalf("envelope = %+v", env)
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("middleware error leaked: %s", rec.Body.String())
	}
}

// 验证：中间件返回 BizError 时按业务码与提示输出。
func TestMiddlewareBizErrorUsesBusinessCode(t *testing.T) {
	e := New()
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			return ErrUnauthorized("请先登录")
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			return &Response[bindRes]{}, nil
		})
	})

	rec := serve(t, e, http.MethodGet, "/api/v", "")
	env := decodeBody[Response[any]](t, rec)
	if env.Code != 401 || env.Msg != "请先登录" {
		t.Fatalf("envelope = %+v", env)
	}
}

// 验证：中间件自行写响应后返回 nil 会短路，handler 不再执行、正文不重复。
func TestMiddlewareWriteThenNilAborts(t *testing.T) {
	e := New()
	called := false
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			return r.Context.JSON(http.StatusUnauthorized, map[string]string{"error": "denied"})
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			called = true
			return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
		})
	})

	rec := serve(t, e, http.MethodGet, "/api/v", "")

	if called {
		t.Fatal("handler must not run after middleware wrote the response")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if rec.Body.String() != "{\"error\":\"denied\"}\n" {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

// 验证：子组继承父组自定义中间件，且顺序为父 → 子 → handler。
func TestNestedGroupInheritsMiddleware(t *testing.T) {
	e := New()
	var order []string
	e.GROUP("/api", func(parent *BaseRouter) {
		parent.Middleware(func(r *Context) error {
			order = append(order, "parent")
			return nil
		})
		parent.GROUP("/v2", func(child *BaseRouter) {
			child.Middleware(func(r *Context) error {
				order = append(order, "child")
				return nil
			})
			child.GET("/x", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
				order = append(order, "handler")
				return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
			})
		})
	})

	rec := serve(t, e, http.MethodGet, "/api/v2/x", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := strings.Join(order, ","); got != "parent,child,handler" {
		t.Fatalf("order = %s", got)
	}
}

// 验证：Base 全局自定义中间件对 Base 路由和继承它的组都生效。
func TestBaseGlobalMiddlewareAppliesToGroups(t *testing.T) {
	e := New()
	var order []string
	e.Middleware(func(r *Context) error {
		order = append(order, "base")
		return nil
	})
	handler := func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		order = append(order, "handler")
		return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
	}
	e.GET("/base", handler)
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			order = append(order, "group")
			return nil
		})
		g.GET("/x", handler)
	})

	serve(t, e, http.MethodGet, "/base", "")
	if got := strings.Join(order, ","); got != "base,handler" {
		t.Fatalf("base order = %s", got)
	}

	order = nil
	serve(t, e, http.MethodGet, "/api/x", "")
	if got := strings.Join(order, ","); got != "base,group,handler" {
		t.Fatalf("group order = %s", got)
	}
}

// 验证：中间件 panic 由默认恢复中间件兜底，返回统一 500 信封。
func TestPanicInMiddlewareRecoveredByDefault(t *testing.T) {
	e := New()
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			panic("mw panic")
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			return &Response[bindRes]{}, nil
		})
	})

	rec := serve(t, e, http.MethodGet, "/api/v", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != 500 || env.Msg != internalErrorMsg {
		t.Fatalf("envelope = %+v", env)
	}
	if strings.Contains(rec.Body.String(), "panic") {
		t.Fatalf("panic detail leaked: %s", rec.Body.String())
	}
}

// 验证：组中间件不会影响 Base 上注册的顶层路由。
func TestGroupMiddlewareNotAppliedToBaseRoutes(t *testing.T) {
	e := New()
	var hits int
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			hits++
			return nil
		})
	})
	e.GET("/base", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return &Response[bindRes]{Data: bindRes{Message: "base"}}, nil
	})

	serve(t, e, http.MethodGet, "/base", "")

	if hits != 0 {
		t.Fatalf("组中间件命中 = %d, want 0", hits)
	}
}

// 验证：中间件与 handler 拿到的是同一个 *Request 实例。
func TestMiddlewareAndHandlerShareSameRequest(t *testing.T) {
	e := New()
	var mwReq, handlerReq *Context
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(func(r *Context) error {
			mwReq = r
			return nil
		})
		g.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			handlerReq = ctx
			return &Response[bindRes]{}, nil
		})
	})

	serve(t, e, http.MethodGet, "/api/v", "")

	if mwReq == nil || mwReq != handlerReq {
		t.Fatalf("middleware request=%p handler request=%p", mwReq, handlerReq)
	}
}

// 验证：handler 通过 Response.Code 表达的业务状态码会被保留。
func TestSuccessPathRespectsBusinessCode(t *testing.T) {
	e := New()
	e.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return &Response[bindRes]{
			Code: http.StatusBadRequest,
			Msg:  "业务失败",
			Data: bindRes{Message: "data"},
		}, nil
	})

	rec := serve(t, e, http.MethodGet, "/v", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[bindRes]](t, rec)
	if env.Code != 400 || env.Msg != "业务失败" || env.Data.Message != "data" {
		t.Fatalf("envelope = %+v", env)
	}
}

// 验证：HEAD / OPTIONS / ANY 均可用。
func TestHEADOPTIONSANDANY(t *testing.T) {
	e := New()
	var headHit, optionsHit, anyHit bool
	handler := func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		return &Response[bindRes]{Data: bindRes{Message: "ok"}}, nil
	}
	e.HEAD("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		headHit = true
		return handler(ctx, r)
	})
	e.OPTIONS("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		optionsHit = true
		return handler(ctx, r)
	})
	e.ANY("/any", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		anyHit = true
		return handler(ctx, r)
	})

	rec := serve(t, e, http.MethodHead, "/v", "")
	if rec.Code != http.StatusOK || !headHit {
		t.Fatalf("HEAD: status=%d hit=%v", rec.Code, headHit)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD body = %q, want empty", rec.Body.String())
	}

	rec = serve(t, e, http.MethodOptions, "/v", "")
	if rec.Code != http.StatusOK || !optionsHit {
		t.Fatalf("OPTIONS: status=%d hit=%v", rec.Code, optionsHit)
	}

	rec = serve(t, e, http.MethodTrace, "/any", "")
	if rec.Code != http.StatusOK || !anyHit {
		t.Fatalf("ANY(TRACE): status=%d hit=%v", rec.Code, anyHit)
	}
}

// 验证：nil handler 在请求时返回统一 500，而不是 panic。
func TestNilHandlerReturns500Envelope(t *testing.T) {
	e := New()
	e.GET[bindReq, bindRes]("/v", nil)

	rec := serve(t, e, http.MethodGet, "/v", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != 500 || env.Msg != "handler is nil" {
		t.Fatalf("envelope = %+v", env)
	}
}

// 验证：路由级中间件只作用于该路由，执行顺序为全局 → 组 → 路由级。
func TestRouteLevelMiddleware(t *testing.T) {
	e := New()
	var order []string
	mark := func(name string) Middleware {
		return func(r *Context) error {
			order = append(order, name)
			return nil
		}
	}
	handler := func(name string) Handler[bindReq, bindRes] {
		return func(ctx *Context, r bindReq) (*Response[bindRes], error) {
			order = append(order, name)
			return &Response[bindRes]{Data: bindRes{Message: name}}, nil
		}
	}

	e.Middleware(mark("global"))
	e.GET("/base", handler("handler-base"), mark("route-base"))
	e.GROUP("/api", func(g *BaseRouter) {
		g.Middleware(mark("group"))
		g.GET("/a", handler("handler-a"), mark("route-a"))
		g.GET("/b", handler("handler-b"))
	})

	cases := []struct {
		path string
		want string
	}{
		{"/base", "global,route-base,handler-base"},
		{"/api/a", "global,group,route-a,handler-a"},
		{"/api/b", "global,group,handler-b"},
	}
	for _, tc := range cases {
		order = nil
		rec := serve(t, e, http.MethodGet, tc.path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", tc.path, rec.Code)
		}
		if got := strings.Join(order, ","); got != tc.want {
			t.Fatalf("%s order = %s, want %s", tc.path, got, tc.want)
		}
	}
}

// 验证：路由注册后再追加全局中间件，不会覆盖已注册路由的路由级中间件。
func TestRouteMiddlewareNotOverwrittenByLaterGlobal(t *testing.T) {
	e := New()
	var order []string
	mark := func(name string) Middleware {
		return func(r *Context) error {
			order = append(order, name)
			return nil
		}
	}
	// 三个全局中间件让底层数组出现空闲容量，暴露 append 复用底层数组的问题。
	e.Middleware(mark("g1"))
	e.Middleware(mark("g2"))
	e.Middleware(mark("g3"))
	e.GET("/v", func(ctx *Context, r bindReq) (*Response[bindRes], error) {
		order = append(order, "handler")
		return &Response[bindRes]{}, nil
	}, mark("route"))
	e.Middleware(mark("g4"))

	serve(t, e, http.MethodGet, "/v", "")

	if got := strings.Join(order, ","); got != "g1,g2,g3,route,handler" {
		t.Fatalf("order = %s", got)
	}
}
