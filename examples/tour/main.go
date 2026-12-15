// Command tour 用单个文件演示 gt 框架的全部特性。
//
//	go run ./examples/tour
//
// 覆盖内容：
//   - config：按指定顺序加载 YAML 并深度合并、.env 最高优先级、${VAR:default} 展开、config tag
//   - logx：slog 事件规范、链式 API、值语义 Entry、预设 module 的 Logger、context 字段继承、
//     自动 caller（业务代码 文件:行）
//   - httpx：泛型路由与参数绑定校验、全动词、嵌套路由组、三级中间件、原生路由与健康检查、
//     统一响应构造器、业务错误 BizError、未知错误不泄露、panic 恢复、
//     默认开启的路由表中间件
//   - database：GoFrame 风格 link 解析与多分组配置校验（不实际建连）
//   - server：ServerOptions 超时配置与优雅关闭
//
// 程序启动后会自己发一轮请求做自检，全部通过则以 0 退出。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/pdxrlj/gt/framework/config"
	"github.com/pdxrlj/gt/framework/database"
	"github.com/pdxrlj/gt/framework/httpx"
	"github.com/pdxrlj/gt/framework/logx"
)

// ============================================================================
// 1. 配置：按序加载 + 深度合并 + .env 最高优先级
// ============================================================================

// AppConfig 演示 config tag：字段名与 YAML key 解耦，结构体标签就是 config。
type AppConfig struct {
	App struct {
		Name string `config:"name"`
		Host string `config:"host"`
		Port int    `config:"port"`
	} `config:"app"`
	Log struct {
		Level  string `config:"level"`
		Format string `config:"format"`
	} `config:"log"`
	Feature struct {
		EnableDemo bool `config:"enable_demo"`
	} `config:"feature"`
}

// Addr 用 net.JoinHostPort 拼接监听地址，host 为空时监听所有网卡。
func (c AppConfig) Addr() string {
	return net.JoinHostPort(c.App.Host, strconv.Itoa(c.App.Port))
}

// loadConfig 在临时目录里造出三个配置文件，演示加载顺序与优先级：
//
//	app.base.yaml  →  app.dev.yaml  →  .env
//	  基础默认值        覆盖部分字段      最高优先级，同时覆盖系统环境变量
func loadConfig() (AppConfig, string, error) {
	dir, err := os.MkdirTemp("", "gt-tour-*")
	if err != nil {
		return AppConfig{}, "", err
	}

	// base 提供全量默认值；port 用 ${APP_PORT:8080} 演示环境变量展开与默认值。
	base := `app:
  name: gt-tour
  host: ""
  port: ${APP_PORT:8080}
log:
  level: info
  format: text
feature:
  enable_demo: true
`
	// dev 只写需要覆盖的字段，演示嵌套 map 的深度合并。
	dev := `app:
  port: 9090
log:
  level: debug
`
	// .env 优先级最高：即使系统环境变量里已有 APP_PORT，也会被这里覆盖。
	// key 支持点号与下划线两种写法，LOG.FORMAT 与 LOG_FORMAT 都映射到 log.format。
	env := fmt.Sprintf("APP_PORT=%d\nLOG.FORMAT=json\n", freePort())

	write := func(name, content string) error {
		return os.WriteFile(dir+string(os.PathSeparator)+name, []byte(content), 0o600)
	}
	if err := write("app.base.yaml", base); err != nil {
		return AppConfig{}, dir, err
	}
	if err := write("app.dev.yaml", dev); err != nil {
		return AppConfig{}, dir, err
	}
	if err := write(".env", env); err != nil {
		return AppConfig{}, dir, err
	}

	var cfg AppConfig
	err = config.Load(&cfg,
		// 也可以用 WithDir + WithPrefix + WithSuffix + WithNames 按名称扫描：
		//   WithDir(dir), WithPrefix("app."), WithSuffix(".yaml"), WithNames("base", "dev")
		config.WithFiles(dir+"/app.base.yaml", dir+"/app.dev.yaml"),
		config.WithEnvFiles(dir+"/.env"),
		// 其它开关：WithoutEnv / WithoutEnvAsConfig / WithoutExpandEnv / WithDelimiter
	)
	return cfg, dir, err
}

// freePort 借一个空闲端口，避免示例与本机已有服务冲突。
func freePort() int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 18099
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// ============================================================================
// 2. 日志：事件规范 + 链式 API
// ============================================================================

