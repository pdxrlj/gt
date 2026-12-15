---
title: 项目结构
weight: 30
---

# 项目结构
gt 生成的项目采用经典的四层结构，依赖方向单向收敛，框架代码全部内嵌在 `internal/framework/` 中，随项目一起版本管理。

## 目录结构

```text
demo/
├── cmd/
│   └── app/
│       └── main.go              入口：监听信号并调用 app.Run
├── internal/
│   ├── app/
│   │   └── app.go               依赖组装与启动编排（唯一知道所有层的地方）
│   ├── config/
│   │   └── config.go            业务配置结构与 Load()
│   ├── domain/
│   │   └── hello/
│   │       ├── entity.go        领域实体
│   │       ├── repository.go    仓储接口
│   │       └── service.go       领域服务（纯业务逻辑）
│   ├── application/
│   │   └── hello/
│   │       └── usecase.go       用例编排：跨领域流程与事务放这里
│   ├── infrastructure/
│   │   └── persistence/hello/
│   │       ├── memory.go        内存仓储（未配置数据库时使用）
│   │       └── database.go      数据库仓储（基于 framework/database）
│   ├── interfaces/
│   │   └── http/
│   │       ├── server.go        路由集中注册
│   │       └── hello/
│   │           ├── dto.go       请求 / 响应 DTO 与 validate 标签
│   │           └── handler.go   HTTP 适配：绑定、调用用例、映射错误
│   └── framework/               gt 框架源码（gt update 管理，勿手工修改）
│       ├── config/              配置加载与合并
│       ├── database/            GORM 内核的数据库层
│       ├── httpx/               泛型 HTTP 路由、响应、中间件
│       ├── logx/                基于 slog 的结构化日志
│       └── trace/               链路追踪（local / OpenTelemetry）
├── config/
│   └── app.base.yaml            默认配置
├── sql/
│   └── init.sql                 示例建表脚本
├── docker-compose.yml           统一启动 app + Jaeger
├── Dockerfile
├── Makefile
├── .env.example
├── .gt-manifest.json            模板清单（gt update 使用）
└── README.md
```

## 分层职责

| 层 | 目录 | 职责 | 允许依赖 |
| --- | --- | --- | --- |
| 接口层 | `interfaces/http` | HTTP 适配：路由、参数绑定、DTO、错误映射 | application、domain、httpx、logx |
| 应用层 | `application` | 用例编排、跨领域流程、事务边界 | domain |
| 领域层 | `domain` | 实体、仓储接口、纯业务逻辑 | 仅标准库 |
| 基础设施层 | `infrastructure` | 仓储的具体实现（内存 / 数据库） | domain、framework/database |
| 组装层 | `app` | 读配置、初始化日志与追踪、选择仓储、注入依赖、启动服务 | 所有层 |

依赖方向：

```text
interfaces ──▶ application ──▶ domain ◀── infrastructure
                                   ▲
                          app 负责把实现注入接口
```

- `domain` 不依赖任何外层，也不依赖 HTTP 与数据库细节，方便单元测试与替换实现。
- `application` 只编排 `domain`，不感知传输协议。
- `interfaces` 只做协议转换，保持轻薄：绑定参数 → 调用用例 → 映射错误 → 返回统一响应。
- `infrastructure` 实现 `domain` 定义的仓储接口；`app` 根据是否配置了 `database` 自动选择内存或数据库实现。

## 一次请求的流转

以 `GET /api/v1/hello?name=gt` 为例：

```text
请求
 │
 ▼
httpx 根中间件（recover / 路由表 / 链路追踪 Span / 请求日志 / request_id）
 │
 ▼
hello.(*Handler).Hello(ctx, HelloRequest)        ← 自动绑定 query 并校验 validate 标签
 │
 ▼
application.UseCase.Greet(ctx, name)             ← 用例编排
 │
 ▼
domain.Service.Greet(ctx, name)                  ← 领域逻辑
 │
 ▼
domain.Repository.Save(ctx, greeting)            ← 接口
 │
 ▼
infrastructure: memory 或 database 实现          ← 落库（自动生成 DB Span）
 │
 ▼
httpx 统一封装响应 {"code":200,"data":{...}} 并写请求完成日志
```

## 新增一个业务模块

以新增 `order` 模块为例：

1. `internal/domain/order`：定义实体、仓储接口与领域服务；
2. `internal/application/order`：编写用例；
3. `internal/infrastructure/persistence/order`：实现仓储（内存或数据库）；
4. `internal/interfaces/http/order`：编写 DTO、Handler 与 `RegisterRoutes(group *httpx.BaseRouter)`；
5. 在 `internal/app/app.go` 中完成组装，在 `internal/interfaces/http/server.go` 中注册路由。

> [!TIP]
> 生成项目中的 `hello` 模块就是完整的参考实现，包含内存 / 数据库两种仓储、参数校验、业务错误映射与单元测试。
