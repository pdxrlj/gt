---
title: "gt"
layout: hextra-home
---

{{< hextra/hero-badge >}}
  <div class="hx:w-2 hx:h-2 hx:rounded-full hx:bg-primary-400"></div>
  <span>Go HTTP 项目脚手架与轻量框架 · v1.2.0</span>
{{< /hextra/hero-badge >}}

<div class="hx:mt-6 hx:mb-6">
{{< hextra/hero-headline >}}
  gt — 开箱即用的 Go HTTP 脚手架
{{< /hextra/hero-headline >}}
</div>

<div class="hx:mb-12">
{{< hextra/hero-subtitle >}}
  一条命令生成结构清晰、可直接上线的 Go 服务。分层架构、泛型路由、结构化日志、GORM 数据库与可选 OpenTelemetry 链路追踪，全部开箱即用。
{{< /hextra/hero-subtitle >}}
</div>

<div class="hx:mb-6">
{{< hextra/hero-button text="快速开始" link="docs/getting-started" >}}
{{< hextra/hero-button text="GitHub" link="https://github.com/pdxrlj/gt" style="margin-left:0.5rem" >}}
</div>

{{< hextra/feature-grid >}}
  {{< hextra/feature-card icon="cube" title="清晰的分层架构" subtitle="domain / application / infrastructure / interfaces 四层，依赖方向单向收敛。" >}}
  {{< hextra/feature-card icon="lightning-bolt" title="泛型路由与校验" subtitle="Handler 自动完成绑定、校验、统一响应与错误码，panic 自动恢复。" >}}
  {{< hextra/feature-card icon="document-text" title="结构化日志" subtitle="基于 slog 的 module + event 规范，自动携带 request_id / caller / trace_id。" >}}
  {{< hextra/feature-card icon="database" title="GORM 内核数据库层" subtitle="GoFrame 风格链式 Model、关联预加载、事务，也可直接用 GORM。" >}}
  {{< hextra/feature-card icon="search-circle" title="可选链路追踪" subtitle="local 零依赖模式或 OpenTelemetry + Jaeger，HTTP 与数据库自动埋点。" >}}
  {{< hextra/feature-card icon="refresh" title="可升级项目模板" subtitle="gt update 只更新未修改的框架文件并自动备份，业务代码安全。" >}}
{{< /hextra/feature-grid >}}

## 快速开始

```bash
go install github.com/pdxrlj/gt/cmd/gt@latest

gt new demo && cd demo
make run

curl "http://localhost:8080/api/v1/hello?name=gt"
# {"code":200,"data":{"message":"hello, gt"}}
```

想了解更多？阅读[快速开始]({{< relref "/docs/getting-started" >}})、[完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}})或[项目结构]({{< relref "/docs/project-structure" >}})。
