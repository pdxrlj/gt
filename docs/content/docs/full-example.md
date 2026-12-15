---
title: 完整示例：数据库 + 链路追踪
weight: 20
---

[快速开始]({{< relref "/docs/getting-started" >}}) 只用内存仓储、未开启追踪就能跑起来。这一篇从一个空目录开始，把 **MySQL 数据库** 与 **链路追踪** 都接上，完整走一遍：创建项目 → 启动数据库 → 配置 → 启动服务 → 验证接口 → 查看链路。

## 最终效果

跑完本示例后，你会得到：

- 一个监听 `:8080` 的 `demo` 服务，数据写入 MySQL 的 `hello_greeting` 表，重启后数据仍在；
- 每条请求的日志都带 `request_id`、`trace_id`、`span_id`，SQL 日志与业务日志可以按 `trace_id` 串起来；
- 两种追踪模式都可用：`local`（只写日志，零依赖）和 `otel`（导出到 Jaeger，在 UI 里看 Span 树与耗时）；
- 一条 `docker compose up` 同时拉起 MySQL + 应用 + Jaeger 的完整编排。

## 前置条件

- Go 1.27+，已安装 `gt`（`go install github.com/pdxrlj/gt/cmd/gt@latest`）
- Docker（用于启动 MySQL 与 Jaeger；已有本地 MySQL 也可以）
- `curl`

## 第 1 步：创建并跑起项目

```bash
gt new demo
cd demo
make run
```

看到 `HTTP 服务启动 addr=:8080` 后，另开一个终端验证：

```bash
curl "http://localhost:8080/api/v1/hello?name=gt"
# {"code":200,"data":{"message":"hello, gt"}}
```

此时日志里是 `未配置数据库，使用内存仓储`，`trace` 也未启用。先 `Ctrl+C` 停掉，接下来接入数据库与链路追踪。

## 第 2 步：启动 MySQL 并建表

### 方式 A：用 Docker 启动 MySQL（推荐）

```bash
docker run -d --name gt-mysql \
  -p 3306:3306 \
  -e MYSQL_ROOT_PASSWORD=123456 \
  -e MYSQL_DATABASE=demo \
  mysql:8.4
```

`MYSQL_DATABASE=demo` 会自动创建 `demo` 库。等待容器就绪（看到 `ready for connections` 即可）：

```bash
docker logs -f gt-mysql
```

然后导入项目自带的建表脚本 `sql/init.sql`：

```bash
docker exec -i gt-mysql mysql -uroot -p123456 demo < sql/init.sql
```

验证表已创建：

```bash
docker exec -it gt-mysql mysql -uroot -p123456 demo -e "SHOW TABLES; DESC hello_greeting;"
```

### 方式 B：使用已有 MySQL

```bash
mysql -h 127.0.0.1 -P 3306 -u root -p -e "CREATE DATABASE IF NOT EXISTS demo DEFAULT CHARSET utf8mb4;"
mysql -h 127.0.0.1 -P 3306 -u root -p demo < sql/init.sql
```

> [!NOTE]
> 不想装 MySQL 也可以零依赖验证整条链路：把下面配置里的 `type` 换成 `sqlite`、`name` 换成 `demo.db`，再手动建一张同结构的表即可（框架内置纯 Go SQLite 驱动，无需 CGO）。

## 第 3 步：配置数据库

`database` 段支持两种配置位置，**任选其一**（同时存在时 `.env` 优先级最高）：

### 方式一：用 `.env`（推荐，本地开发）

`.env` 已在 `.gitignore` 中，不会把密码提交到仓库；而且**不需要修改 YAML**，环境变量会自动组装出 `database.default` 配置：

```bash
cp .env.example .env
```

编辑 `.env`：

