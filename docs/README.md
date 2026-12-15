# gt 文档站

基于 [Hugo](https://gohugo.io/) 与 [hugo-book](https://github.com/alex-shpak/hugo-book) 主题（已内嵌在 `themes/book`，无需额外下载）构建，通过 GitHub Actions 自动发布到 GitHub Pages：

- 站点地址：<https://pdxrlj.github.io/gt/>
- 部署工作流：`.github/workflows/pages.yml`（push 到 `master` 且改动 `docs/` 时自动触发）

## 本地预览

需要 Hugo 0.158 及以上（标准版即可，不需要 extended）：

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
├── hugo.toml              站点配置（baseURL / 菜单 / 高亮）
├── assets/styles/custom.css  自定义样式（首页、卡片、代码块等）
├── content/
│   ├── _index.md          首页（layout: landing）
│   └── docs/              文档页面（按 weight 排序）
├── layouts/               覆盖主题的局部模板（页面标题）
├── static/                favicon 等静态资源
└── themes/book/           内嵌的 hugo-book 主题（精简版）
```

## 新增文档

在 `docs/content/docs/` 下新建 Markdown 文件：

```markdown
---
title: 页面标题
weight: 130
---

# 页面标题

正文内容……
```

`weight` 控制左侧菜单顺序（越小越靠前）；页面首行需要写 `# 标题`（hugo-book 不会自动渲染 front matter 中的 title 为正文标题）。提示块使用 Markdown Alerts 语法：

```markdown
> [!NOTE]
> 说明文字
```
