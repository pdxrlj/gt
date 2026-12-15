---
title: 日志
weight: 60
---

# 日志
`internal/framework/logx` 在标准库 `log/slog` 之上提供统一的事件日志规范：每条日志都必须带 `module`（模块名）与 `event`（事件名），错误统一写入 `err` 字段，调用位置自动写入 `caller`，请求上下文中的 `request_id`、`trace_id` 等字段自动继承。

## 初始化

生成项目的 `internal/app/app.go` 已经完成初始化：

```go
logx.Init(logx.Config{
    App:    cfg.App.Name,
    Level:  cfg.Log.Level,   // debug / info / warn / error
    Format: cfg.Log.Format,  // text / json
})
```

`logx.Config` 字段：

| 字段 | 说明 | 默认值 |
| --- | --- | --- |
| `App` | 应用名，全局以 `app` 字段输出 | 空 |
| `Level` | 最低输出级别 | `info` |
| `Format` | `text`（两行可读排版）或 `json` | `text` |
| `AddSource` | 是否附带 slog 源码位置 | `false` |
| `Output` | 输出目标 | `os.Stdout` |
| `DisableCaller` | 关闭自动 `caller` 字段 | `false`（开启） |
| `TimeFormat` | 时间格式 | `2006-01-02 15:04:05.000` |
| `Color` | `auto` / `always` / `never`，文本模式级别着色 | `auto`（仅终端） |

> [!TIP]
> 生产环境建议 `log.format: json`，方便日志采集；本地开发用默认的 `text`，终端下会自动着色，重定向到文件时自动去掉 ANSI 控制码。

## 输出示例

文本模式（两行排版，主信息与字段分离）：

```text
2026-12-15 14:30:12.345   INFO   生成问候
  └─ app=demo  module=hello  event=hello.greeted  caller=hello/handler.go:42  request_id=9f1c...  trace_id=4bf9...  span_id=...  name=alice
```

JSON 模式：

```json
{"time":"2026-12-15 14:30:12.345","level":"INFO","msg":"生成问候","app":"demo","module":"hello","event":"hello.greeted","caller":"hello/handler.go:42","request_id":"9f1c...","name":"alice"}
```

## 基本用法

```go
// 最常用：At 返回链式 Entry
logx.At(ctx, "order", logx.Event("order.created"), "创建订单").
    Str("order_id", id).
    Int("amount", 100).
    Info()

// 预设 module，避免每处重复写模块名
lg := logx.For(ctx, "order")
lg.Event(logx.Event("order.paid"), "订单已支付").Str("order_id", id).Info()

// 包级快捷方法：Fields 为偶数个 key/value
logx.Info(ctx, "order", logx.Event("order.created"), "创建订单", "order_id", id)
logx.Error(ctx, "order", logx.Event("order.failed"), "创建订单失败", err, "order_id", id)

// 在 HTTP Handler 中
ctx.Logger("hello").Event(logx.Event("hello.greeted"), "生成问候").
    Str("name", r.Name).Info()
```

链式 `Entry` 方法：

| 方法 | 说明 |
| --- | --- |
| `Str(key, v)` / `Int` / `Int64` / `Float64` / `Bool` | 追加类型化字段 |
| `KV(key, v)` / `Fields(kv...)` | 追加任意字段，`Fields` 接收偶数个参数 |
| `Err(err)` | 写入统一 `err` 字段（`Error(err)` 亦可直接传） |
| `Module(m)` / `Event(e)` / `Msg(s)` | 覆盖模块 / 事件 / 文案 |
| `Debug()` / `Info()` / `Warn()` / `Error()` / `Log(level)` | 按级别输出 |

`Entry` 是不可变值语义：每个链式方法都返回新的 `Entry`，中间结果可以安全复用，不会互相污染。

## 约定与事件名

- 所有业务日志必须携带 `module` 与 `event`，便于按模块、事件检索与统计；
- 错误只写入 `err` 字段，**不要拼进 `msg`**；
- 每条日志自动带 `caller`（业务代码的 `文件:行`），定位问题不需要再猜调用点；
- 业务可以自定义事件名：`logx.Event("order.created")`。

框架内置事件常量（`logx.Event*`）：

| 常量 | 值 | 场景 |
| --- | --- | --- |
| `EventInit` | `init` | 应用启动与初始化 |
| `EventServerStart` / `EventServerStop` | `server.start` / `server.stop` | HTTP 服务生命周期 |
| `EventRouteTable` | `route.table` | 路由表打印 |
| `EventRequestStart` / `EventRequestDone` / `EventRequestAbort` | `request.start` / `request.done` / `request.abort` | 请求开始 / 完成 / 被中间件中断 |
| `EventBindFailed` / `EventValidateFailed` / `EventHandlerError` / `EventPanic` | `request.bind_failed` / `request.validate_failed` / `request.handler_error` / `request.panic` | 请求异常 |
| `EventDBConnect` / `EventDBSQL` / `EventDBTransaction` | `database.connect` / `database.sql` / `database.transaction` | 数据库日志 |
| `EventTraceSpan` | `trace.span` | local 模式的链路 Span |

统一字段名常量：`KeyModule`、`KeyEvent`、`KeyErr`、`KeyRequestID`、`KeyMethod`、`KeyPath`、`KeyRoute`、`KeyCode`、`KeyHTTPStatus`、`KeyCostMS`、`KeyAddr`、`KeyCaller`、`KeyTraceID`、`KeySpanID`。

## 上下文字段继承

通过 `logx.With` 写入 `context` 的字段会被后续所有日志自动继承：

```go
ctx = logx.With(ctx, "order_id", id, "tenant", "acme")
logx.At(ctx, "order", logx.Event("order.paid"), "订单已支付").Info() // 自动带 order_id 与 tenant

v := logx.Value(ctx, "order_id") // 读取字段
```

HTTP 请求的 `request_id`、`method`、`path` 由框架自动写入；启用链路追踪后 `trace_id`、`span_id` 也会写入请求上下文，因此 Handler、用例、数据库层的日志都会自动带齐这些字段。

```go
ctx, id := logx.EnsureRequestID(ctx) // 没有 request_id 时生成并写入 ctx
id = logx.NewRequestID()             // 直接生成一个随机 ID
```

## 与 HTTP 框架的配合

- 请求完成日志 `request.done` 自动记录 `code`、`http_status`、`cost_ms`、`err`，级别随结果变化（4xx 为 warn，5xx 为 error）；
- 参数绑定失败、校验失败、Handler 返回错误、panic 分别记录对应事件日志；
- 数据库的 SQL 日志与事务日志自动携带当前请求的 `request_id` / `trace_id`，无需手工传递。
