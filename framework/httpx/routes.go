package httpx

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/labstack/echo/v4"

	"github.com/pdxrlj/gt/framework/logx"
)

// PrintRoutes 以表格打印已注册的全部 HTTP 路由，并记录一条 route.table 事件。
// 每次调用都会输出；如需只打印一次，用 PrintRoutesOnce。
func (b *Base) PrintRoutes(address string) {
	table, count := b.renderRouteTable(address)
	if b.routeWriter != nil {
		fmt.Fprint(b.routeWriter, table)
	}
	logx.At(context.Background(), logModule, logx.EventRouteTable, "路由表已打印").
		Int("count", count).Str(logx.KeyAddr, address).Info()
}

// PrintRoutesOnce 保证路由表只输出一次：服务启动时占用这次机会，
// 后续首个请求的中间件就不会再重复打印。
func (b *Base) PrintRoutesOnce(address string) {
	b.routeOnce.Do(func() { b.PrintRoutes(address) })
}

// renderRouteTable 生成路由表文本，返回表格与路由条数。输出形如：
//
//	ADDRESS :8080
//	┌────────┬─────────────┬───────────┬────────────┐
//	│ METHOD │ ROUTE       │ HANDLER   │ MIDDLEWARE │
//	├────────┼─────────────┼───────────┼────────────┤
//	│ GET    │ /healthz    │ ...Health │            │
//	└────────┴─────────────┴───────────┴────────────┘
//
// 监听地址是所有路由共享的元信息，放在表头上方而不是逐行重复；
// 分隔线只出现在表头下一条，列宽按终端显示宽度计算，
// CJK 全角字符与 ANSI 转义序列都不会破坏对齐。
func (b *Base) renderRouteTable(address string) (string, int) {
	routes := b.Routes()
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].Method < routes[j].Method
	})

	headers := []string{"METHOD", "ROUTE", "HANDLER", "MIDDLEWARE"}
	rows := make([][]string, 0, len(routes))
	for _, route := range routes {
		// 跳过 echo 为分组自动注册的内部 404 路由。
		if route.Method == echo.RouteNotFound {
			continue
		}
		rows = append(rows, []string{
			route.Method,
			route.Path,
			route.Name,
			strings.Join(b.RouteMiddlewareNames(route), ", "),
		})
	}

	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = displayWidth(header)
	}
	for _, row := range rows {
		for i, cell := range row {
			if w := displayWidth(cell); w > widths[i] {
				widths[i] = w
			}
		}
	}

	color := routeTableColor(b.routeWriter)
	paint := func(code, s string) string {
		if !color || code == "" {
			return s
		}
		return code + s + ansiReset
	}

	var bld strings.Builder
	bld.WriteString(paint(ansiCyan, "ADDRESS"))
	bld.WriteString(" ")
	bld.WriteString(address)
	bld.WriteByte('\n')

	writeSep := func(left, mid, right string) {
		bld.WriteString(paint(ansiGray, left))
		for i, width := range widths {
			if i > 0 {
				bld.WriteString(paint(ansiGray, mid))
			}
			bld.WriteString(paint(ansiGray, strings.Repeat("─", width+2)))
		}
		bld.WriteString(paint(ansiGray, right))
		bld.WriteByte('\n')
	}
	writeRow := func(cells []string, paintCell func(i int, s string) string) {
		bld.WriteString(paint(ansiGray, "│"))
		for i, cell := range cells {
			bld.WriteString(" ")
			bld.WriteString(paintCell(i, padCell(cell, widths[i])))
			bld.WriteString(" ")
			bld.WriteString(paint(ansiGray, "│"))
		}
		bld.WriteByte('\n')
	}

	writeSep("┌", "┬", "┐")
	writeRow(headers, func(_ int, s string) string { return paint(ansiCyan, s) })
	writeSep("├", "┼", "┤")
	for _, row := range rows {
		row := row
		writeRow(row, func(i int, s string) string {
			if i == 0 {
				return paint(methodColors[row[0]], s)
			}
			return s
		})
	}
	writeSep("└", "┴", "┘")

	return bld.String(), len(rows)
}

const (
	ansiReset = "\x1b[0m"
	ansiGray  = "\x1b[90m"
	ansiCyan  = "\x1b[36m"
)

// methodColors 给常见 HTTP 动词着色，与 logx 徽章同为基础 ANSI 色。
var methodColors = map[string]string{
	"GET":     "\x1b[32m",
	"POST":    "\x1b[33m",
	"PUT":     "\x1b[34m",
	"PATCH":   "\x1b[35m",
	"DELETE":  "\x1b[31m",
	"HEAD":    "\x1b[36m",
	"OPTIONS": "\x1b[36m",
}

// padCell 在右侧补空格到显示宽度 width。
func padCell(s string, width int) string {
	if pad := width - displayWidth(s); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

// displayWidth 估算字符串的终端显示宽度：ANSI 转义序列计 0，
// CJK 等全角字符计 2，其余计 1。
func displayWidth(s string) int {
	width := 0
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			// 跳过 CSI 序列（ESC [ ... 终结字母）。
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && !isASCIILetter(s[j]) {
					j++
				}
				if j < len(s) {
					j++
				}
				i = j
				continue
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if isWideRune(r) {
			width += 2
		} else {
			width++
		}
		i += size
	}
	return width
}

func isASCIILetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// isWideRune 判断是否为终端里占两列的字符（CJK、全角形式等）。
func isWideRune(r rune) bool {
	switch {
	case r >= 0x1100 && r <= 0x115F, // 韩文字母
		r >= 0x2E80 && r <= 0x303E, // CJK 部首、标点
		r >= 0x3041 && r <= 0x33FF, // 假名、注音、兼容
		r >= 0x3400 && r <= 0x4DBF, // CJK 扩展 A
		r >= 0x4E00 && r <= 0x9FFF, // CJK 基本区
		r >= 0xA000 && r <= 0xA4CF, // 彝文
		r >= 0xAC00 && r <= 0xD7A3, // 韩文音节
		r >= 0xF900 && r <= 0xFAFF, // CJK 兼容表意
		r >= 0xFE30 && r <= 0xFE4F, // CJK 兼容形式
		r >= 0xFF00 && r <= 0xFF60, // 全角形式
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x20000 && r <= 0x3FFFD: // CJK 扩展 B+
		return true
	}
	return false
}

// routeTableColor 决定路由表是否输出 ANSI 色：GT_COLOR=always/never 强制，
// 默认仅当输出是终端时着色，重定向到文件时不写控制码。
func routeTableColor(w io.Writer) bool {
	switch strings.ToLower(os.Getenv("GT_COLOR")) {
	case "always", "true", "1":
		return true
	case "never", "false", "0":
		return false
	}
	return isTerminalWriter(w)
}

// isTerminalWriter 与 logx 的判定保持一致：字符设备视为终端；重定向到普通文件
// 时绝不着色（即使设置了 WT_SESSION 等变量）；管道包装的终端再参考环境变量。
func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeCharDevice != 0 {
		return true
	}
	if info.Mode().IsRegular() {
		return false
	}
	return os.Getenv("WT_SESSION") != "" || os.Getenv("ANSICON") != "" || os.Getenv("ConEmuANSI") == "ON"
}