func demoLogging(ctx context.Context) {
	// 2.1 链式入口 Ctx：逐段拼装。
	logx.Ctx(ctx).
		Module("tour").
		Event(logx.Event("tour.chain")).
		Msg("链式日志").
		Str("order_id", "o-1").
		Int("amount", 42).
		Bool("vip", true).
		Info()

	// 2.2 合并入口 At：一个调用搞定 module/event/msg。
	logx.At(ctx, "tour", logx.Event("tour.at"), "合并入口").
		Float64("latency_ms", 12.5).
		Warn()

	// 2.3 值语义：base 可以安全复用，两条链互不污染。
	base := logx.At(ctx, "tour", logx.Event("tour.immutable"), "值语义")
	base.Str("step", "first").Info()
	base.Str("step", "second").Info()

	// 2.4 收尾方法返回自身，可以先打一条、补充字段后再打一条。
	entry := logx.At(ctx, "tour", logx.Event("tour.terminal"), "收尾可继续链")
	entry.Info()
	entry.Int("retry", 1).Warn()

	// 2.5 Logger 预设 module，之后不用每处重复写。
	lg := logx.For(ctx, "tour")
	lg.Event(logx.Event("tour.logger"), "预设 module").Str("k", "v").Info()
	lg.Error(logx.Event("tour.logger_error"), "带 err 字段", errors.New("something failed"))

	// 2.6 错误统一进 err 字段，不拼进 msg。
	logx.At(ctx, "tour", logx.Event("tour.error"), "落库失败").
		Err(errors.New("duplicate key")).
		Error()

	// 2.7 包级函数：一次性写完。
	logx.Info(ctx, "tour", logx.Event("tour.func"), "包级函数", "user", "u-1")

	// 2.8 context 字段继承：With 写入的字段后续日志自动携带。
	scoped := logx.With(ctx, "tenant", "t-1", "trace", "tr-1")
	logx.At(scoped, "tour", logx.Event("tour.ctx"), "继承上下文字段").Info()

	// 2.9 request_id：EnsureRequestID 保证存在且复用已有值。
	reqCtx, requestID := logx.EnsureRequestID(ctx)
	logx.At(reqCtx, "tour", logx.Event("tour.request_id"), "链路 ID").
		Str(logx.KeyRequestID, requestID).Debug()

	// 2.10 caller：以上每条日志都自动带了 caller 字段（业务代码的 文件:行），
	//      不需要手工传，也不用开 slog 的 AddSource。需要关闭时：
	//      logx.Init(logx.Config{DisableCaller: true}) 或 logx.SetCallerEnabled(false)。
}

// ============================================================================
// 2.5 数据库配置：GoFrame 风格 link 解析 + 配置校验（不实际建连）
// ============================================================================

func demoDatabaseConfig() {
	// link 格式：type:user:pass@protocol(address)/dbname?params
	link := "mysql:root:pass@tcp(127.0.0.1:3306)/tour?charset=utf8mb4&loc=Local&parseTime=true"
	g, err := database.ParseLink(link)
	if err != nil {
		logx.At(context.Background(), "database", logx.Event("tour.database"), "link 解析失败").Err(err).Error()
		return
	}
	// New 只解析并校验配置；DB()/Get() 首次访问时才建连并 Ping。
	manager, err := database.New(database.Config{
		"default": {Link: link, Debug: true},
		"user":    {Type: "mysql", Host: "127.0.0.1", Port: 3306, User: "root", Pass: "pass", Name: "user_db"},
	})
	if err != nil {
		logx.At(context.Background(), "database", logx.Event("tour.database"), "数据库配置校验失败").Err(err).Error()
		return
	}
	logx.At(context.Background(), "database", logx.Event("tour.database"), "数据库配置解析完成").
		Str("type", g.Type).
		Str("host", g.Host).
		Int("port", g.Port).
		Str("name", g.Name).
		Int("groups", len(manager.Groups())).
		Info()
}

// ============================================================================
// 3. 请求与响应模型
// ============================================================================

