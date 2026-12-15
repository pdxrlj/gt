---
title: 常见问题
weight: 120
---

# 常见问题
### 为什么接口的 HTTP 状态码永远是 200？

框架统一用响应体里的 `code` 表示业务结果，HTTP 状态恒为 200（`HEAD` 请求返回 200 无内容）。这样前端只需解析一种结构：

```json
{"code":400,"msg":"name: 姓名不能为空","data":null}
```

未知错误统一为 `code=500`、`msg="internal error"`，内部错误细节只写入日志的 `err` 字段。

### 没配置数据库能跑吗？

能。`database` 段为空时，生成的 `app.go` 会自动使用内存仓储，接口行为与数据库仓储一致（重启后数据清空）。想接数据库时取消 `config/app.base.yaml` 中 `database` 段的注释并执行 `sql/init.sql` 即可。

### 为什么 `gt update` 之后编译提示缺少依赖？

`gt update` 只同步框架源码，不会改动 `go.mod`。如果本次更新涉及数据库框架（引入 GORM 相关依赖），命令会提示你进入项目目录执行 `go mod tidy` 再构建。

### `gt update` 会覆盖我改过的代码吗？

不会。`gt update` 通过 `.gt-manifest.json` 中的文件指纹判断哪些文件被本地修改过：未修改的框架文件直接更新，已修改的默认跳过并汇总提示；被覆盖的文件会先备份到 `.gt-backup/<时间戳>/`。只有显式加 `-force` 才会强制覆盖。

### 为什么路由表打印了两次 / 怎么关掉？

路由表设计为只打印一次：`Server.Start` 会调用 `PrintRoutesOnce`；若没经过 `Server`（例如直接使用 `Base` 或单元测试），首个请求到达时由路由表中间件补打一次。需要关闭时用：

```go
router := httpx.New(httpx.WithoutRouteTable())
```

测试中只想静音输出：`httpx.New(httpx.WithRouteWriter(io.Discard))`。

### 怎么使用 echo 的原生能力？

`router.Echo()` 返回底层 `*echo.Echo`，`group.EchoGroup()` 返回 `*echo.Group`，可以注册 echo 原生中间件、静态资源等；`router.Raw(method, path, echo.HandlerFunc)` 用于注册不走泛型封装的处理器。

### 怎么关闭或替换日志输出？

`logx.Init` 使用 `logx.Config.Output` 可指定任意 `io.Writer`；`logx.New(cfg)` 只构造 logger 不设为全局默认；`logx.SetDefault(logger)` 可替换默认 logger。关闭 `caller` 字段：`logx.Config{DisableCaller: true}` 或 `logx.SetCallerEnabled(false)`。

### 日志颜色怎么控制？

文本模式下 `Color` 支持 `auto`（默认，仅输出到终端时着色）/ `always` / `never`；路由表着色可用环境变量 `GT_COLOR=always|never` 强制。重定向到文件时默认都不输出 ANSI 控制码。

### 链路追踪会不会拖慢服务？

`enabled: false`（默认）时所有埋点都是空操作，没有额外开销。开启后 `local` 模式只增加日志输出；`otel` 模式通过批量异步导出，建议生产环境按需设置 `sampleRatio`。`recordRequest` 默认开启但会对敏感字段脱敏并按 `maxAttrLen` 截断；SQL 参数默认不记录，需要时再打开 `recordDBArgs`。

### 怎么只使用内置轻量追踪、不装 Jaeger？

设置 `trace.enabled: true`、`trace.mode: local` 即可，不依赖 OpenTelemetry 与任何外部组件，Span 以 `event=trace.span` 的日志输出。需要链路 UI 时再切到 `mode: otel` 并执行 `make up`（或 `make trace-up`）。

### `gt new` 时跳过了 tidy，后面怎么办？

进入项目目录执行 `go mod tidy` 再构建即可。`gt new -tidy=false` 适合网络较慢或需要先改 `go.mod` 的场景。

### `go install` 后提示找不到 `gt` 命令？

确认 `$(go env GOPATH)/bin`（Windows 为 `%USERPROFILE%\go\bin`）已加入 `PATH`，然后重新打开终端。

### 如何关闭 gt 启动时的更新检查？

设置环境变量 `GT_NO_UPDATE_CHECK=true` 或 `1`。