```dotenv
APP_PORT=8080

DATABASE_DEFAULT_TYPE=mysql
DATABASE_DEFAULT_HOST=127.0.0.1
DATABASE_DEFAULT_PORT=3306
DATABASE_DEFAULT_USER=root
DATABASE_DEFAULT_PASS=123456
DATABASE_DEFAULT_NAME=demo
DATABASE_DEFAULT_DEBUG=true
```

### 方式二：修改 YAML

编辑 `config/app.base.yaml`，取消 `database` 段注释（或新建 `config/app.local.yaml` 只写这一段，本地覆盖不会影响基础配置）：

```yaml
database:
  default:
    type: mysql
    host: 127.0.0.1
    port: 3306
    user: root
    pass: ${DB_PASS:123456}
    name: demo
    charset: utf8mb4
    debug: true
```

或者使用一行式 `link`：

```yaml
database:
  default:
    link: "mysql:root:${DB_PASS:123456}@tcp(127.0.0.1:3306)/demo?charset=utf8mb4&loc=Local&parseTime=true"
```

配置项完整说明见 [数据库]({{< relref "/docs/database" >}})，加载顺序与优先级见 [配置]({{< relref "/docs/configuration" >}})。

## 第 4 步：启动并验证数据库生效

```bash
make run
```

启动日志中应出现（顺序为 项目启动 → 数据库连接成功 → 使用数据库仓储 → HTTP 服务启动）：

```text
INFO  数据库连接成功  module=database event=database.connect group=default driver=mysql target=127.0.0.1:3306/demo
INFO  使用数据库仓储  module=app event=init group=default driver=mysql
```

看到 `使用数据库仓储` 就说明已从内存仓储切换到数据库仓储。验证接口：

```bash
curl "http://localhost:8080/api/v1/hello?name=alice"
# {"code":200,"data":{"message":"hello, alice"}}

curl "http://localhost:8080/api/v1/hello/history?limit=5"
# {"code":200,"data":[{"message":"hello, alice"}]}
```

因为 `debug: true`，终端还会打印 SQL 日志（带 `request_id`）：

```text
INFO  执行 SQL  module=database event=database.sql request_id=... group=default
       sql=INSERT INTO `hello_greeting` (`message`) VALUES (?)  cost_ms=9  args=["hello, alice"]  affected=1
```

再验证一次持久化：`Ctrl+C` 重启服务，再次请求 `history`，之前写入的记录仍然存在（内存仓储重启后会清空）。

直接查数据库确认：

```bash
docker exec -it gt-mysql mysql -uroot -p123456 demo -e "SELECT * FROM hello_greeting;"
```

## 第 5 步：启用链路追踪

链路追踪有三种状态：关闭（默认）、`local`（内置轻量链路，只写日志）、`otel`（OpenTelemetry + OTLP 导出）。下面先开 `local`，再切到 `otel` 接 Jaeger。

### 5.1 local 模式：零依赖，只写日志

在 `.env` 末尾追加：

```dotenv
TRACE_ENABLED=true
TRACE_MODE=local
```

重新 `make run`，启动日志会出现：

```text
INFO  链路追踪已启用  module=app event=init mode=local service=demo endpoint=
```

发起一个带 W3C `traceparent` 的请求（`token` 用于演示脱敏）：

```bash
curl -s "http://localhost:8080/api/v1/hello?name=alice&token=secret123" \
  -H "traceparent: 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
```

终端日志中会看到：

- 请求日志、业务日志、SQL 日志全部带上同一个 `trace_id=4bf92f35...` 与各自的 `span_id`；
- 一组 `event=trace.span` 的 Span 日志：`GET /api/v1/hello`（server，父 Span 为传入的 `00f067aa0ba902b7`）、`hello.(*Handler).Hello`、`db.insert`；
- 请求参数中的敏感字段已脱敏：`url.query=name=alice&token=%5BREDACTED%5D`。

