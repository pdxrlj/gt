---
title: 文档
weight: 1
---

gt 由两部分组成：

- **命令行工具 `gt`**：生成项目（`gt new`）、本地开发（`gt dev`）、增量更新框架（`gt update`）、结构迁移（`gt migrate`）与自升级（`gt upgrade`）。
- **内嵌框架**：随项目一起生成到 `internal/framework/`，包含 HTTP 路由、日志、配置、数据库与链路追踪，不需要额外依赖私有仓库。

## 入门

1. [快速开始]({{< relref "/docs/getting-started" >}}) —— 五分钟生成并跑起第一个项目（内存仓储，无需数据库）
2. [完整示例：数据库 + 链路追踪]({{< relref "/docs/full-example" >}}) —— 从零接入 MySQL 与链路追踪，完整走通配置、启动、验证与 Jaeger 查看
3. [命令行]({{< relref "/docs/cli" >}}) —— `gt` 的六个子命令与常用参数

## 核心

4. [项目结构]({{< relref "/docs/project-structure" >}}) —— 分层职责与一次请求的流转
5. [配置]({{< relref "/docs/configuration" >}}) —— 配置加载顺序、环境变量与 YAML 写法
6. [HTTP 框架]({{< relref "/docs/http" >}}) —— 泛型路由、绑定校验、统一响应与中间件
7. [日志]({{< relref "/docs/logging" >}}) —— module + event 日志规范与链路字段

## 进阶

8. [数据库]({{< relref "/docs/database" >}}) —— 如何启动数据库并启用、链式 Model、关联预加载、事务与 GORM 直用
9. [链路追踪]({{< relref "/docs/tracing" >}}) —— 如何开启 local / OpenTelemetry 模式、Jaeger 查看与手动埋点
10. [升级与迁移]({{< relref "/docs/upgrade" >}}) —— `gt update`、`gt migrate` 与版本策略

## 运维与参考

11. [部署]({{< relref "/docs/deployment" >}}) —— Docker 镜像与 compose 统一启动
12. [特性总览]({{< relref "/docs/tour" >}}) —— 一个命令验证全部能力
13. [常见问题]({{< relref "/docs/faq" >}}) —— 高频疑问与排查