// ItemRequest 同时演示 param / query / json 三种绑定与自定义校验提示。
//
// 注意：echo 的绑定器只对 GET / DELETE / HEAD 绑定 query 参数，
// PUT / PATCH 需要通过 JSON body 传参，否则 query 会被静默忽略。
type ItemRequest struct {
	ID   int    `param:"id" query:"id" json:"id"`
	Name string `query:"name" json:"name" validate:"required|名称不能为空,max=20|名称最多20个字符"`
	Page int    `query:"page" json:"page" validate:"min=1|页码最小为1"`
}

type CreateItemRequest struct {
	Name string `json:"name" validate:"required|名称不能为空,max=20|名称最多20个字符"`
}

// EmptyRequest 用于不需要参数的路由。
type EmptyRequest struct{}

type ItemResponse struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	RequestID string `json:"request_id"`
}

// ============================================================================
// 4. 业务层：与 HTTP 解耦，可独立测试
// ============================================================================

type itemService struct{}

func (s *itemService) Get(ctx context.Context, id int, name string) (ItemResponse, error) {
	if id <= 0 {
		// 业务错误：对外只暴露业务码与提示。
		return ItemResponse{}, httpx.ErrBadRequest("id 必须为正整数")
	}
	requestID, _ := logx.Value(ctx, logx.KeyRequestID).(string)
	return ItemResponse{ID: id, Name: name, RequestID: requestID}, nil
}

func (s *itemService) Create(ctx context.Context, name string) (ItemResponse, error) {
	if name == "db-error" {
		// Wrap 保留原始错误给日志，对外只返回提示。
		return ItemResponse{}, httpx.Wrap(errors.New("insert failed: duplicate key"), 500, "创建失败")
	}
	requestID, _ := logx.Value(ctx, logx.KeyRequestID).(string)
	return ItemResponse{ID: 1, Name: name, RequestID: requestID}, nil
}

// ============================================================================
// 5. 处理器：统一签名 Handler[T, R]
// ============================================================================

type handler struct {
	svc *itemService
}

func newHandler() *handler { return &handler{svc: &itemService{}} }

// Get 演示 path/query 绑定、ctx.Logger 预设 module 与 OK 构造器。
func (h *handler) Get(ctx *httpx.Context, r ItemRequest) (*httpx.Response[ItemResponse], error) {
	data, err := h.svc.Get(ctx.ReqContext(), r.ID, r.Name)
	if err != nil {
		return nil, err // BizError 直接透传，框架负责转成统一信封
	}
	// ctx.Logger 自动继承 request_id / method / path。
	ctx.Logger("item").Event(logx.Event("item.fetched"), "查询条目").
		Int("id", r.ID).Str("name", r.Name).Info()
	return httpx.OK(data), nil
}

// Create 演示 JSON 绑定、Created 构造器与业务错误。
func (h *handler) Create(ctx *httpx.Context, r CreateItemRequest) (*httpx.Response[ItemResponse], error) {
	if r.Name == "taken" {
		return nil, httpx.ErrConflict("名称已被占用")
	}
	data, err := h.svc.Create(ctx.ReqContext(), r.Name)
	if err != nil {
		return nil, err
	}
	ctx.Log("item", logx.Event("item.created"), "创建条目").Str("name", r.Name).Info()
	return httpx.Created(data), nil
}

func (h *handler) Update(ctx *httpx.Context, r ItemRequest) (*httpx.Response[ItemResponse], error) {
	ctx.Log("item", logx.Event("item.updated"), "全量更新").Int("id", r.ID).Info()
	return httpx.OK(ItemResponse{ID: r.ID, Name: r.Name, RequestID: ctx.RequestID()}), nil
}

// Patch 演示 WithCode：自定义业务状态码。
func (h *handler) Patch(ctx *httpx.Context, r ItemRequest) (*httpx.Response[ItemResponse], error) {
	return httpx.WithCode(http.StatusAccepted, ItemResponse{ID: r.ID, Name: r.Name}), nil
}

func (h *handler) Delete(ctx *httpx.Context, r ItemRequest) (*httpx.Response[map[string]bool], error) {
	ctx.Log("item", logx.Event("item.deleted"), "删除条目").Int("id", r.ID).Info()
	return httpx.OK(map[string]bool{"deleted": true}), nil
}

func (h *handler) Ping(ctx *httpx.Context, _ EmptyRequest) (*httpx.Response[string], error) {
	return httpx.OK("pong"), nil
}

