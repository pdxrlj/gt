package httpx

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/pdxrlj/gt/framework/logx"
	"github.com/pdxrlj/gt/framework/trace"
)

const logModule = "httpx"

// Base 是框架的路由容器。它不再嵌入 *echo.Echo，避免泛型动词方法遮蔽原生注册方法；
// 需要原生能力时通过 Echo() 显式获取。
type Base struct {
	echo             *echo.Echo
	middlewares      []Middleware
	routeMiddlewares map[*echo.Route][]string
	routeWriter      io.Writer
	routeTable       bool
	routeOnce        sync.Once
}

// BaseRouter 是带前缀的路由组。
type BaseRouter struct {
	base        *Base
	group       *echo.Group
	middlewares []Middleware
}

// Handler 是框架统一的业务处理函数签名：请求参数自动绑定与校验，响应统一封装。
type Handler[T any, R any] func(ctx *Context, request T) (*Response[R], error)

// Middleware 是框架唯一的中间件类型。返回 error 即中断请求；
// 需要 echo 原生中间件时使用 Base.Echo().Use(...) 或 BaseRouter.EchoGroup().Use(...)。
type Middleware func(ctx *Context) error

// New 创建路由容器。路由表中间件默认开启：首个请求到达时自动打印一次完整路由表，
// 需要关闭时传 WithoutRouteTable()。
func New(opts ...Option) *Base {
	e := echo.New()
	e.HTTPErrorHandler = handleError
	e.HideBanner = true
	e.HidePort = true
	e.Validator = NewValidator()
	e.Use(recoverMiddleware)

	b := &Base{
		echo:             e,
		routeMiddlewares: make(map[*echo.Route][]string),
		routeWriter:      defaultRouteWriter,
		routeTable:       true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	if b.routeTable {
		e.Use(b.routeTableMiddleware())
	}
	return b
}

// Echo 返回底层 echo 实例，用于注册原生中间件、静态资源等框架未封装的能力。
func (b *Base) Echo() *echo.Echo { return b.echo }

// ServeHTTP 让 Base 可以直接作为 http.Handler 使用。
func (b *Base) ServeHTTP(w http.ResponseWriter, r *http.Request) { b.echo.ServeHTTP(w, r) }

// Routes 返回已注册的全部路由。
func (b *Base) Routes() []*echo.Route { return b.echo.Routes() }

// SetRouteWriter 设置路由表输出位置，默认 os.Stdout。
func (b *Base) SetRouteWriter(w io.Writer) {
	if w != nil {
		b.routeWriter = w
	}
}

// Middleware 注册全局中间件，对 Base 上的路由及之后创建的组生效。
func (b *Base) Middleware(middlewares ...Middleware) {
	b.middlewares = append(b.middlewares, middlewares...)
}

// Raw 注册一个原生 echo 处理器，适用于健康检查、文件下载、SSE 等非泛型场景。
func (b *Base) Raw(method, path string, handler echo.HandlerFunc) *echo.Route {
	route := b.echo.Add(method, path, handler)
	route.Name = handlerName(handler)
	return route
}

func (b *Base) GET[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.GET(path, wrap(handler, m...)), handler, m)
}

func (b *Base) POST[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.POST(path, wrap(handler, m...)), handler, m)
}

func (b *Base) PUT[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.PUT(path, wrap(handler, m...)), handler, m)
}

func (b *Base) PATCH[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.PATCH(path, wrap(handler, m...)), handler, m)
}

func (b *Base) DELETE[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.DELETE(path, wrap(handler, m...)), handler, m)
}

func (b *Base) HEAD[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.HEAD(path, wrap(handler, m...)), handler, m)
}

func (b *Base) OPTIONS[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	return b.route(b.echo.OPTIONS(path, wrap(handler, m...)), handler, m)
}

func (b *Base) ANY[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) []*echo.Route {
	m := combineMiddlewares(b.middlewares, middlewares)
	routes := b.echo.Any(path, wrap(handler, m...))
	for _, route := range routes {
		b.route(route, handler, m)
	}
	return routes
}

// GROUP 创建路由组，register 内可继续 Middleware 或注册路由；组继承当前全局中间件。
func (b *Base) GROUP(pathPrefix string, register func(group *BaseRouter)) *BaseRouter {
	group := &BaseRouter{
		base:        b,
		group:       b.echo.Group(pathPrefix),
		middlewares: append([]Middleware(nil), b.middlewares...),
	}
	if register != nil {
		register(group)
	}
	return group
}

