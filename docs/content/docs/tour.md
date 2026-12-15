---
title: 特性总览
weight: 110
---

# 特性总览
gt 仓库内置了一个单文件示例 [`examples/tour`](https://github.com/pdxrlj/gt/blob/master/examples/tour/main.go)，在一个进程里演示框架的全部能力，并自动发一轮请求做自检，全部通过以 0 退出。

## 运行

```bash
git clone https://github.com/pdxrlj/gt.git
cd gt
go run ./examples/tour
```

## 覆盖内容

| 模块 | 演示点 |
| --- | --- |
| `config` | 按序加载 YAML 并深度合并、`.env` 最高优先级、`${VAR:default}` 展开、`config` tag 映射、环境变量点号 / 下划线两种写法 |
| `logx` | 事件规范、链式 API、值语义 `Entry`、预设 module 的 `Logger`、context 字段继承、`request_id` 复用、自动 `caller` |
| `httpx` | 泛型路由与参数绑定校验、全动词、嵌套路由组、三级中间件、原生路由与健康检查、统一响应构造器、`BizError`、未知错误不泄露、panic 恢复、默认开启的路由表中间件 |
| `database` | GoFrame 风格 `link` 解析与多分组配置校验（不实际建连） |
| `server` | `ServerOptions` 超时配置与优雅关闭 |

## 输出示例

```text
=== 自检开始 ===
GET    /api/v1/hello                  http=200 code=200  ...
GET    /healthz                       http=200 code=200  ...
...
=== 自检结束：失败 0 项 ===
```

自检会启动一个临时 HTTP 服务（监听随机空闲端口），逐个请求各示例接口并比对 HTTP 状态码、业务码与关键字段，适合在改动框架后快速回归。