// Any 演示 ANY：同一处理器响应所有动词。
func (h *handler) Any(ctx *httpx.Context, _ EmptyRequest) (*httpx.Response[string], error) {
	return httpx.OK(ctx.Request().Method), nil
}

// FailDemo 演示 Fail 构造器：不抛错，直接返回业务失败信封。
func (h *handler) FailDemo(ctx *httpx.Context, _ EmptyRequest) (*httpx.Response[ItemResponse], error) {
	return httpx.Fail[ItemResponse](http.StatusConflict, "演示 Fail 构造器"), nil
}

// Boom 演示未知错误：对外只有 internal error，原始细节只进日志 err 字段。
func (h *handler) Boom(ctx *httpx.Context, _ EmptyRequest) (*httpx.Response[ItemResponse], error) {
	return nil, errors.New("db: connection refused to 10.0.0.1:5432")
}

// Panic 演示 panic 恢复：框架兜底成 500，堆栈细节不进响应体。
func (h *handler) Panic(ctx *httpx.Context, _ EmptyRequest) (*httpx.Response[ItemResponse], error) {
	panic("演示 panic 恢复")
}

func (h *handler) Secret(ctx *httpx.Context, _ EmptyRequest) (*httpx.Response[string], error) {
	return httpx.OK("secret"), nil
}

// ============================================================================
// 6. 中间件：全局 / 组 / 路由三级 + echo 原生中间件
// ============================================================================

func globalMiddleware(ctx *httpx.Context) error {
	ctx.Set("scope", "global") // echo.Context 的原生能力依然可用
	logx.At(ctx.ReqContext(), "mw", logx.Event("mw.global"), "全局中间件").Debug()
	return nil
}

func groupMiddleware(ctx *httpx.Context) error {
	ctx.Set("scope", ctx.Get("scope").(string)+">group")
	return nil
}

func adminMiddleware(ctx *httpx.Context) error {
	// 中间件返回 BizError 即中断请求，handler 不再执行。
	return httpx.ErrForbidden("无管理员权限")
}

func routeMiddleware(ctx *httpx.Context) error {
	return httpx.ErrUnauthorized("缺少令牌")
}

// nativeEchoMiddleware 演示通过 Echo() 挂 echo 原生中间件（此处只加一个响应头）。
func nativeEchoMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.Response().Header().Set("X-Gt-Tour", "1")
		return next(c)
	}
}

// rawHandler 演示 Raw：完全绕过框架封装，直接用 echo 处理器。
func rawHandler(c echo.Context) error {
	return c.String(http.StatusOK, "raw echo handler")
}

// ============================================================================
// 7. 路由装配
// ============================================================================

func buildRouter() *httpx.Base {
	// New 可接受 Option：WithoutRouteTable() 关闭默认的路由表中间件，
	// WithRouteWriter(w) 指定路由表输出位置（默认 os.Stdout）。
	router := httpx.New()
	h := newHandler()

	// 全局中间件：对之后注册的顶层路由与所有组生效。
	router.Middleware(globalMiddleware)
	// echo 原生中间件：需要框架未封装的能力时用 Echo()。
	router.Echo().Use(nativeEchoMiddleware)

	// 原生路由：健康检查与不需要参数绑定的接口。
	router.Raw(http.MethodGet, "/healthz", httpx.Health)
	router.Raw(http.MethodGet, "/raw", rawHandler)

	router.GROUP("/api/v1", func(g *httpx.BaseRouter) {
		g.Middleware(groupMiddleware) // 组级中间件

		// 全动词泛型路由：请求自动绑定校验，响应自动封装。
		g.GET("/items/:id", h.Get)
		g.POST("/items", h.Create)
		g.PUT("/items/:id", h.Update)
		g.PATCH("/items/:id", h.Patch)
		g.DELETE("/items/:id", h.Delete)
		g.HEAD("/ping", h.Ping)
		g.OPTIONS("/ping", h.Ping)
		g.ANY("/any", h.Any)

		// 响应构造器与错误处理演示。
		g.GET("/fail", h.FailDemo)
		g.GET("/boom", h.Boom)
		g.GET("/panic", h.Panic)

		// 路由级中间件：只作用于这一条路由。
		g.GET("/guarded", h.Secret, routeMiddleware)

		// 嵌套组：自动继承父组的中间件。
		g.GROUP("/admin", func(a *httpx.BaseRouter) {
			a.Middleware(adminMiddleware)
			a.GET("/secret", h.Secret)
		})
	})

	return router
}

