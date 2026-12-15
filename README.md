# gt

> 开箱即用的 Go HTTP 项目脚手架与轻量框架：分层架构、泛型路由、结构化日志、GORM 数据库、可选 OpenTelemetry 链路追踪，一条命令生成可直接上线的服务。

[![Docs](https://img.shields.io/badge/docs-pdxrlj.github.io%2Fgt-2563eb)](https://pdxrlj.github.io/gt/)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go)](https://go.dev/)
[![Version](https://img.shields.io/badge/version-v1.2.0-06b6d4)](version.go)

**完整文档：[https://pdxrlj.github.io/gt/](https://pdxrlj.github.io/gt/)**

## 特性

- **清晰的分层架构**：`domain / application / infrastructure / interfaces` 四层，依赖方向单向收敛，`app` 层统一组装。
- **泛型 HTTP 路由**：`Handler[T, R]` 自动完成参数绑定、校验、统一响应信封与业务错误码，未知错误不泄露细节，panic 自动恢复。
- **结构化日志**：基于 `slog` 的 `module + event` 规范，自动携带 `request_id`、`caller`、`trace_id`，支持文本 / JSON 输出。
- **数据库层**：GoFrame 风格链式 `Model`、多分组、事务、关联预加载，底层由 GORM 执行；也可直接使用 `db.Gorm()` 的全部能力（MySQL / PostgreSQL / SQLite）。
- **可选链路追踪**：`local` 模式零依赖、Span 直接输出为日志；`otel` 模式接入 OpenTelemetry + Jaeger；HTTP 与数据库自动埋点，敏感字段自动脱敏。
- **可升级的项目模板**：`gt update` 基于文件指纹只更新未修改的框架文件并自动备份，业务代码安全。

## 快速开始

```bash
# 安装
go install github.com/pdxrlj/gt/cmd/gt@latest

# 生成并运行
gt new demo
cd demo
make run

# 验证
curl "http://localhost:8080/api/v1/hello?name=gt"
# {"code":200,"data":{"message":"hello, gt"}}
```

默认使用内存仓储，无需数据库即可运行。配置 `database` 段后自动切换到数据库仓储；打开 `trace.enabled` 即可启用链路追踪。

## 命令行

| 命令 | 作用 |
| --- | --- |
| `gt new [-o 目录] [-module 路径] [-tidy=false] <项目名>` | 生成新项目 |
| `gt dev [-p 目录] [-main 入口包] [-watch] [-- 参数]` | 运行项目，支持热重启 |
| `gt migrate [-p 目录] [-dry-run] [-no-backup]` | 旧目录结构迁移到 `internal/` 分层结构 |
| `gt update [-p 目录] [-templates] [-dry-run] [-force] [-no-backup]` | 增量更新项目中的框架 / 模板 |
| `gt upgrade [-from 源码目录]` | 从源码重新构建并安装 gt |
| `gt version [-plain] [-verbose]` | 版本与构建信息 |

## 仓库结构

```text
.
├── cmd/gt/              gt 命令行入口
├── framework/           内嵌框架源码（生成项目时复制到 internal/framework/）
│   ├── config/          配置加载与合并
│   ├── database/        GORM 内核的数据库层
│   ├── httpx/           泛型 HTTP 路由与响应封装
│   ├── logx/            基于 slog 的结构化日志
│   └── trace/           链路追踪（local / OpenTelemetry）
├── templates/           项目模板与迁移模板
├── examples/tour/       单文件特性总览（go run ./examples/tour）
├── docs/                Hugo 文档站源码
└── *.go                 生成器、更新器、迁移器与开发服务器
```

## 开发

```bash
make build      # 构建 gt.exe
make install    # go install ./cmd/gt
make test       # go test ./...
make example    # 运行特性总览 examples/tour
make docs-serve # 本地预览文档站（http://127.0.0.1:1313/gt/）
```

文档站基于 [Hugo](https://gohugo.io/) 与内嵌的 [Hextra](https://github.com/imfing/hextra) 主题，推送到 `master` 后由 GitHub Actions 自动发布到 GitHub Pages，详见 [docs/README.md](docs/README.md)。

## 文档导航

- [快速开始](https://pdxrlj.github.io/gt/docs/getting-started/)
- [完整示例：数据库 + 链路追踪](https://pdxrlj.github.io/gt/docs/full-example/)
- [命令行](https://pdxrlj.github.io/gt/docs/cli/)
- [项目结构](https://pdxrlj.github.io/gt/docs/project-structure/)
- [配置](https://pdxrlj.github.io/gt/docs/configuration/)
- [HTTP 框架](https://pdxrlj.github.io/gt/docs/http/)
- [日志](https://pdxrlj.github.io/gt/docs/logging/)
- [数据库](https://pdxrlj.github.io/gt/docs/database/)
- [链路追踪](https://pdxrlj.github.io/gt/docs/tracing/)
- [升级与迁移](https://pdxrlj.github.io/gt/docs/upgrade/)
- [部署](https://pdxrlj.github.io/gt/docs/deployment/)
- [常见问题](https://pdxrlj.github.io/gt/docs/faq/)
