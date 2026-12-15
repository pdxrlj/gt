---
title: 文档
layout: book
weight: 1
---

gt 由两部分组成：

- **命令行工具 `gt`**：生成项目（`gt new`）、本地开发（`gt dev`）、增量更新框架（`gt update`）、结构迁移（`gt migrate`）与自升级（`gt upgrade`）。
- **内嵌框架**：随项目一起生成到 `internal/framework/`，包含 HTTP 路由、日志、配置、数据库与链路追踪，不需要额外依赖私有仓库。

按下面的顺序阅读，可以快速掌握从创建项目到上线的完整流程：

1. [快速开始]({{< relref "/docs/getting-started" >}}) —— 安装并跑起第一个项目
2. [命令行]({{< relref "/docs/cli" >}}) —— `gt` 的六个子命令与常用参数
3. [项目结构]({{< relref "/docs/project-structure" >}}) —— 分层职责与一次请求的流转
4. [配置]({{< relref "/docs/configuration" >}}) —— 配置加载顺序、环境变量与 YAML 写法
5. [HTTP 框架]({{< relref "/docs/http" >}}) —— 泛型路由、绑定校验、统一响应与中间件
6. [日志]({{< relref "/docs/logging" >}}) —— module + event 日志规范与链路字段
7. [数据库]({{< relref "/docs/database" >}}) —— 链式 Model、关联预加载、事务与 GORM 直用
8. [链路追踪]({{< relref "/docs/tracing" >}}) —— local / OpenTelemetry 双模式与 Jaeger
9. [升级与迁移]({{< relref "/docs/upgrade" >}}) —— `gt update`、`gt migrate` 与版本策略
10. [部署]({{< relref "/docs/deployment" >}}) —— Docker 镜像与 compose 统一启动
11. [特性总览]({{< relref "/docs/tour" >}}) —— 一个命令验证全部能力
12. [常见问题]({{< relref "/docs/faq" >}}) —— 高频疑问与排查