// ============================================================================
// 8. 自检：把上面的特性逐个请求一遍
// ============================================================================

type check struct {
	name        string
	method      string
	path        string
	body        string
	wantHTTP    int
	wantCode    int    // 业务码；0 表示不校验
	contains    string // 响应体必须包含
	notContains string // 响应体不得包含（验证不泄露内部细节）
}

func checks() []check {
	return []check{
		{name: "健康检查", method: http.MethodGet, path: "/healthz", wantHTTP: 200, wantCode: 200, contains: `"status":"ok"`},
		{name: "原生路由", method: http.MethodGet, path: "/raw", wantHTTP: 200, contains: "raw echo handler"},
		{name: "path+query 绑定", method: http.MethodGet, path: "/api/v1/items/42?name=gt&page=2", wantHTTP: 200, wantCode: 200, contains: `"name":"gt"`},
		{name: "校验失败", method: http.MethodGet, path: "/api/v1/items/42?page=2", wantHTTP: 200, wantCode: 400, contains: "名称不能为空"},
		{name: "业务错误400", method: http.MethodGet, path: "/api/v1/items/0?name=zero&page=1", wantHTTP: 200, wantCode: 400, contains: "id 必须为正整数"},
		{name: "创建201", method: http.MethodPost, path: "/api/v1/items", body: `{"name":"new"}`, wantHTTP: 200, wantCode: 201, contains: `"name":"new"`},
		{name: "业务冲突409", method: http.MethodPost, path: "/api/v1/items", body: `{"name":"taken"}`, wantHTTP: 200, wantCode: 409, contains: "名称已被占用"},
		{name: "Wrap不泄露", method: http.MethodPost, path: "/api/v1/items", body: `{"name":"db-error"}`, wantHTTP: 200, wantCode: 500, contains: "创建失败", notContains: "duplicate key"},
		{name: "未知错误不泄露", method: http.MethodGet, path: "/api/v1/boom", wantHTTP: 200, wantCode: 500, contains: "internal error", notContains: "10.0.0.1"},
		{name: "panic恢复", method: http.MethodGet, path: "/api/v1/panic", wantHTTP: 200, wantCode: 500, contains: "internal error", notContains: "panic"},
		{name: "Fail构造器", method: http.MethodGet, path: "/api/v1/fail", wantHTTP: 200, wantCode: 409, contains: "演示 Fail 构造器"},
		{name: "路由级中间件", method: http.MethodGet, path: "/api/v1/guarded", wantHTTP: 200, wantCode: 401, contains: "缺少令牌"},
		{name: "组中间件中断", method: http.MethodGet, path: "/api/v1/admin/secret", wantHTTP: 200, wantCode: 403, contains: "无管理员权限"},
		{name: "PUT", method: http.MethodPut, path: "/api/v1/items/7", body: `{"name":"put","page":1}`, wantHTTP: 200, wantCode: 200, contains: `"name":"put"`},
		{name: "PATCH自定义码", method: http.MethodPatch, path: "/api/v1/items/7", body: `{"name":"patch","page":1}`, wantHTTP: 200, wantCode: 202},
		{name: "DELETE", method: http.MethodDelete, path: "/api/v1/items/7?name=del&page=1", wantHTTP: 200, wantCode: 200, contains: `"deleted":true`},
		{name: "HEAD无正文", method: http.MethodHead, path: "/api/v1/ping", wantHTTP: 200},
		{name: "OPTIONS", method: http.MethodOptions, path: "/api/v1/ping", wantHTTP: 200, wantCode: 200},
		{name: "ANY", method: http.MethodGet, path: "/api/v1/any", wantHTTP: 200, wantCode: 200, contains: "GET"},
		{name: "未注册路由404", method: http.MethodGet, path: "/api/v1/nope", wantHTTP: 200, wantCode: 404},
	}
}