// GROUP 创建子路由组，继承父组的中间件。
func (g *BaseRouter) GROUP(pathPrefix string, register func(group *BaseRouter)) *BaseRouter {
	group := &BaseRouter{
		base:        g.base,
		group:       g.group.Group(pathPrefix),
		middlewares: append([]Middleware(nil), g.middlewares...),
	}
	if register != nil {
		register(group)
	}
	return group
}

// EchoGroup 返回底层 echo 路由组，用于注册组级原生中间件。
func (g *BaseRouter) EchoGroup() *echo.Group { return g.group }

// Middleware 注册组级中间件，只对之后注册的路由生效。
func (g *BaseRouter) Middleware(middlewares ...Middleware) {
	g.middlewares = append(g.middlewares, middlewares...)
}

// Raw 注册一个原生 echo 处理器，作用域为当前组。
func (g *BaseRouter) Raw(method, path string, handler echo.HandlerFunc) *echo.Route {
	route := g.group.Add(method, path, handler)
	route.Name = handlerName(handler)
	return route
}

func (g *BaseRouter) GET[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.GET(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) POST[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.POST(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) PUT[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.PUT(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) PATCH[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.PATCH(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) DELETE[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.DELETE(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) HEAD[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.HEAD(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) OPTIONS[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) *echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	return g.route(g.group.OPTIONS(path, wrap(handler, m...)), handler, m)
}

func (g *BaseRouter) ANY[T any, R any](path string, handler Handler[T, R], middlewares ...Middleware) []*echo.Route {
	m := combineMiddlewares(g.middlewares, middlewares)
	routes := g.group.Any(path, wrap(handler, m...))
	for _, route := range routes {
		g.route(route, handler, m)
	}
	return routes
}

// combineMiddlewares 合并全局/组级中间件与路由级中间件，复制底层数组避免相互覆盖。
func combineMiddlewares(base, extra []Middleware) []Middleware {
	middlewares := make([]Middleware, 0, len(base)+len(extra))
	middlewares = append(middlewares, base...)
	return append(middlewares, extra...)
}

// route 用业务处理函数名替换 echo 默认的包装函数名，并记录生效的中间件，便于打印路由表。
func (b *Base) route(route *echo.Route, handler any, middlewares []Middleware) *echo.Route {
	route.Name = handlerName(handler)
	b.recordMiddlewares(route, middlewares)
	return route
}

func (g *BaseRouter) route(route *echo.Route, handler any, middlewares []Middleware) *echo.Route {
	route.Name = handlerName(handler)
	g.base.recordMiddlewares(route, middlewares)
	return route
}

func (b *Base) recordMiddlewares(route *echo.Route, middlewares []Middleware) {
	if names := handlerNames(middlewares); len(names) > 0 {
		b.routeMiddlewares[route] = names
	}
}

// RouteMiddlewareNames 返回路由生效的框架中间件名，顺序即执行顺序。
func (b *Base) RouteMiddlewareNames(route *echo.Route) []string {
	return append([]string(nil), b.routeMiddlewares[route]...)
}

func handlerName(handler any) string {
	v := reflect.ValueOf(handler)
	if !v.IsValid() || v.Kind() != reflect.Func || v.IsNil() {
		return ""
	}
	fn := runtime.FuncForPC(v.Pointer())
	if fn == nil {
		return ""
	}
	return strings.TrimSuffix(fn.Name(), "-fm")
}

func handlerNames[T any](handlers []T) []string {
	names := make([]string, 0, len(handlers))
	for _, handler := range handlers {
		if name := handlerName(handler); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func wrap[T any, R any](handler Handler[T, R], middlewares ...Middleware) echo.HandlerFunc {
	return func(c echo.Context) (err error) {
		reqCtx, requestID := logx.EnsureRequestID(c.Request().Context())
		reqCtx = logx.With(reqCtx, logx.KeyMethod, c.Request().Method, logx.KeyPath, c.Path())
		reqCtx = trace.ExtractHTTP(reqCtx, c.Request().Header)

		start := time.Now()
		// bizCode 是响应信封里的业务码，httpStatus 是实际写出的 HTTP 状态码，两者不可混用。
		bizCode := http.StatusOK
		httpStatus := http.StatusOK
		var logErr error

		spanAttrs := []any{
			"http.request.method", c.Request().Method,
			"http.route", c.Path(),
			"url.path", c.Request().URL.Path,
			"request.id", requestID,
			"client.address", c.RealIP(),
		}
		if ua := c.Request().UserAgent(); ua != "" {
			spanAttrs = append(spanAttrs, "user_agent.original", ua)
		}
		if trace.Enabled() && trace.RecordRequestEnabled() {
			if rawQuery := c.Request().URL.RawQuery; rawQuery != "" {
				spanAttrs = append(spanAttrs, "url.query", trace.SanitizeQuery(rawQuery))
			}
			if params := pathParams(c); len(params) > 0 {
				spanAttrs = append(spanAttrs, "request.path_params", trace.SanitizeJSON(params))
			}
		}
		reqCtx, rootSpan := trace.Start(reqCtx, c.Request().Method+" "+c.Path(),
			trace.WithKind(trace.KindServer), trace.WithAttrs(spanAttrs...))
		if trace.Enabled() {
			reqCtx = logx.With(reqCtx,
				logx.KeyTraceID, trace.TraceID(reqCtx),
				logx.KeySpanID, trace.SpanID(reqCtx))
			trace.InjectHTTP(reqCtx, c.Response().Header())
		}
		c.SetRequest(c.Request().WithContext(reqCtx))

		// request_id 已由 EnsureRequestID 写入 ctx，这里不再重复输出。
		logx.At(reqCtx, logModule, logx.EventRequestStart, "收到请求").
			Str(logx.KeyRoute, c.Path()).Debug()

		defer func() {
			level := slog.LevelInfo
			if bizCode >= http.StatusInternalServerError || httpStatus >= http.StatusInternalServerError {
				level = slog.LevelError
			} else if bizCode >= http.StatusBadRequest || httpStatus >= http.StatusBadRequest {
				level = slog.LevelWarn
			}
			logx.At(reqCtx, logModule, logx.EventRequestDone, "请求完成").
				Err(logErr).Str(logx.KeyRoute, c.Path()).
				Int(logx.KeyCode, bizCode).Int(logx.KeyHTTPStatus, httpStatus).
				Int64(logx.KeyCostMS, time.Since(start).Milliseconds()).Log(level)

			rootSpan.SetAttrs("app.biz_code", bizCode, "http.response.status_code", httpStatus)
			if logErr != nil {
				rootSpan.RecordError(logErr)
			}
			if bizCode >= http.StatusInternalServerError || httpStatus >= http.StatusInternalServerError {
				msg := ""
				if logErr != nil {
					msg = logErr.Error()
				}
				rootSpan.SetStatus(trace.StatusError, msg)
			}
			rootSpan.End()
		}()
		// panic 时先记录到根 Span 再继续向上抛出，由 recoverMiddleware 统一转成 500。
		defer func() {
			if r := recover(); r != nil {
				panicErr := fmt.Errorf("panic: %v", r)
				bizCode = http.StatusInternalServerError
				logErr = panicErr
				rootSpan.MarkError(panicErr)
				panic(r)
			}
		}()

		ctx := &Context{Context: c}
		for _, middleware := range middlewares {
			if middleware == nil {
				continue
			}
			mwName := shortHandlerName(middleware)
			if mwName == "" {
				mwName = "middleware"
			} else {
				mwName = "middleware " + mwName
			}
			mwCtx, mwSpan := trace.Start(reqCtx, mwName, trace.WithKind(trace.KindInternal))
			c.SetRequest(c.Request().WithContext(mwCtx))
			err := middleware(ctx)
			c.SetRequest(c.Request().WithContext(reqCtx))
			if err != nil {
				bizCode = errorCode(err)
				logErr = err
				mwSpan.RecordError(err)
				if bizCode >= http.StatusInternalServerError {
					mwSpan.SetStatus(trace.StatusError, err.Error())
				}
				mwSpan.End()
				logx.At(reqCtx, logModule, logx.EventRequestAbort, "中间件中断请求").Err(err).Warn()
				return err
			}
			mwSpan.End()
			// 中间件自行写出响应后，不再继续执行后续链路。
			if c.Response().Committed {
				httpStatus = c.Response().Status
				bizCode = httpStatus
				return nil
			}
		}

		if handler == nil {
			bizCode = http.StatusInternalServerError
			logErr = errors.New("handler is nil")
			logx.At(reqCtx, logModule, logx.EventHandlerError, "处理器为空").Err(logErr).Error()
			return NewError(bizCode, "handler is nil")
		}

		handlerSpanName := shortHandlerName(handler)
		if handlerSpanName == "" {
			handlerSpanName = "handler"
		}
		handlerCtx, handlerSpan := trace.Start(reqCtx, handlerSpanName, trace.WithKind(trace.KindInternal))
		defer handlerSpan.End()
		c.SetRequest(c.Request().WithContext(handlerCtx))

		var request T
		bindTarget := any(&request)
		// T 为指针类型时先分配实例，否则 echo 绑定 query/path 参数会被静默跳过。
		if reflect.TypeFor[T]().Kind() == reflect.Ptr {
			rv := reflect.ValueOf(&request).Elem()
			if rv.IsNil() {
				rv.Set(reflect.New(rv.Type().Elem()))
			}
			bindTarget = request
		}
		if err := c.Bind(bindTarget); err != nil {
			bizCode = http.StatusBadRequest
			logErr = err
			handlerSpan.RecordError(err)
			logx.At(reqCtx, logModule, logx.EventBindFailed, "请求参数绑定失败").Err(err).Warn()
			return c.JSON(http.StatusOK, Fail[any](bizCode, "参数错误: "+err.Error()))
		}
		if trace.Enabled() && trace.RecordRequestEnabled() {
			rootSpan.SetAttr("request.params", trace.SanitizeJSON(request))
		}

		if err := ctx.Validate(request); err != nil {
			bizCode = http.StatusBadRequest
			logErr = err
			handlerSpan.RecordError(err)
			logx.At(reqCtx, logModule, logx.EventValidateFailed, "请求参数校验失败").Err(err).Warn()
			return c.JSON(http.StatusOK, Fail[any](bizCode, err.Error()))
		}

		resp, err := handler(ctx, request)
		if err != nil {
			bizCode = errorCode(err)
			logErr = err
			handlerSpan.RecordError(err)
			if bizCode >= http.StatusInternalServerError {
				handlerSpan.SetStatus(trace.StatusError, err.Error())
			}
			// 业务错误属于可预期的客户端失败，记 warn；未知错误才记 error。
			entry := logx.At(reqCtx, logModule, logx.EventHandlerError, "处理器返回错误").Err(err)
			if isBizError(err) && bizCode < http.StatusInternalServerError {
				entry.Warn()
			} else {
				entry.Error()
			}
			return err
		}
		if resp == nil {
			bizCode = http.StatusInternalServerError
			logErr = errors.New("handler response is nil")
			handlerSpan.MarkError(logErr)
			logx.At(reqCtx, logModule, logx.EventHandlerError, "处理器返回空响应").Err(logErr).Error()
			return NewError(bizCode, internalErrorMsg)
		}
		if resp.Code == 0 {
			resp.Code = http.StatusOK
		}
		bizCode = resp.Code
		// 统一使用 HTTP 200 承载业务状态码，业务结果见 Response.Code。
		if c.Request().Method == http.MethodHead {
			return c.NoContent(http.StatusOK)
		}
		return c.JSON(http.StatusOK, resp)
	}
}

// shortHandlerName 返回去掉包路径后的函数名，用于 Span 名称。
func shortHandlerName(handler any) string {
	name := handlerName(handler)
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return name
}

// pathParams 把路径参数收集为 map，供链路追踪记录。
func pathParams(c echo.Context) map[string]string {
	names := c.ParamNames()
	values := c.ParamValues()
	if len(names) == 0 {
		return nil
	}
	params := make(map[string]string, len(names))
	for i, name := range names {
		if i < len(values) {
			params[name] = values[i]
		}
	}
	return params
}

func recoverMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) (err error) {
		defer func() {
			if r := recover(); r != nil {
				if r == http.ErrAbortHandler {
					panic(r)
				}
				wrapped := fmt.Errorf("panic: %v", r)
				logx.At(c.Request().Context(), logModule, logx.EventPanic, "处理请求时发生 panic").
					Err(wrapped).Str(logx.KeyMethod, c.Request().Method).Str(logx.KeyPath, c.Path()).Error()
				// 对外只返回统一文案，panic 细节仅保留在日志里。
				err = Wrap(wrapped, http.StatusInternalServerError, internalErrorMsg)
			}
		}()
		return next(c)
	}
}

func handleError(err error, c echo.Context) {
	if c.Response().Committed {
		return
	}
	code, msg := errorEnvelope(err)
	resp := Response[any]{Code: code, Msg: msg}
	// 统一使用 HTTP 200 承载业务状态码，业务结果见 Response.Code。
	if c.Request().Method == http.MethodHead {
		_ = c.NoContent(http.StatusOK)
		return
	}
	_ = c.JSON(http.StatusOK, resp)
}
