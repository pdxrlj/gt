package httpx

import (
	"io"
	"os"

	"github.com/labstack/echo/v4"
)

// defaultRouteWriter 是 New() 默认的路由表输出位置，测试可用 SetDefaultRouteWriter 静音。
var defaultRouteWriter io.Writer = os.Stdout

// SetDefaultRouteWriter 设置后续 New() 的默认路由表输出位置，不影响已创建的 Base。
func SetDefaultRouteWriter(w io.Writer) {
	if w != nil {
		defaultRouteWriter = w
	}
}

// Option 配置 Base 的可选行为。
type Option func(*Base)

// WithoutRouteTable 关闭默认开启的路由表中间件。
// 关闭后如需展示路由表，自行调用 Base.PrintRoutes。
func WithoutRouteTable() Option {
	return func(b *Base) { b.routeTable = false }
}

// WithRouteWriter 指定路由表输出位置，默认 os.Stdout。
func WithRouteWriter(w io.Writer) Option {
	return func(b *Base) {
		if w != nil {
			b.routeWriter = w
		}
	}
}

// EnableRouteTable 事后开启路由表中间件。
// echo 的中间件链在请求时组装，因此 New 之后再注册依然对全部路由生效；
// 但已注册的中间件无法移除，所以关闭只能通过 WithoutRouteTable 在 New 时声明。
func (b *Base) EnableRouteTable() {
	if b.routeTable {
		return
	}
	b.routeTable = true
	b.echo.Use(b.routeTableMiddleware())
}

// RouteTableEnabled 返回路由表中间件是否开启。
func (b *Base) RouteTableEnabled() bool { return b.routeTable }

// routeTableMiddleware 是兜底：若服务启动时未打印路由表（例如直接使用 Base 而非 Server），
// 首个请求到达时打印一次。Server.Start 会先调用 PrintRoutesOnce 占用这一次机会，
// 因此正常启动时路由表在服务就绪阶段输出，请求不会再重复打印。
// 放在 echo 层而不是框架 Middleware，是为了让 Raw 原生路由与 404 也能触发。
func (b *Base) routeTableMiddleware() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			b.PrintRoutesOnce(requestHost(c))
			return next(c)
		}
	}
}

// requestHost 用请求的 Host 作为路由表的 ADDRESS 列，拿到的是真实访问地址。
func requestHost(c echo.Context) string {
	if host := c.Request().Host; host != "" {
		return host
	}
	return "-"
}
