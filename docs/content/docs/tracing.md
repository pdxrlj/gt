---
title: 链路追踪
weight: 90
---

框架内置 `internal/framework/trace`，**OpenTelemetry 是可选的**：

- `enabled: false`（默认）：完全关闭，所有埋点为空操作，没有额外开销；
- `mode: local`：使用框架内置轻量链路，不依赖 OpenTelemetry 与外部 Collector，Span 以 `trace.span` 事件写入日志，适合本地开发与轻量部署；
- `mode: otel`：使用 OpenTelemetry SDK，通过 OTLP HTTP 导出到 Collector / Jaeger 等后端。

## 快速启用

### 方式一：local 模式（零依赖，只写日志）

**1. 打开开关** —— 在 `.env` 中追加（或写在 `config/app.base.yaml` 的 `trace` 段）：

```dotenv
TRACE_ENABLED=true
TRACE_MODE=local
```

**2. 启动并确认**：

```bash
make run
```

启动日志出现下面这行即开启成功：

```text
INFO  链路追踪已启用  module=app event=init mode=local service=demo endpoint=
```

**3. 发请求看日志**：

```bash
curl -s "http://localhost:8080/api/v1/hello?name=alice&token=secret123" \
  -H "traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
```

请求日志、业务日志、SQL 日志都会带上同一个 `trace_id`，并输出 `event=trace.span` 的 Span 日志（详见[下方示例](#local-模式日志详解)）。

### 方式二：otel 模式（导出到 Jaeger，看链路 UI）

**1. 启动 Jaeger**（任选其一）：

```bash
make trace-up    # 只启动 Jaeger（docker compose up -d jaeger），配合本地 make run
# 或者
make up          # 一键启动 app + Jaeger，容器内自动注入 TRACE_ENABLED=true / TRACE_MODE=otel / TRACE_ENDPOINT=http://jaeger:4318
```

**2. 配置应用**（使用 `make trace-up` + 本地 `make run` 时）：

```dotenv
TRACE_ENABLED=true
TRACE_MODE=otel
TRACE_SERVICENAME=demo
TRACE_ENDPOINT=http://127.0.0.1:4318
```

**3. 请求并查看链路**：

```bash
curl "http://localhost:8080/api/v1/hello?name=alice"
```

打开 <http://localhost:16686>，**Service** 选择 `demo`，点击 **Find Traces**，点开任意一条即可看到 `GET /api/v1/hello` → `hello.(*Handler).Hello` → `db.insert` 的 Span 树与耗时。

> [!WARNING]
> `TRACE_ENDPOINT` 取决于应用运行位置：本地 `make run` 用 `http://127.0.0.1:4318`；在 compose 容器内必须用服务名 `http://jaeger:4318`（容器里的 `127.0.0.1` 指向容器自身）。

完整的数据库 + 链路追踪联动流程见 [完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}})。

## 配置

```yaml
trace:
  enabled: true
  mode: local                  # local（默认）：内置轻量链路；otel：OpenTelemetry + OTLP
  serviceName: demo            # 缺省使用 app.name
  endpoint: http://127.0.0.1:4318   # 仅 mode=otel 使用（OTLP HTTP）
  sampleRatio: 1.0             # 采样比例 0~1，默认 1
  recordRequest: true          # 记录请求参数（脱敏 + 截断），默认 true
  recordDBArgs: false          # 是否记录 SQL 参数，默认 false
  maxAttrLen: 2048             # 单个属性最大长度，超出截断并加 …(truncated)
  redactKeys: []               # 追加需要脱敏的字段名
```

环境变量同样可以覆盖：`TRACE_ENABLED`、`TRACE_MODE`、`TRACE_SERVICENAME`、`TRACE_ENDPOINT`、`TRACE_SAMPLERATIO`、`TRACE_RECORDREQUEST`。

生成的 `internal/app/app.go` 已经完成初始化与优雅关闭：

```go
if cfg.Trace.ServiceName == "" {
    cfg.Trace.ServiceName = cfg.App.Name
}
if err := trace.Init(cfg.Trace); err != nil {
    return err
}
defer func() {
    shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    _ = trace.Shutdown(shutdownCtx)
}()
```

## 自动采集内容

无需写任何代码，框架自动埋点：

**HTTP 层**

