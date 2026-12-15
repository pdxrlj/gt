---
title: 升级与迁移
weight: 90
---

# 升级与迁移
gt 生成的框架代码属于项目自身，但可以通过 `gt update` 从新版本脚手架增量同步，同时保护你已经修改过的业务代码。

## 版本与清单

- 每个项目根目录有 `.gt-manifest.json`，记录模板版本、module、项目名以及**生成时**每个框架 / 模板文件的 sha256 指纹；
- `gt update` 通过对比清单指纹判断文件是否被本地修改过：没改过就安全更新，改过就跳过；
- 脚手架版本号定义在 `github.com/pdxrlj/gt` 的 `Version` 常量，可通过 `gt version` 查看。

## gt update

```bash
cd demo && gt update
gt update -p D:/code/demo -dry-run
```

| 参数 | 说明 |
| --- | --- |
| `-p <目录>` | 项目目录，默认当前目录 |
| `-templates` | 同时更新模板文件（业务代码）；本地修改过的仍会跳过 |
| `-dry-run` | 只报告改动，不写入磁盘 |
| `-force` | 覆盖本地已修改过的文件（谨慎使用） |
| `-no-backup` | 不备份被覆盖的文件 |

行为说明：

- 默认**只更新 `internal/framework/`**；模板生成的业务代码属于你，默认不动；
- 更新前先把将被覆盖的文件备份到 `.gt-backup/<时间戳>/` 下（可用 `-no-backup` 关闭）；
- 输出中按「框架 / 模板」分组列出 `updated`、`added`、`skipped` 等变化，跳过数量会汇总提示；
- 更新完成后刷新 `.gt-manifest.json` 中的版本与指纹；
- 如果本次更新涉及数据库框架而项目 `go.mod` 还没有 GORM 依赖，会提示执行 `go mod tidy` 再构建。

```text
项目 demo 已更新: 1.1.0 -> 1.2.0
框架文件:
  updated    internal/framework/database/gorm_trace.go
  added      internal/framework/database/tracing.go
  skipped    internal/framework/httpx/base.go             本地已修改
备份目录: .gt-backup/20261215-143000
跳过 1 个本地已修改的文件（如需强制覆盖加 -force）
```

> [!TIP]
> 升级框架后建议先 `go mod tidy` 再 `go test ./...`，确认依赖与行为正常。想保留自己对框架的改动时，把改动尽量放在业务层；必须改框架时请留意 `gt update` 会跳过这些文件。

## gt migrate

```bash
gt migrate [-p 项目目录] [-dry-run] [-no-backup]
```

早期版本生成的项目是根目录 `framework/`、根目录 `main.go` 与 `server/http` 结构。`gt migrate` 会把它迁移到当前的 `internal/` 分层结构：

- 移动框架与入口文件到 `internal/framework/`、`cmd/app/` 等新位置；
- 业务代码原样保留，只改写 import 路径；
- 默认备份被改动的文件（`-no-backup` 关闭），`-dry-run` 只输出计划；
- 已经是新结构或不是 gt 项目时会直接报错并退出。

## gt upgrade

```bash
gt upgrade [-from 源码目录]
```

`gt upgrade` 用于从源码重新构建并安装 `gt` 命令本身：

- 自动定位 gt 源码目录：优先 `-from`，其次构建时注入的源码目录、当前目录、Go module cache；
- 在源码目录执行 `go install ./cmd/gt`，并注入当前版本信息（commit、提交时间、源码目录）；
- Windows 下会处理正在使用的 `gt.exe` 替换问题。

## 更新提示

`gt` 命令启动时会异步检查 GitHub 上是否有更新（24 小时内只查一次，结果缓存到用户目录，超时 2 秒，不阻塞命令）：

- 有 commit 信息的构建按 commit 比较；`go install pkg@tag` 这类无 commit 信息的构建退化为版本号比较；
- 提示输出到 stderr，不会污染 `gt new`、`gt version -plain` 等命令的正常输出；
- 设置环境变量 `GT_NO_UPDATE_CHECK=true` 可完全关闭检查。
