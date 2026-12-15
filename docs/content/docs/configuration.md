---
title: 配置
weight: 50
---

gt 的配置由 `internal/framework/config` 负责加载：按固定顺序读取多份 YAML 与环境变量，深度合并后按 `config` 标签解码到结构体。生成项目的 `internal/config/config.go` 已经封装好默认加载逻辑。

## 加载顺序与优先级

模板默认的加载方式：

```go
var cfg Config
err := gtconfig.Load(&cfg,
    gtconfig.WithDir("config"),
    gtconfig.WithPrefix("app."),
    gtconfig.WithSuffix(".yaml"),
    gtconfig.WithNames("base", "local"),
    gtconfig.WithEnvFiles(".env"),
    gtconfig.WithAllowMissing(true),
)
```

来源与优先级从低到高：

1. `config/app.base.yaml` —— 基础默认值（随项目提交）
2. `config/app.local.yaml` —— 本地覆盖（可缺省，建议加入 `.gitignore`）
3. 系统环境变量 —— 至少包含两段的 key 才会参与合并（如 `APP_PORT`、`DATABASE_DEFAULT_HOST`），避免 `PATH`、`HOME` 这类单段变量误命中
4. `.env` 文件 —— 优先级最高，也会覆盖系统环境变量

合并规则：map 递归深度合并，其他类型后加载的覆盖先加载的。

> [!NOTE]
> `.env` 会先写入进程环境，因此 YAML 中的 `${VAR:default}` 占位符也能读到 `.env` 的值。占位符格式为 `${NAME}` 或 `${NAME:默认值}`。

## config 标签与环境变量映射

结构体字段通过 `config` 标签与配置 key 对应，与字段名解耦：

```go
type Config struct {
    App struct {
        Name string `config:"name"`
        Host string `config:"host"`
        Port int    `config:"port"`
    } `config:"app"`
    Log struct {
        Level  string `config:"level"`
        Format string `config:"format"`
    } `config:"log"`
    Database database.Config `config:"database"`
    Trace    trace.Config    `config:"trace"`
}
```

环境变量 key 大小写不敏感，`_` 与 `.` 都视为路径分隔符：

| 配置路径 | 对应环境变量 |
| --- | --- |
| `app.port` | `APP_PORT` |
| `log.format` | `LOG_FORMAT` 或 `LOG.FORMAT` |
| `database.default.host` | `DATABASE_DEFAULT_HOST` |
| `database.default.maxConnLifeTime` | `DATABASE_DEFAULT_MAXCONNLIFETIME` |
| `trace.enabled` | `TRACE_ENABLED` |

解码器还支持弱类型转换与时长字符串（如 `30m`、`5s`）。

## 默认配置

生成的 `config/app.base.yaml` 默认只启用基础配置：

```yaml
app:
  name: demo
  host: ${APP_HOST:}
  port: ${APP_PORT:8080}
log:
  level: info
  format: text
```

- `app.host` 为空表示监听所有网卡（`Addr()` 返回 `:8080`）；
- `log.level` 支持 `debug` / `info` / `warn` / `error`；
- `log.format` 支持 `text`（带颜色的可读格式）与 `json`。

`database` 与 `trace` 两段默认以注释形式给出示例，按需取消注释即可。

## 数据库配置

`database` 是按分组名组织的 map（默认分组名为 `default`），支持两种写法，同时存在时非空字段覆盖 `link` 解析出的值：

```yaml
# 方式一：link 一行式 type:user:pass@protocol(address)/dbname?params
database:
  default:
    link: "mysql:root:${DB_PASS:123456}@tcp(127.0.0.1:3306)/demo?charset=utf8mb4&loc=Local&parseTime=true"

# 方式二：拆开字段（未填写的字段使用默认值）
database:
  default:
    type: mysql            # mysql / mariadb / pgsql / postgres / sqlite
    host: 127.0.0.1
    port: 3306
    user: root
    pass: ${DB_PASS:123456}
    name: demo
    charset: utf8mb4
    debug: true            # 输出 SQL 日志（Info 级别）
    dryRun: false          # 只打印 SQL 不执行
    prefix: ""             # 表名前缀：Model("hello_greeting") -> prefix + "hello_greeting"
    maxIdleConnCount: 10
    maxOpenConnCount: 100
    maxConnLifeTime: 30m
```

