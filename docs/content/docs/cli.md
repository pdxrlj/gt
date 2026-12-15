---
title: 命令行
weight: 20
---

# 命令行
`gt` 提供六个子命令，所有命令都支持 `gt help` 查看用法。

| 命令 | 作用 |
| --- | --- |
| `gt new` | 生成一个新项目 |
| `gt dev` | 在当前项目运行服务，可选热重启 |
| `gt migrate` | 把旧目录结构的项目迁移到 `internal/` 分层结构 |
| `gt update` | 用当前 gt 内嵌的框架 / 模板增量更新已有项目 |
| `gt upgrade` | 从源码重新构建并安装 gt 命令本身 |
| `gt version` | 查看版本与构建信息 |

> [!NOTE]
> 命令启动时会异步检查 GitHub 上是否有更新（24 小时内只查一次，提示写到 stderr，不污染正常输出）。设置环境变量 `GT_NO_UPDATE_CHECK=true` 可关闭检查。

## gt new

```bash
gt new [-o 目录] [-module 路径] [-tidy=false] <项目名>
```

- 目标目录已存在且非空时会拒绝覆盖。
- 生成完成后写入 `.gt-manifest.json`，记录模板版本与每个文件的指纹，供 `gt update` 判断哪些文件被本地修改过。
- 默认执行 `go mod tidy`；`-tidy=false` 时会提示手动执行。

```bash
gt new demo
gt new demo -o D:/code -module github.com/me/demo
```

## gt dev

```bash
gt dev [-p 项目目录] [-main 入口包] [-watch] [-- 程序参数]
```

- 入口包自动识别：优先根目录 `main.go`，其次 `cmd/` 下唯一的 `cmd/<name>/main.go`；有多个时用 `-main ./cmd/app` 指定。
- `-watch`：监听源码变化并自动重启（忽略 `.git`、`vendor`、`tmp` 等目录）。
- `--` 之后的参数原样传给被启动的程序。

```bash
gt dev
gt dev -p D:/code/demo -watch
gt dev -main ./cmd/app -- -port 9000
```

## gt migrate

```bash
gt migrate [-p 项目目录] [-dry-run] [-no-backup]
```

用于把早期版本的项目（根目录 `framework/`、`main.go`、`server/http`）迁移到 `internal/` 分层结构：

- 业务代码原样保留，只调整 import 路径；
- 默认先备份被改动的文件（`-no-backup` 关闭）；
- `-dry-run` 只输出迁移计划，不写入磁盘；
- 已经是新结构或不是 gt 项目时会给出明确错误。

## gt update

```bash
gt update [-p 项目目录] [-templates] [-dry-run] [-force] [-no-backup]
```

把当前 gt 命令内嵌的框架更新到已有项目：

- **默认只更新 `internal/framework/`**，模板生成后的业务代码不动；
- 本地没有改过的文件直接更新；本地修改过的文件默认跳过（`-force` 强制覆盖）；
- 更新前先备份被覆盖的文件到项目内的备份目录（`-no-backup` 关闭）；
- `-templates`：同时更新模板文件（仍会跳过被本地修改过的业务代码）；
- `-dry-run`：只报告会发生的改动，不写入；
- 若本次更新改动了数据库框架但项目 `go.mod` 还缺少 GORM 依赖，会提示执行 `go mod tidy`。

```bash
cd demo && gt update
gt update -p D:/code/demo -dry-run
gt update -templates -force
```

## gt upgrade

```bash
gt upgrade [-from 源码目录]
```

从 gt 源码重新构建并安装 `gt` 命令本身，把新的版本信息（commit、源码目录）写入二进制。`-from` 省略时依次尝试已记录的源码目录、当前目录与 Go module cache。Windows 下会自动处理正在运行的 `gt.exe` 被占用的替换问题。

```bash
gt upgrade -from D:/code/gt
```

## gt version

```bash
gt version            # 打印 banner
gt version -verbose   # 附加 commit、提交时间、源码目录、命令路径、Go 版本
gt version -plain     # 只输出版本号
```
