package httpx

import (
	"net/http"
	"strings"
	"testing"
)

type validateReq struct {
	Page     int `query:"page" json:"page" validate:"required|参数不能为空,min=1|最小值为1,max=100|最大值为100"`
	PageSize int `query:"page_size" json:"page_size" validate:"required|参数不能为空,min=1|最小值为1,max=100|最大值为100"`
}

// 验证：合法参数通过校验。
func TestValidateSuccess(t *testing.T) {
	e := New()
	e.GET("/v", func(ctx *Context, r validateReq) (*Response[any], error) {
		return &Response[any]{Data: r}, nil
	})

	rec := serve(t, e, http.MethodGet, "/v?page=1&page_size=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// 验证：required 失败时返回自定义错误信息，多个字段一起返回。
func TestValidateRequiredCustomMessage(t *testing.T) {
	e := New()
	e.GET("/v", func(ctx *Context, r validateReq) (*Response[any], error) {
		return &Response[any]{Data: r}, nil
	})

	rec := serve(t, e, http.MethodGet, "/v", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != http.StatusBadRequest {
		t.Fatalf("envelope = %+v", env)
	}
	if !strings.Contains(env.Msg, "page: 参数不能为空") || !strings.Contains(env.Msg, "page_size: 参数不能为空") {
		t.Fatalf("msg = %q", env.Msg)
	}
}

// 验证：min/max 失败时返回对应的自定义错误信息。
func TestValidateMinMaxCustomMessage(t *testing.T) {
	e := New()
	e.GET("/v", func(ctx *Context, r validateReq) (*Response[any], error) {
		return &Response[any]{Data: r}, nil
	})

	rec := serve(t, e, http.MethodGet, "/v?page=101&page_size=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != http.StatusBadRequest || !strings.Contains(env.Msg, "page: 最大值为100") {
		t.Fatalf("envelope = %+v", env)
	}
}

// 验证：T 为指针类型时参数仍能正常绑定并校验。
func TestValidatePointerRequest(t *testing.T) {
	e := New()
	var got *validateReq
	e.GET("/v", func(ctx *Context, r *validateReq) (*Response[any], error) {
		got = r
		return &Response[any]{Data: r}, nil
	})

	rec := serve(t, e, http.MethodGet, "/v?page=2&page_size=20", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got == nil || got.Page != 2 || got.PageSize != 20 {
		t.Fatalf("request = %+v", got)
	}

	rec = serve(t, e, http.MethodGet, "/v?page=0&page_size=20", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != http.StatusBadRequest || !strings.Contains(env.Msg, "page: 参数不能为空") {
		t.Fatalf("envelope = %+v", env)
	}
}

// 验证：没有配置 message 时回退为规则名提示。
func TestValidateWithoutCustomMessage(t *testing.T) {
	type req struct {
		Name string `json:"name" validate:"required"`
	}
	e := New()
	e.GET("/v", func(ctx *Context, r req) (*Response[any], error) {
		return &Response[any]{Data: r}, nil
	})

	rec := serve(t, e, http.MethodGet, "/v", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("http status = %d, want 200", rec.Code)
	}
	env := decodeBody[Response[any]](t, rec)
	if env.Code != http.StatusBadRequest || !strings.Contains(env.Msg, "name: 校验失败(required)") {
		t.Fatalf("envelope = %+v", env)
	}
}