- 多分组：再加一套 `database.user`，代码里用 `manager.DB("user")` 获取；
- `sqlite` 的 `name` 为文件路径或 `:memory:`；
- 不配置 `database` 段时服务使用内存仓储，无需数据库即可运行。

想从零把数据库跑起来（启动 MySQL、建表、验证生效），见 [数据库 · 快速启用]({{< relref "/docs/database" >}}#快速启用3-步) 与 [完整示例]({{< relref "/docs/full-example" >}})。完整字段与用法见 [数据库]({{< relref "/docs/database" >}})。

## 链路追踪配置

```yaml
trace:
  enabled: true
  mode: local                  # local：内置轻量链路；otel：OpenTelemetry + OTLP
  serviceName: demo
  endpoint: http://127.0.0.1:4318   # 仅 mode=otel 使用
  sampleRatio: 1.0
  recordRequest: true          # 记录请求参数（脱敏 + 截断）
  recordDBArgs: false          # 是否记录 SQL 参数
  maxAttrLen: 2048
  redactKeys: []               # 追加需要脱敏的字段名
```

常用环境变量：`TRACE_ENABLED`、`TRACE_MODE`、`TRACE_SERVICENAME`、`TRACE_ENDPOINT`、`TRACE_SAMPLERATIO`、`TRACE_RECORDREQUEST`。开启步骤与 Jaeger 用法见 [链路追踪 · 快速启用]({{< relref "/docs/tracing" >}}#快速启用)，完整说明见 [链路追踪]({{< relref "/docs/tracing" >}})。

## .env 示例

项目根目录的 `.env.example` 列出了常用变量，复制为 `.env` 即可生效（`.env` 已在 `.gitignore` 中）：

```bash
APP_PORT=8080

# DATABASE_DEFAULT_TYPE=mysql
# DATABASE_DEFAULT_HOST=127.0.0.1
# DATABASE_DEFAULT_PORT=3306
# DATABASE_DEFAULT_USER=root
# DATABASE_DEFAULT_PASS=123456
# DATABASE_DEFAULT_NAME=demo
# DATABASE_DEFAULT_DEBUG=true

# TRACE_ENABLED=true
# TRACE_MODE=local
# TRACE_SERVICENAME=demo
# TRACE_ENDPOINT=http://127.0.0.1:4318
```

## 单独使用配置加载器

框架的 `config` 包可以独立用于其他配置文件（`examples/tour` 中有完整演示）：

| 选项 | 作用 |
| --- | --- |
| `WithDir(dir)` | 按名称扫描配置的目录，默认 `config` |
| `WithPrefix(prefix)` / `WithSuffix(suffix)` | 文件名前缀与后缀，默认后缀 `.yaml` |
| `WithNames(names...)` | 显式指定要加载的文件名（不含前后缀），按顺序合并 |
| `WithFiles(files...)` | 直接指定完整文件路径 |
| `WithEnvFiles(files...)` | 指定环境变量文件，默认 `.env` |
| `WithAllowMissing(bool)` | 配置文件或目录不存在时不报错 |
| `WithoutEnv()` | 不读取任何 `.env` 文件，同时不再把环境变量合并进配置（YAML 中的 `${VAR}` 仍会展开） |
| `WithoutEnvAsConfig()` | 环境变量只用于 `${VAR}` 展开，不合并进配置结构体 |
| `WithoutSystemEnv()` | 不合并系统环境变量（`.env` 文件仍会合并） |
| `WithoutExpandEnv()` | 关闭 `${VAR:default}` 展开 |
| `WithDelimiter(d)` | 环境变量路径分隔符，默认 `.` |
