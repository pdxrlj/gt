package httpx

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/labstack/echo/v4"

	"github.com/pdxrlj/gt_template/framework/logx"
)

// PrintRoutes 以表格打印已注册的全部 HTTP 路由，并记录一条 route.table 事件。
// 默认由路由表中间件在首个请求时自动调用，也可以手工调用。
func (b *Base) PrintRoutes(address string) {
	table, count := b.renderRouteTable(address)
	if b.routeWriter != nil {
		fmt.Fprint(b.routeWriter, table)
	}
	logx.At(context.Background(), logModule, logx.EventRouteTable, "路由表已打印").
		Int("count", count).Str(logx.KeyAddr, address).Info()
}

// renderRouteTable 生成 GoFrame 风格的路由表文本，返回表格与路由条数。
func (b *Base) renderRouteTable(address string) (string, int) {
	routes := b.Routes()
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].Method < routes[j].Method
	})

	headers := []string{"ADDRESS", "METHOD", "ROUTE", "HANDLER", "MIDDLEWARE"}
	rows := make([][]string, 0, len(routes))
	for _, route := range routes {
		// 跳过 echo 为分组自动注册的内部 404 路由。
		if route.Method == echo.RouteNotFound {
			continue
		}
		rows = append(rows, []string{
			address,
			route.Method,
			route.Path,
			route.Name,
			strings.Join(b.RouteMiddlewareNames(route), ", "),
		})
	}

	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = len(header)
	}
	for _, row := range rows {
		for i, cell := range row {
			if len(cell) > widths[i] {
				widths[i] = len(cell)
			}
		}
	}

	var bld strings.Builder
	writeRow := func(cells []string, center bool) {
		bld.WriteByte('|')
		for i, cell := range cells {
			bld.WriteByte(' ')
			bld.WriteString(padCell(cell, widths[i], center))
			bld.WriteString(" |")
		}
		bld.WriteByte('\n')
	}
	writeSeparator := func() {
		bld.WriteByte('|')
		for _, width := range widths {
			bld.WriteString(strings.Repeat("-", width+2))
			bld.WriteByte('|')
		}
		bld.WriteByte('\n')
	}

	writeRow(headers, true)
	writeSeparator()
	for _, row := range rows {
		writeRow(row, false)
		writeSeparator()
	}

	return bld.String(), len(rows)
}

func padCell(s string, width int, center bool) string {
	padding := width - len(s)
	if padding <= 0 {
		return s
	}
	if !center {
		return s + strings.Repeat(" ", padding)
	}
	left := padding / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", padding-left)
}
