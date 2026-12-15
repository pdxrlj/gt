---
layout: landing
title: "gt"
description: "gt —— 开箱即用的 Go HTTP 项目脚手架与轻量框架"
---

<div class="gt-hero">
  <div class="gt-hero-badge"><span class="dot"></span> Go HTTP 脚手架 &amp; 轻量框架 · v1.2.0</div>
  <h1 class="gt-hero-title">gt</h1>
  <p class="gt-hero-subtitle">一条命令生成结构清晰、可直接上线的 Go HTTP 服务。<br/>分层架构、统一响应与日志、GORM 数据库、可选 OpenTelemetry 链路追踪，全部开箱即用。</p>
  <div class="gt-hero-actions">
    <a class="gt-btn gt-btn-primary" href="docs/getting-started/">快速开始 →</a>
    <a class="gt-btn" href="https://github.com/pdxrlj/gt" target="_blank" rel="noopener">GitHub 仓库</a>
  </div>
  <div class="gt-terminal">
    <div class="gt-terminal-bar"><i></i><i></i><i></i><span>terminal</span></div>
    <pre><code><span class="c">$</span> go install github.com/pdxrlj/gt/cmd/gt@latest
<span class="c">$</span> gt new demo &amp;&amp; cd demo
<span class="c">$</span> make run
<span class="m">→ HTTP 服务启动 addr=:8080</span>
<span class="c">$</span> curl "localhost:8080/api/v1/hello?name=gt"
<span class="g">{"code":200,"data":{"message":"hello, gt"}}</span></code></pre>
  </div>
</div>

<h2 class="gt-section-title">为什么选择 gt</h2>
<p class="gt-section-desc">从项目骨架到日志、数据库、链路追踪，把每个 Go 服务都会重复搭建的部分做成一套约定清晰、可增量升级的底座。</p>

<div class="gt-grid">
  <div class="gt-card"><div class="icon">🧱</div><h3>清晰的分层架构</h3><p>domain / application / infrastructure / interfaces 四层，依赖方向单向收敛，app 层统一组装，业务代码不被框架绑架。</p></div>
  <div class="gt-card"><div class="icon">⚡</div><h3>泛型路由与绑定校验</h3><p>Handler 签名自动完成参数绑定与校验，统一响应信封与业务错误码，未知错误不泄露细节，panic 自动恢复。</p></div>
  <div class="gt-card"><div class="icon">📝</div><h3>结构化日志规范</h3><p>基于 slog 的 module + event 日志约定，自动携带 request_id、caller、trace_id，支持文本 / JSON 两种格式。</p></div>
  <div class="gt-card"><div class="icon">🗄️</div><h3>GORM 内核的数据库层</h3><p>GoFrame 风格的链式 Model、多分组、事务与关联预加载，底层由 GORM 执行；也可以直接使用 GORM 全部能力。</p></div>
  <div class="gt-card"><div class="icon">🔍</div><h3>可选链路追踪</h3><p>内置轻量 local 模式不依赖任何外部组件，也可以切换 OpenTelemetry + Jaeger；HTTP 与数据库自动埋点、敏感字段脱敏。</p></div>
  <div class="gt-card"><div class="icon">🔄</div><h3>可升级的项目模板</h3><p>gt update 只更新未修改过的框架文件并自动备份，业务代码安全；模板与脚手架版本清晰可追踪。</p></div>
</div>

<h2 class="gt-section-title">接下来</h2>
<div class="gt-next">
  <a href="docs/getting-started/"><strong>快速开始 →</strong><span>安装 gt、生成项目并跑起来</span></a>
  <a href="docs/project-structure/"><strong>项目结构 →</strong><span>理解分层职责与一次请求的流转</span></a>
  <a href="docs/http/"><strong>HTTP 框架 →</strong><span>路由、参数绑定、校验与统一响应</span></a>
  <a href="docs/database/"><strong>数据库 →</strong><span>链式 Model、关联预加载与事务</span></a>
  <a href="docs/tracing/"><strong>链路追踪 →</strong><span>local 模式与 Jaeger 统一启动</span></a>
  <a href="docs/tour/"><strong>特性总览 →</strong><span>go run ./examples/tour 一次看全</span></a>
</div>
