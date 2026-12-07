package httpx

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/pdxrlj/gt_template/framework/logx"
)

// Context 是框架统一的请求上下文，嵌入 echo.Context 以保留全部原生能力。
type Context struct {
	echo.Context
}

// Response 是所有接口统一响应信封。业务状态码放在 Code，HTTP 状态恒为 200。
//
// 成功与失败共用同一组字段：Code 是业务码，Msg 是面向用户的提示，
// 框架不会把内部错误细节写进 Msg。
type Response[T any] struct {
	Code int    `json:"code"`
	Msg  string `json:"msg,omitempty"`
	Data T      `json:"data"`
}

// OK 构造成功响应。
func OK[T any](data T) *Response[T] {
	return &Response[T]{Code: http.StatusOK, Data: data}
}

// Created 构造业务码为 201 的响应。
func Created[T any](data T) *Response[T] {
	return &Response[T]{Code: http.StatusCreated, Data: data}
}

// WithCode 构造指定业务码的响应。
func WithCode[T any](code int, data T) *Response[T] {
	return &Response[T]{Code: code, Data: data}
}

// Fail 构造失败响应；业务失败也可以直接返回 *BizError，由框架统一转换。
func Fail[T any](code int, msg string) *Response[T] {
	return &Response[T]{Code: code, Msg: msg}
}

// RequestID 返回当前请求的 request_id。
func (c *Context) RequestID() string {
	if c == nil || c.Context == nil {
		return ""
	}
	id, _ := logx.Value(c.Request().Context(), logx.KeyRequestID).(string)
	return id
}

// ReqContext 返回携带 request_id/method/path 的请求上下文，供业务写日志或往下传。
func (c *Context) ReqContext() context.Context {
	if c == nil || c.Context == nil {
		return context.Background()
	}
	return c.Request().Context()
}

// Logger 返回预设 module 的日志入口，自动继承 request_id/method/path：
//
//	lg := ctx.Logger("hello")
//	lg.Event(logx.Event("hello.greeted"), "生成问候").Str("name", r.Name).Info()
func (c *Context) Logger(module string) *logx.Logger {
	return logx.For(c.ReqContext(), module)
}

// Log 是 Logger(module).Event(event, msg) 的简写。
func (c *Context) Log(module string, event logx.Event, msg string) *logx.Entry {
	return c.Logger(module).Event(event, msg)
}
