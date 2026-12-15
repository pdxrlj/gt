# gt 文档站

基于 [Hugo](https://gohugo.io/) 与 [Hextra](https://github.com/imfing/hextra) 主题（已内嵌在 `themes/hextra`，无需额外下载）构建，通过 GitHub Actions 自动发布到 GitHub Pages：

- 站点地址：<https://pdxrlj.github.io/gt/>
- 部署工作流：`.github/workflows/pages.yml`（push 到 `master` 且改动 `docs/` 时自动触发）

## 本地预览

需要 Hugo 0.146 及以上（标准版即可，不需要 extended）：

```bash
hugo server --source docs --port 1313 --bind 127.0.0.1
# 打开 http://127.0.0.1:1313/gt/
```

## 本地构建

```bash
hugo --source docs --minify --gc -d public
```

产物输出到 `docs/public/`（已加入 `.gitignore`，不提交）。

## 目录说明

```text
docs/
├── hugo.yaml              站点配置（baseURL / 菜单 / 导航栏 / 搜索 / 主题）
├── assets/js/
│   └── flexsearch.bundle.min.js  本地搜索库（不走 CDN，构建时打包输出）
├── content/
│   ├── _index.md          首页（layout: hextra-home，Hero + 特性卡片）
│   └── docs/              文档页面（按 weight 排序）
├── static/                favicon、logo 等静态资源
└── themes/hextra/         内嵌的 Hextra 主题
```

## 新增文档

在 `docs/content/docs/` 下新建 Markdown 文件：

```markdown
---
title: 页面标题
weight: 130
---

正文内容……
```

`weight` 控制左侧菜单顺序（越小越靠前）。Hextra 会自动把 front matter 中的 `title` 渲染为页面大标题，**正文里不需要再写 `# 标题`**。

提示块使用 Markdown Alerts 语法，会渲染为带图标的提示框：

```markdown
> [!NOTE]
> 说明文字
```

站内链接建议使用 `relref`，避免手写路径出错：

```markdown
[链路追踪]({{< relref "/docs/tracing" >}})
```

## 主题与导航配置

- 导航栏菜单、搜索按钮、主题切换按钮都在 `docs/hugo.yaml` 的 `menu.main` 中配置：`params.type: search` 渲染搜索入口，`params.type: theme-toggle` 渲染明暗主题切换，`params.icon: github` 渲染纯图标链接。
- 搜索使用 FlexSearch 本地构建（`params.search.flexsearch.js` 指向 `assets/js/flexsearch.bundle.min.js`），无需外部 CDN，离线也能搜索。
- 首页 Hero、按钮与特性卡片使用 Hextra 短代码：`hextra/hero-badge`、`hextra/hero-headline`、`hextra/hero-subtitle`、`hextra/hero-button`、`hextra/feature-grid`、`hextra/feature-card`。
- 站点 logo 与 favicon 位于 `docs/static/images/logo.svg` 与 `docs/static/favicon.svg`。