- 根 Span：`GET /api/v1/hello`（`kind=server`），记录 `http.request.method`、`http.route`、`url.path`、`url.query`（脱敏）、`request.id`、`client.address`、`user_agent.original`、`request.path_params`、`request.params`（绑定后的请求体，脱敏 + 截断）、`app.biz_code`、`http.response.status_code`；
- 子 Span：每个中间件一个 `middleware <name>`，每个 Handler 一个 `hello.(*Handler).Hello`；
- 错误：绑定失败、校验失败、Handler 返回错误、空响应、panic 都会记录到对应 Span；5xx 标记 `span_status=error`。

**数据库层**

- Model 操作：`db.query` / `db.insert` / `db.update` / `db.delete`；
- 原生 SQL：`db.exec` / `db.query`；
- 事务：`db.transaction`，带 `db.transaction.action`（`BEGIN` / `COMMIT` / `ROLLBACK`）与 panic 标记；
- 直接使用 `db.Gorm()`：GORM 回调自动生成 `gorm.create` / `gorm.query` / `gorm.update` / `gorm.delete` / `gorm.row` / `gorm.raw` Span；
- 公共属性：`db.system`、`db.operation`、`db.group`、`db.table`、`db.statement`、`db.statement.parameters`（`recordDBArgs: true` 时）、`db.rows_affected` / `db.rows_returned`、`dry_run`。

**上下文传播与日志联动**

- 解析请求头 `traceparent`（W3C Trace Context）续接上游链路，响应头回写 `traceparent` 与 `X-Trace-ID`；
- `logx` 自动把 `trace_id`、`span_id` 写入请求上下文，该请求的所有日志（请求日志、业务日志、SQL 日志）都会自动携带；
- 手动调用 `trace.Start` 包裹的数据库操作会通过 `MarkInstrumented` 避免重复生成 DB Span。

## local 模式日志详解

不接任何外部组件，只需打开开关：

```yaml
trace:
  enabled: true
  mode: local
```

启动后发起请求：

```bash
curl -s "http://localhost:8080/api/v1/hello?name=alice&token=secret123" \
  -H "traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
```

日志中会出现一组共享同一 `trace_id` 的 `event=trace.span` 记录：

```json
{"level":"INFO","event":"trace.span","trace_id":"4bf92f35...","span_id":"...","name":"GET /api/v1/hello","kind":"server","cost_ms":3,"parent_span_id":"00f067aa0ba902b7","span_status":"ok","url.query":"name=alice&token=%5BREDACTED%5D","request.params":"{\"name\":\"alice\"}","http.response.status_code":200}
{"level":"INFO","event":"trace.span","trace_id":"4bf92f35...","parent_span_id":"...","name":"hello.(*Handler).Hello","kind":"internal","cost_ms":1,"span_status":"ok"}
```

字段说明：`trace_id`、`span_id`、`parent_span_id`、`name`、`kind`、`cost_ms`、`span_status`、`status_message`、业务属性（直接平铺在字段中）、`events`、`err`。错误或 `span_status=error` 时以 error 级别输出。

## 使用 Jaeger 查看链路（otel 模式）

模板自带 `docker-compose.yml`，一个命令同时拉起应用与 Jaeger（OTLP HTTP 接收 + 链路查询 UI）：

```bash
make up          # docker compose up -d --build
# 浏览器打开 http://localhost:16686，Service 选 demo 查看 Span 树与耗时
make logs        # 查看应用日志
make down        # 停止并移除容器
```

compose 中 `app` 服务预设了环境变量：

```yaml
TRACE_ENABLED: "true"
TRACE_MODE: "otel"
TRACE_SERVICENAME: "demo"
TRACE_ENDPOINT: "http://jaeger:4318"
```

本地用 `gt dev` 调试时，可以只拉起 Jaeger：

```bash
make trace-up    # 只启动 Jaeger（端口 16686 / 4318）
TRACE_ENABLED=true TRACE_MODE=otel TRACE_ENDPOINT=http://127.0.0.1:4318 make dev
make trace-down  # 停止 Jaeger
```

> [!NOTE]
> `mode: otel` 时 `endpoint` 支持完整 URL（如 `http://jaeger:4318` 或带路径的 `https://collector.example.com/v1/traces`），也支持裸 `host:port`。OTLP 导出为异步批量发送，服务退出时 `trace.Shutdown` 会刷新缓冲的 Span。

## 手动埋点

自动埋点已覆盖 HTTP 与数据库全链路，手动埋点用于补充业务维度信息。所有方法都是 nil-safe 的，不启用追踪时无需加判断。

**给当前 Span 添加信息**（Handler 内拿到的是自动创建的 Handler 子 Span）：

