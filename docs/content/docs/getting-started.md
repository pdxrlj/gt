---
title: 快速开始
weight: 10
---

本节用五分钟生成并运行第一个 gt 项目。

## 环境要求

- Go 1.27 及以上（生成项目的 `go.mod` 与当前脚手架保持一致）
- Git（`go install` 拉取模块需要）
- 可选：Docker（运行 Jaeger 链路追踪后端或容器化部署时需要）

## 安装 gt

推荐使用 `go install`，会自动拉取最新发布版本：

```bash
go install github.com/pdxrlj/gt/cmd/gt@latest
```

请确认 `$(go env GOPATH)/bin`（Windows 为 `%USERPROFILE%\go\bin`）在 `PATH` 中。验证安装：

```bash
gt version
```

也可以从源码构建并安装：

```bash
git clone https://github.com/pdxrlj/gt.git
cd gt
make install        # go install ./cmd/gt（推荐）
# 或 make build     # 在当前目录生成 gt.exe
```

> [!TIP]
> `gt version -verbose` 可以查看 commit、提交时间、源码目录与 Go 版本；`gt version -plain` 只输出版本号，适合脚本使用。

## 创建项目

```bash
gt new demo
cd demo
```

`gt new` 支持以下参数：

| 参数 | 说明 | 默认值 |
| --- | --- | --- |
| `-o <目录>` | 输出父目录 | 当前目录 |
| `-module <路径>` | Go module 路径，例如 `github.com/me/demo` | 等于项目名 |
| `-tidy=false` | 跳过生成后的 `go mod tidy` | 执行 tidy |

项目名需以字母开头，仅包含字母、数字、`-` 与 `_`。生成完成后会得到类似下面的结构：

```text
demo/
├── cmd/app/                 入口，只调用 app.Run
├── internal/
│   ├── app/                 依赖组装与启动编排
│   ├── config/              配置结构与加载
│   ├── domain/hello/        领域层：实体与仓储接口
│   ├── application/hello/   应用层：用例编排
│   ├── infrastructure/      基础设施层：内存 / 数据库仓储
│   ├── interfaces/http/     接口层：路由注册、Handler、DTO
│   └── framework/           gt 框架源码（由 gt update 管理）
├── config/app.base.yaml     默认配置
├── sql/init.sql             建表脚本（启用数据库时使用）
├── docker-compose.yml       统一启动 app + Jaeger
├── .env.example             环境变量示例
├── Makefile
└── README.md
```

## 启动服务

```bash
make run
# 等价于 go run ./cmd/app
```

启动日志中会打印监听地址，并在首个请求到达时输出一次路由表：

```text
INFO  项目启动  module=app event=init addr=:8080 caller=app/app.go:38
INFO  HTTP 服务启动  module=httpx event=server.start addr=:8080 caller=httpx/server.go:64
```

开发阶段推荐使用热重启：

```bash
gt dev -watch
```

`gt dev` 会自动识别 `cmd/app` 入口（存在多个入口时用 `-main ./cmd/xxx` 指定），`--` 之后的参数会原样透传给程序：

```bash
gt dev -- -h
```

## 验证接口

项目自带两个示例接口：`/healthz`（原生处理器）与 `/api/v1/hello`（泛型业务处理器）。

```bash
curl http://localhost:8080/healthz
# {"code":200,"data":{"status":"ok"}}

curl "http://localhost:8080/api/v1/hello?name=gt"
# {"code":200,"data":{"message":"hello, gt"}}

curl "http://localhost:8080/api/v1/hello"
# {"code":400,"msg":"name: 姓名不能为空","data":null}
```

默认使用内存仓储保存问候记录，**无需任何数据库即可运行**：

```bash
curl "http://localhost:8080/api/v1/hello/history?limit=5"
```

## 接着往下：接入数据库与链路追踪

到这里项目已经跑起来了。接下来最常见的是两件事：

- **接数据库**：启动 MySQL → 导入 `sql/init.sql` → 在 `.env` 里填 `DATABASE_DEFAULT_*`（或取消 `config/app.base.yaml` 中 `database` 段注释）→ 重启后日志出现 `使用数据库仓储`；
- **开链路追踪**：在 `.env` 里设 `TRACE_ENABLED=true`、`TRACE_MODE=local` 即可零依赖使用；要 Jaeger 链路 UI 则用 `make trace-up` / `make up` 并设 `TRACE_MODE=otel`。

这两件事的每一步（含命令、配置、期望输出与排查）都写在 [完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}}) 里，按顺序复制命令即可跑通。

## 下一步

- 想按步骤把数据库和链路追踪都接上：[完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}})
- 想深入数据库用法：[数据库]({{< relref "/docs/database" >}}) 与 [配置]({{< relref "/docs/configuration" >}})
- 想了解链路追踪细节：[链路追踪]({{< relref "/docs/tracing" >}})
- 想看完整框架能力：`go run ./examples/tour`（说明见 [特性总览]({{< relref "/docs/tour" >}})）
- 想部署到服务器：[部署]({{< relref "/docs/deployment" >}})