```text
INFO  链路 Span  module=trace event=trace.span trace_id=4bf92f35... span_id=... name=db.insert kind=client cost_ms=10 parent_span_id=... span_status=ok db.system=mysql db.operation=INSERT db.table=hello_greeting db.rows_affected=1
INFO  链路 Span  module=trace event=trace.span trace_id=4bf92f35... span_id=... name=GET /api/v1/hello kind=server cost_ms=10 span_status=ok http.response.status_code=200 url.query=name=alice&token=%5BREDACTED%5D
```

### 5.2 otel 模式：导出到 Jaeger 查看链路 UI

把 `.env` 改成：

```dotenv
TRACE_ENABLED=true
TRACE_MODE=otel
TRACE_ENDPOINT=http://127.0.0.1:4318
```

**方式 A：本地开发，只拉起 Jaeger**

```bash
make trace-up    # 等价于 docker compose up -d jaeger
make run         # 在另一个终端运行服务
```

**方式 B：一键同时启动 app + Jaeger（容器内运行）**

```bash
make up          # docker compose up -d --build，容器内自动注入 TRACE_MODE=otel、TRACE_ENDPOINT=http://jaeger:4318
```

> [!WARNING]
> `make up` 里运行的是容器内的 app，容器里的 `127.0.0.1` 不是宿主机。要让容器连宿主机上的 MySQL，把 compose 里 `app` 的环境变量设为 `DATABASE_DEFAULT_HOST: host.docker.internal`；或者使用下一节的编排，把 MySQL 也放进 compose。

两种方式都启动后：

1. 请求一次接口：`curl "http://localhost:8080/api/v1/hello?name=alice"`
2. 打开 Jaeger UI：<http://localhost:16686>
3. 右上角 **Service** 选择 `demo`，点击 **Find Traces**；
4. 点开任意一条 Trace，可以看到 `GET /api/v1/hello` → `hello.(*Handler).Hello` → `db.insert` 的 Span 树与耗时。

> [!TIP]
> OTLP 导出是异步批量发送的，请求后稍等 1~2 秒再点 Find Traces；正常停止服务（`Ctrl+C`）时会由 `trace.Shutdown` 刷新缓冲的 Span。

## 第 6 步（可选）：一条 compose 拉起 mysql + app + jaeger

在项目根目录编辑 `docker-compose.yml`，在现有 `app` / `jaeger` 基础上加入 `mysql` 服务，并给 `app` 注入数据库环境变量：

```yaml
services:
  app:
    build: .
    ports:
      - "8080:8080"
    environment:
      APP_PORT: "8080"
      DATABASE_DEFAULT_TYPE: "mysql"
      DATABASE_DEFAULT_HOST: "mysql"
      DATABASE_DEFAULT_PORT: "3306"
      DATABASE_DEFAULT_USER: "root"
      DATABASE_DEFAULT_PASS: "123456"
      DATABASE_DEFAULT_NAME: "demo"
      DATABASE_DEFAULT_DEBUG: "true"
      TRACE_ENABLED: "true"
      TRACE_MODE: "otel"
      TRACE_SERVICENAME: "demo"
      TRACE_ENDPOINT: "http://jaeger:4318"
    depends_on:
      mysql:
        condition: service_healthy
      jaeger:
        condition: service_started

  mysql:
    image: mysql:8.4
    environment:
      MYSQL_ROOT_PASSWORD: "123456"
      MYSQL_DATABASE: "demo"
    ports:
      - "3306:3306"
    volumes:
      # 首次启动时自动执行建表脚本（MYSQL_DATABASE 已创建 demo 库）
      - ./sql/init.sql:/docker-entrypoint-initdb.d/init.sql:ro
      - mysql-data:/var/lib/mysql
    healthcheck:
      test: ["CMD", "mysqladmin", "ping", "-h", "127.0.0.1", "-uroot", "-p123456"]
      interval: 5s
      timeout: 3s
      retries: 20

  jaeger:
    image: jaegertracing/all-in-one:1.62.0
    environment:
      COLLECTOR_OTLP_ENABLED: "true"
    ports:
      - "16686:16686"
      - "4318:4318"

volumes:
  mysql-data:
```