func runChecks(base string) int {
	client := &http.Client{Timeout: 5 * time.Second}
	failed := 0

	for _, c := range checks() {
		var body io.Reader
		if c.body != "" {
			body = strings.NewReader(c.body)
		}
		req, err := http.NewRequest(c.method, base+c.path, body)
		if err != nil {
			fmt.Printf("❌ %-16s 构造请求失败: %v\n", c.name, err)
			failed++
			continue
		}
		if c.body != "" {
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		}

		resp, err := client.Do(req)
		if err != nil {
			fmt.Printf("❌ %-16s 请求失败: %v\n", c.name, err)
			failed++
			continue
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		// 统一信封里取业务码；非 JSON 响应（原生路由）退回 HTTP 状态码。
		code := resp.StatusCode
		var env struct {
			Code int `json:"code"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Code != 0 {
			code = env.Code
		}

		problems := make([]string, 0, 4)
		if resp.StatusCode != c.wantHTTP {
			problems = append(problems, fmt.Sprintf("http=%d want %d", resp.StatusCode, c.wantHTTP))
		}
		if c.wantCode != 0 && code != c.wantCode {
			problems = append(problems, fmt.Sprintf("code=%d want %d", code, c.wantCode))
		}
		if c.contains != "" && !strings.Contains(string(raw), c.contains) {
			problems = append(problems, fmt.Sprintf("缺少 %q", c.contains))
		}
		if c.notContains != "" && strings.Contains(string(raw), c.notContains) {
			problems = append(problems, fmt.Sprintf("泄露了 %q", c.notContains))
		}

		mark, detail := "✅", ""
		if len(problems) > 0 {
			mark, detail = "❌", "  ← "+strings.Join(problems, "; ")
			failed++
		}
		fmt.Printf("%s %-16s %-7s %-34s http=%d code=%d %s%s\n",
			mark, c.name, c.method, c.path, resp.StatusCode, code, truncate(string(raw), 60), detail)
	}
	return failed
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", "")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func waitReady(base string, timeout time.Duration) error {
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(base + "/healthz")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("服务未在超时时间内就绪")
}

// ============================================================================
// 9. 入口：初始化 → 装配 → 打印路由表 → 启动 → 自检 → 优雅关闭
// ============================================================================

func main() {
	// 9.1 配置：先加载，再按配置初始化日志。
	cfg, dir, err := loadConfig()
	if err != nil {
		logx.Init(logx.Config{App: "gt-tour"})
		logx.At(context.Background(), "main", logx.EventInit, "配置加载失败").Err(err).Error()
		os.Exit(1)
	}
	defer os.RemoveAll(dir)

	// 9.2 日志：Init = New + SetDefault；也可以只 New 拿到独立 logger。
	logx.Init(logx.Config{
		App:    cfg.App.Name,
		Level:  cfg.Log.Level,
		Format: cfg.Log.Format,
	})
	logx.At(context.Background(), "main", logx.EventInit, "配置加载完成").
		Str("dir", dir).
		Str("addr", cfg.Addr()).
		Int("port_from_env", cfg.App.Port).
		Str("log_format", cfg.Log.Format).
		Bool("enable_demo", cfg.Feature.EnableDemo).
		Info()

	demoLogging(context.Background())
	demoDatabaseConfig()

	// 9.3 路由装配。路由表中间件默认开启：首个请求到达时自动打印一次完整路由表，
	// ADDRESS 列取真实访问地址，之后不再重复输出。
	// 需要完全手动控制时：httpx.New(httpx.WithoutRouteTable()) 再自行 router.PrintRoutes(addr)。
	router := buildRouter()

	// 9.4 服务：ServerOptions 统一管理监听与超时。
	srv := httpx.NewServer(router, httpx.ServerOptions{
		Addr:              cfg.Addr(),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		ShutdownTimeout:   5 * time.Second,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	base := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.App.Port))
	failed := -1
	go func() {
		if err := waitReady(base, 10*time.Second); err != nil {
			logx.At(ctx, "main", logx.EventServerStop, "自检前服务未就绪").Err(err).Error()
			stop()
			return
		}
		fmt.Println("\n=== 特性自检 ===")
		failed = runChecks(base)
		fmt.Printf("=== 自检结束：失败 %d 项 ===\n\n", failed)
		stop() // 触发优雅关闭
	}()

	// 9.5 Start 阻塞直到 ctx 被取消（Ctrl+C 或自检结束），内部完成优雅关闭。
	if err := srv.Start(ctx); err != nil {
		logx.At(ctx, "main", logx.EventServerStop, "服务退出").Err(err).Error()
		os.Exit(1)
	}

	if failed > 0 {
		os.Exit(1)
	}
}