```go
func (h *Handler) Hello(ctx *httpx.Context, r HelloRequest) (*httpx.Response[HelloResponse], error) {
    span := trace.SpanFromContext(ctx.ReqContext())
    span.SetAttr("user.name", r.Name)
    span.AddEvent("greeting.start", "name", r.Name)

    if err := h.useCase.Greet(ctx.ReqContext(), r.Name); err != nil {
        span.RecordError(err) // 只记错误，不改变状态
        return nil, err
    }
    return httpx.OK(HelloResponse{Message: "hi"}), nil
}
```

**为一段逻辑新建子 Span**：

```go
tctx, span := trace.Start(ctx.ReqContext(), "biz.greet",
    trace.WithKind(trace.KindInternal),
    trace.WithAttr("user.name", r.Name),
)
defer span.End()

// 用 tctx 往下传，后续 trace.Start 与数据库调用都会挂在这个子 Span 下
_ = doSomething(tctx)
```

**设置错误与状态**：

```go
span.MarkError(err)                          // 等价于 RecordError + SetStatus(Error, err.Error())
span.SetStatus(trace.StatusError, "库存不足")
span.SetAttrs("key1", "v1", "key2", 2)       // 批量设置属性
span.RecordError(err)
```

**Span 常用 API**：

| 方法 | 说明 |
| --- | --- |
| `trace.Start(ctx, name, opts...)` | 创建子 Span，返回新 ctx 与 `*Span`；`WithKind`、`WithAttr`、`WithAttrs` 可选 |
| `trace.SpanFromContext(ctx)` | 取当前 Span（可能为 nil） |
| `trace.TraceID(ctx)` / `trace.SpanID(ctx)` | 取当前链路 ID / Span ID |
| `span.SetAttr(k, v)` / `SetAttrs(kv...)` / `AddEvent(name, kv...)` | 属性与事件 |
| `span.RecordError(err)` / `SetStatus(code, msg)` / `MarkError(err)` | 错误与状态 |
| `span.End()` | 结束 Span（内部 `sync.Once`，重复调用安全） |
| `trace.Enabled()` / `trace.Mode()` | 是否启用 / 当前模式 |

**脱敏与截断**：`redactKeys` 与 `maxAttrLen` 只作用于 `Sanitize*` 函数，手动设置可能含敏感信息的属性时请先处理：

```go
span.SetAttr("payload", trace.SanitizeJSON(obj))
span.SetAttr("text", trace.SanitizeString(s))
span.SetAttr("query", trace.SanitizeQuery(rawQuery))
```

默认脱敏字段：`password`、`passwd`、`pwd`、`secret`、`token`、`access_token`、`refresh_token`、`authorization`、`cookie`、`set-cookie`（按包含关系匹配，忽略大小写与 `_`、`-`），可通过 `redactKeys` 追加。脱敏后的值统一替换为 `[REDACTED]`。

## 排查：链路没生效 / Jaeger 看不到

| 现象 | 原因与处理 |
| --- | --- |
| 启动日志没有 `链路追踪已启用` | 没读到 `trace` 配置：确认 `.env` 里 `TRACE_ENABLED=true`（或 YAML 中 `trace.enabled: true`），并重启服务 |
| 只有 `trace_id` 字段，没有 `event=trace.span` 日志 | `mode=otel` 时 Span 导出到后端而不是写日志；想看日志请用 `mode=local` |
| Jaeger 的 Service 列表里没有 `demo` | 确认 `serviceName`（环境变量 `TRACE_SERVICENAME`）与你在 Jaeger 里查找的一致；确认应用日志里 `endpoint=` 指向正确地址 |
| 本地 `make run` 连不上 Jaeger | `TRACE_ENDPOINT` 用 `http://127.0.0.1:4318`，并确认 `make trace-up` 已启动且 `4318` 端口映射正常 |
| compose 里 app 连不上 Jaeger | 容器内必须用服务名 `http://jaeger:4318`，不能用 `127.0.0.1` |
| 刚请求完 Jaeger 里搜不到 | OTLP 是异步批量导出，稍等 1~2 秒再点 Find Traces；注意 Jaeger 右上角时间范围（默认 Last 1 Hour） |
| 采样后链路变少 | `sampleRatio` 小于 1 时按比例采样；本地调试设为 `1.0` |

## 完全关闭

删除 `trace` 配置或设置 `enabled: false`（默认值）即可。此时 `trace.Start` 返回不携带 Span 的 ctx 与 nil-safe 的 `*Span`，`Init` 会关闭已存在的 Provider，所有埋点不产生日志、不导出数据。