之后一条命令即可全部启动：

```bash
make up
make logs    # 看到 数据库连接成功 / 使用数据库仓储 / 链路追踪已启用 / HTTP 服务启动
curl "http://localhost:8080/api/v1/hello?name=compose"
```

打开 <http://localhost:16686> 选择 Service `demo` 查看链路。

> [!NOTE]
> 若宿主机 `3306` 已被占用（例如前面单独起的 `gt-mysql`），把 `mysql` 服务的端口映射改成 `"3307:3306"` 即可，容器内 `app` 仍通过 `mysql:3306` 访问。

## 一键命令清单

不使用 compose 时的完整本地流程（复制即用）：

```bash
# 1. 创建项目
gt new demo && cd demo

# 2. 启动 MySQL 并建表
docker run -d --name gt-mysql -p 3306:3306 \
  -e MYSQL_ROOT_PASSWORD=123456 -e MYSQL_DATABASE=demo mysql:8.4
docker logs -f gt-mysql   # 等待 ready for connections，Ctrl+C 退出
docker exec -i gt-mysql mysql -uroot -p123456 demo < sql/init.sql

# 3. 配置数据库 + 本地链路（.env 优先级最高）
cat > .env <<'EOF'
APP_PORT=8080
DATABASE_DEFAULT_TYPE=mysql
DATABASE_DEFAULT_HOST=127.0.0.1
DATABASE_DEFAULT_PORT=3306
DATABASE_DEFAULT_USER=root
DATABASE_DEFAULT_PASS=123456
DATABASE_DEFAULT_NAME=demo
DATABASE_DEFAULT_DEBUG=true
TRACE_ENABLED=true
TRACE_MODE=local
EOF

# 4. 启动并验证
make run
curl "http://localhost:8080/api/v1/hello?name=alice"
curl "http://localhost:8080/api/v1/hello/history?limit=5"

# 5. 看 Jaeger 链路（可选）
make trace-up
# 把 .env 的 TRACE_MODE 改为 otel、加 TRACE_ENDPOINT=http://127.0.0.1:4318 后重启 make run
# 打开 http://localhost:16686，Service 选 demo
```

## 清理环境

```bash
make down                 # 停止 compose 中的 app + jaeger（或 mysql）
docker rm -f gt-mysql     # 删除本示例单独启动的 MySQL 容器（数据随之删除）
```

## 常见问题

| 现象 | 原因与处理 |
| --- | --- |
| 启动报 `数据库初始化失败 ... 连接失败` | MySQL 未启动、端口不对或密码错误。先用 `docker logs gt-mysql` 确认就绪，再检查 `DATABASE_DEFAULT_*` / YAML 里的 host、port、user、pass、name |
| 接口返回 `code=500`，日志提示表不存在 | 未执行 `sql/init.sql`；若配置了 `database.default.prefix`，需要同步给表名加前缀 |
| 改了 `.env` 不生效 | `.env` 只在进程启动时读取，改完要重启服务；同时确认当前目录是项目根目录（`config/` 与 `.env` 同级） |
| 日志显示 `未配置数据库，使用内存仓储` | 没读到任何 `database` 配置：检查 `.env` 是否放在项目根目录、变量名是否为 `DATABASE_DEFAULT_*`，或 YAML 的 `database` 段是否已取消注释 |
| Jaeger 里搜不到 `demo` 的链路 | 确认启动日志有 `链路追踪已启用 mode=otel`；确认 `TRACE_ENDPOINT` 在宿主机用 `http://127.0.0.1:4318`、在 compose 容器内用 `http://jaeger:4318`；请求后稍等 1~2 秒再刷新 |
| `make up` 后容器里的 app 连不上 MySQL | 容器内 `127.0.0.1` 指向容器自身，应使用 `host.docker.internal`（宿主机数据库）或 compose 服务名 `mysql` |
