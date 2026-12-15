---
title: HTTP 框架
weight: 50
---

# HTTP 框架
`internal/framework/httpx` 是对 [echo](https://echo.labstack.com/) 的泛型封装：路由注册、参数绑定、校验、统一响应、错误处理、请求日志与链路追踪都在 `wrap` 中一次完成，业务 Handler 只关心入参与返回值。

## 最小示例

```go
package main

import (
    "context"
    "net/http"

    "demo/internal/framework/httpx"
)

type HelloRequest struct {
    Name string `query:"name" json:"name" validate:"required|姓名不能为空,max=20|姓名最多20个字符"`
}

type HelloResponse struct {
    Message string `json:"message"`
}

func Hello(ctx *httpx.Context, r HelloRequest) (*httpx.Response[HelloResponse], error) {
    return httpx.OK(HelloResponse{Message: "hello, " + r.Name}), nil
}

func main() {
    router := httpx.New()
    router.GET("/hello", Hello)
    router.Raw(http.MethodGet, "/healthz", httpx.Health)

    srv := httpx.NewServer(router, httpx.ServerOptions{Addr: ":8080"})
    _ = srv.Start(context.Background())
}
```

`Handler` 的签名是统一的泛型函数：

```go
type Handler[T any, R any] func(ctx *Context, request T) (*Response[R], error)
```

- `T` 为请求参数结构体（指针或值均可），框架自动绑定并校验；
- `R` 为业务数据类型，框架包装成统一响应信封；
- 返回 `error` 时由框架统一映射为错误响应并记录日志。

## 路由注册

`Base` 提供全部常用 HTTP 动词与 `ANY`、`GROUP`：

```go
router := httpx.New()
router.Middleware(AuthMiddleware)          // 全局中间件，对之后注册的路由与分组生效

router.GET("/hello", Hello)                // 也可追加路由级中间件：router.GET("/hello", Hello, Audit)
router.POST("/hello", CreateHello)
router.PUT("/hello/:id", UpdateHello)
router.PATCH("/hello/:id", PatchHello)
router.DELETE("/hello/:id", DeleteHello)
router.HEAD("/hello", HeadHello)
router.OPTIONS("/hello", OptionsHello)

router.GROUP("/api/v1", func(g *httpx.BaseRouter) {
    g.Middleware(AuthMiddleware)           // 组级中间件，只对之后注册的路由生效
    g.GET("/hello", Hello)
    g.GROUP("/admin", func(admin *httpx.BaseRouter) {
        admin.GET("/stats", Stats)         // 嵌套分组继承父组中间件
    })
})
```

| 方法 | 说明 |
| --- | --- |
| `httpx.New(opts...)` | 创建路由容器，默认开启路由表（`WithoutRouteTable()` 关闭，`WithRouteWriter(w)` 修改输出位置） |
| `Middleware(...)` | 注册全局中间件（`Base` 与 `BaseRouter` 均有） |
| `GET/POST/PUT/PATCH/DELETE/HEAD/OPTIONS/ANY` | 注册泛型业务路由，最后一个参数起可传路由级中间件 |
| `Raw(method, path, echo.HandlerFunc)` | 注册原生 echo 处理器，适合健康检查、文件下载、SSE 等非泛型场景 |
| `Echo()` / `EchoGroup()` | 获取底层 `*echo.Echo` / `*echo.Group`，注册原生中间件、静态资源等 |
| `Routes()` | 返回全部已注册路由 |
| `ServeHTTP(w, r)` | `Base` 可直接作为 `http.Handler` 使用（单元测试很方便） |
| `PrintRoutes(addr)` / `PrintRoutesOnce(addr)` | 打印路由表（表格形式，含 METHOD / ROUTE / HANDLER / MIDDLEWARE） |

> [!TIP]
> 测试中可用 `httpx.New(httpx.WithRouteWriter(io.Discard))` 静音路由表输出；模板自带的 `handler_test.go` 就是这么做的。

## 参数绑定

框架调用 echo 的默认绑定器，按请求类型自动选择来源：

| 来源 | 说明 | 标签 |
| --- | --- | --- |
| 路径参数 | `/hello/:id` 中的 `:id` | `param:"id"` |
| 查询参数 | `?name=gt&limit=10` | `query:"name"` |
| 请求体 | JSON / XML / Form 按 `Content-Type` 解析 | `json:"name"` / `form:"name"` |

```go
type HistoryRequest struct {
    Limit int `query:"limit" json:"limit" validate:"omitempty,min=1|limit最小为1,max=100|limit最多为100"`
}

type CreateRequest struct {
    Name string `json:"name" param:"-" validate:"required|名称不能为空"`
}
```

绑定失败时框架返回 `code=400`、`msg="参数错误: ..."`，并记录 `request.bind_failed` 日志与追踪事件。

## 参数校验

`validate` 标签基于 [go-playground/validator](https://github.com/go-playground/validator)，并支持用 `|` 为每条规则自定义错误信息，多字段、多规则错误用 `; ` 连接：

```text
validate:"required|姓名不能为空,max=20|姓名最多20个字符"
validate:"omitempty,min=1|limit最小为1,max=100|limit最多为100"
```

- 规则部分与 validator 语法一致：`required`、`max`、`min`、`email`、`oneof` 等；
- `规则|提示语` 用逗号分隔，未写提示语时回退为 `校验失败(规则名)`；
- 错误中的字段名优先取 `json` 标签，其次取结构体字段名；
- 校验失败返回 `code=400`，`msg` 为全部错误信息的拼接。

> [!NOTE]
> 校验由框架在绑定完成后自动执行，Handler 不需要手动调用 `ctx.Validate`。如果业务上需要在 Handler 内再次校验，可以直接调用 `ctx.Validate(obj)`。

## 统一响应

所有业务接口使用同一个信封结构：

```go
type Response[T any] struct {
    Code int    `json:"code"`
    Msg  string `json:"msg,omitempty"`
    Data T      `json:"data"`
}
```

**HTTP 状态码恒为 200**，业务结果看响应体中的 `code`：

```json
{"code":200,"data":{"message":"hello, gt"}}
{"code":400,"msg":"name: 姓名不能为空","data":null}
```

构造器：

| 函数 | 说明 |
| --- | --- |
| `httpx.OK(data)` | 业务码 200 |
| `httpx.Created(data)` | 业务码 201 |
| `httpx.WithCode(code, data)` | 指定业务码 |
| `httpx.Fail[T](code, msg)` | 失败响应（也可直接返回 `*BizError`） |

`Handler` 返回 `nil, nil`（空响应）会被视为内部错误，返回 `code=500`。

## 错误处理

框架区分两类错误：

**业务错误 `*BizError`**：对外只暴露 `Code` 与 `Msg`，原始错误通过 `Unwrap` 保留给日志与 `errors.Is/As`：

```go
// 直接构造
return nil, httpx.NewError(40001, "库存不足")

// 携带原始错误：对外仍是 Code/Msg，内部错误只进日志
return nil, httpx.Wrap(err, 500, "创建订单失败")

// 常用快捷构造器
httpx.ErrBadRequest("参数错误")
httpx.ErrUnauthorized("未登录")
httpx.ErrForbidden("无权访问")
httpx.ErrNotFound("资源不存在")
httpx.ErrConflict("状态冲突")
httpx.ErrInternal("服务繁忙")
```

**未知错误**：统一返回 `code=500`、`msg="internal error"`，原始错误细节只写入日志的 `err` 字段，不会泄露给客户端。

错误映射优先级：`*BizError` > `echo.HTTPError`（如 404） > 未知错误（500）。框架注册的 recover 中间件会捕获 panic，记录 `request.panic` 日志并返回 500 统一文案。

## 中间件

框架中间件类型只有一种：

```go
type Middleware func(ctx *Context) error
```

- 返回 `error` 会中断请求：框架记录 `request.abort` 日志、在追踪 Span 上标记错误，并把错误映射为响应；
- 中间件内部直接写出响应（例如鉴权失败自行 `ctx.JSON`）后，框架检测到响应已提交会停止后续执行；
- 执行顺序：全局中间件 → 组中间件 → 路由级中间件，每个中间件都会生成独立的追踪子 Span；
- 需要 echo 原生中间件时，用 `router.Echo().Use(...)` 或 `group.EchoGroup().Use(...)`。

```go
func RequireToken(ctx *httpx.Context) error {
    if ctx.Request().Header.Get("X-Token") == "" {
        return httpx.ErrUnauthorized("缺少令牌")
    }
    return nil
}
```

## 路由表

路由表默认开启：服务启动时（或首个请求到达时）打印一次全部路由，包含 METHOD、ROUTE、HANDLER 与生效的中间件列表，同时记录一条 `route.table` 日志事件。

```text
ADDRESS :8080
┌────────┬──────────────────────┬──────────────────────────────┬────────────┐
│ METHOD │ ROUTE                │ HANDLER                      │ MIDDLEWARE │
├────────┼──────────────────────┼──────────────────────────────┼────────────┤
│ GET    │ /api/v1/hello        │ .../hello.(*Handler).Hello   │            │
│ GET    │ /api/v1/hello/history│ .../hello.(*Handler).History │            │
│ GET    │ /healthz             │ .../httpx.Health             │            │
└────────┴──────────────────────┴──────────────────────────────┴────────────┘
```

- 关闭：`httpx.New(httpx.WithoutRouteTable())`；
- 改输出位置：`httpx.New(httpx.WithRouteWriter(w))` 或 `router.SetRouteWriter(w)`；
- 终端着色可用环境变量 `GT_COLOR=always|never` 强制开关，重定向到文件时默认不输出颜色。

## 服务启动与优雅关闭

```go
srv := httpx.NewServer(router, httpx.ServerOptions{
    Addr:              ":8080",
    ReadHeaderTimeout: 10 * time.Second,
    ReadTimeout:       0,               // 默认不限制
    WriteTimeout:      0,
    IdleTimeout:       0,
    ShutdownTimeout:   5 * time.Second, // 收到取消信号后等待在途请求完成
})
err := srv.Start(ctx)
```

`Start` 阻塞直到 `ctx` 被取消或监听失败：启动时记录 `server.start` 日志并打印路由表；退出时执行 `http.Server.Shutdown` 并记录 `server.stop` 日志。模板入口 `cmd/app/main.go` 已用 `signal.NotifyContext` 监听 `SIGINT` / `SIGTERM` 并传入 `ctx`。

## 请求上下文与日志

`*httpx.Context` 嵌入了 `echo.Context`，同时提供：

| 方法 | 说明 |
| --- | --- |
| `ctx.ReqContext()` | 返回携带 `request_id`、`method`、`path`、`trace_id` 等字段的 `context.Context`，传给用例与数据库层 |
| `ctx.RequestID()` | 当前请求的 `request_id` |
| `ctx.Logger(module)` | 返回预设 module 的日志入口，自动继承请求上下文 |
| `ctx.Log(module, event, msg)` | `Logger(module).Event(event, msg)` 的简写 |

每个请求自动生成 `request_id`（`logx.EnsureRequestID`，写入上下文与追踪 Span 的 `request.id` 属性），可通过 `ctx.RequestID()` 获取；启用链路追踪后响应头会返回 `traceparent` 与 `X-Trace-ID`。请求完成时输出 `request.done` 日志，字段包括 `request_id`、`method`、`path`、`route`、`code`（业务码）、`http_status`、`cost_ms`、`err`、`caller`，级别按结果自动选择（2xx/3xx 为 info，4xx 为 warn，5xx 为 error）。
