---
title: 部署
weight: 110
---

生成项目自带 `Dockerfile`、`docker-compose.yml` 与对应的 Makefile 目标，开箱即可容器化运行，并可一条命令拉起应用与 Jaeger。

## Docker 镜像

`Dockerfile` 采用多阶段构建，产物是精简的 alpine 镜像：

```dockerfile
FROM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/app

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/app ./app
COPY --from=builder /src/config ./config
EXPOSE 8080
ENTRYPOINT ["./app"]
```

```bash
make docker
# 等价于 docker build -t demo .
```

镜像内已包含 `config/` 目录，运行时可继续通过环境变量覆盖任意配置项（例如 `APP_PORT`、`DATABASE_DEFAULT_HOST`、`TRACE_MODE`）。

## 统一启动：app + Jaeger

模板自带的 `docker-compose.yml` 会同时拉起应用与 Jaeger（OTLP HTTP 接收 + 链路查询 UI）：

```yaml
services:
  app:
    build: .
    ports:
      - "8080:8080"
    environment:
      APP_PORT: "8080"
      TRACE_ENABLED: "true"
      TRACE_MODE: "otel"
      TRACE_SERVICENAME: "demo"
      TRACE_ENDPOINT: "http://jaeger:4318"
    depends_on:
      - jaeger

  jaeger:
    image: jaegertracing/all-in-one:1.62.0
    environment:
      COLLECTOR_OTLP_ENABLED: "true"
    ports:
      - "16686:16686" # Jaeger UI: http://localhost:16686
      - "4318:4318"   # OTLP HTTP 接收端
```

常用命令：

```bash
make up          # docker compose up -d --build（应用以 otel 模式连接 Jaeger）
make logs        # 跟踪 app 日志
make down        # 停止并移除容器
make trace-up    # 只启动 Jaeger（本地 gt dev 时使用）
make trace-down  # 停止 Jaeger
```

启动后访问：

- 业务接口：`http://localhost:8080/api/v1/hello?name=gt`
- Jaeger UI：`http://localhost:16686`（Service 选择项目名）

> [!NOTE]
> 不需要链路追踪时，把 compose 中 `app` 的 `TRACE_ENABLED` 改为 `"false"`，或设置 `TRACE_MODE: "local"` 并使用内置轻量模式，同时可以移除 `jaeger` 服务与 `depends_on`。

## 在 compose 中接入数据库

默认 compose 只包含 `app` 与 `jaeger`。要让容器里的应用连上数据库有两种做法：

- **连宿主机上的 MySQL**：给 `app` 增加 `DATABASE_DEFAULT_*` 环境变量，并把 host 设为 `host.docker.internal`（容器内的 `127.0.0.1` 指向容器自身）；
- **把 MySQL 也放进 compose**：新增 `mysql` 服务（`MYSQL_DATABASE` 自动建库、挂载 `./sql/init.sql` 到 `/docker-entrypoint-initdb.d/` 自动建表），`app` 的 `DATABASE_DEFAULT_HOST` 填服务名 `mysql`，并用 `depends_on` + `healthcheck` 等待数据库就绪。

完整的 compose 片段与逐条命令见 [完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}}#第-6-步可选一条-compose-拉起-mysql--app--jaeger)。

## 生产环境建议

- **日志**：`log.format: json`，配合 `log.level: info`；日志采集按 `request_id`、`trace_id` 关联；
- **链路追踪**：`mode: otel` 并设置 `sampleRatio`（如 0.1~0.3）控制采样量；`endpoint` 指向你的 Collector / Jaeger；敏感字段用 `redactKeys` 追加脱敏；
- **数据库**：生产环境关闭 `debug` 与 `dryRun`，通过 `DATABASE_DEFAULT_*` 环境变量注入连接信息与密码，避免把密码写进 YAML；
- **端口与超时**：通过 `APP_HOST` / `APP_PORT` 控制监听地址；需要更细的超时控制可在 `app.go` 中调整 `httpx.ServerOptions`；
- **健康检查**：`/healthz` 使用原生处理器，直接返回 `{"code":200,"data":{"status":"ok"}}`，可作为容器存活探针；
- **优雅关闭**：入口已监听 `SIGINT` / `SIGTERM`，服务会在 `ShutdownTimeout`（默认 5s）内等待在途请求完成，并刷新链路追踪缓冲。
