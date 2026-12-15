// Package database 提供 GoFrame gdb 风格的数据库访问层，底层由 GORM 执行：
//
//   - 配置支持多分组（default / user / ...），每个分组可用一行式 link
//     （type:user:pass@protocol(address)/dbname?params）或拆开的字段描述；
//   - Manager 负责按分组管理连接，DB() 首次访问时才真正建连并 Ping；
//   - DB 提供 Exec / Query / GetOne / GetAll / GetValue / GetCount / Transaction；
//   - Model 提供链式查询与写入：Where / WhereIn / Fields / Order / Limit / Page /
//     Data / One / All / Value / Count / Insert / Update / Delete / Scan；
//   - Model 提供关联预加载：HasMany / HasOne / BelongsTo / BelongsToMany，
//     以及按结构体 orm:"with:..." 标签的 With / WithAll / Preload；
//   - db.Gorm() / tx.Gorm() 暴露底层 *gorm.DB，可直接使用 GORM 的 AutoMigrate、
//     关联（HasMany/BelongsTo/Preload）、钩子、软删除等能力；
//   - debug 打开后输出 SQL 日志（走 logx，自动携带 request_id 等上下文字段），
//     dryRun 只打印 SQL 不执行，适合调试与联调；
//   - 原生 SQL 统一使用 ? 占位符，PostgreSQL 会自动转换成 $1、$2 ...。
//
// 驱动与方言：mysql / mariadb、pgsql / postgres、sqlite 由框架内置的 GORM 方言支持
// （sqlite 使用纯 Go 驱动 github.com/glebarez/sqlite，无需 CGO）；MySQL 仍需在入口空白导入
// _ "github.com/go-sql-driver/mysql" 注册 database/sql 驱动。
package database

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultGroup 是默认分组名，对应配置中的 database.default。
const DefaultGroup = "default"

// Config 对应配置文件的 database 段：分组名 -> 连接配置。
//
//	database:
//	  default:
//	    link: "mysql:root:pass@tcp(127.0.0.1:3306)/app?charset=utf8mb4&loc=Local&parseTime=true"
//	  user:
//	    type: mysql
//	    host: 127.0.0.1
//	    port: 3306
//	    user: root
//	    pass: pass
//	    name: user_db
type Config map[string]Group

// Group 是单个数据库分组的配置。
//
// Link 是 GoFrame 风格的一行式连接串，格式：
//
//	type:user:pass@protocol(address)/dbname?params
//
// 例：mysql:root:123456@tcp(127.0.0.1:3306)/app?loc=Local&parseTime=true
//
// Link 与拆开字段同时配置时，非空字段覆盖 Link 中解析出的值；
// 填写 DSN 后直接使用原生 DSN，忽略 Host/Port/User/Pass/Name/Protocol/Params 等拼装字段。
type Group struct {
	Link     string `config:"link"`
	Type     string `config:"type"`   // mysql / mariadb / pgsql / postgres / sqlite（GORM 方言按此推断）
	Driver   string `config:"driver"` // database/sql 驱动名，默认按 Type 推断
	DSN      string `config:"dsn"`    // 原生 DSN，逃生舱
	Host     string `config:"host"`   // 默认 127.0.0.1
	Port     int    `config:"port"`   // mysql 默认 3306，pgsql 默认 5432
	User     string `config:"user"`
	Pass     string `config:"pass"`
	Name     string `config:"name"`     // 库名；sqlite 为文件路径或 :memory:
	Protocol string `config:"protocol"` // tcp / unix，默认 tcp
	Charset  string `config:"charset"`  // mysql 默认 utf8mb4
	Params   string `config:"params"`   // 追加连接参数，形如 "loc=Local&parseTime=true"

	Prefix string `config:"prefix"` // 表名前缀：Model("user") 访问 prefix+"user"，Table() 不受影响
	Debug  bool   `config:"debug"`  // 输出 SQL 日志（Info 级别）
	DryRun bool   `config:"dryRun"` // 只打印 SQL 不执行

	MaxIdleConnCount int           `config:"maxIdleConnCount"` // 默认 10（sqlite 默认 1）
	MaxOpenConnCount int           `config:"maxOpenConnCount"` // 默认 100（sqlite 默认 1）
	MaxConnLifeTime  time.Duration `config:"maxConnLifeTime"`  // 默认 30m
}

// resolvedGroup 是 Group 经过 link 解析、字段覆盖与默认值处理后的最终形态。
type resolvedGroup struct {
	name   string
	group  Group
	driver string // database/sql 驱动名
	dsn    string // 最终 DSN
	target string // 脱敏后的连接目标，用于日志（不含密码）
	dollar bool   // 是否需要把 ? 占位符转成 $n（PostgreSQL）
}

// ParseLink 解析 GoFrame 风格的 link 字符串。
// 也接受不带密码的简写，如 mysql:root@tcp(127.0.0.1:3306)/app。
func ParseLink(link string) (Group, error) {
	link = strings.TrimSpace(link)
	if link == "" {
		return Group{}, errors.New("database: link 不能为空")
	}
	badFormat := func() (Group, error) {
		return Group{}, fmt.Errorf("database: link %q 格式错误，应为 type:user:pass@protocol(address)/dbname?params", link)
	}
	typeName, rest, ok := strings.Cut(link, ":")
	if !ok || strings.TrimSpace(typeName) == "" {
		return badFormat()
	}
	rest = strings.TrimPrefix(rest, "//")
	open := strings.Index(rest, "(")
	if open < 0 {
		return badFormat()
	}
	at := strings.LastIndex(rest[:open], "@")
	if at < 0 {
		return badFormat()
	}
	creds := rest[:at]
	protocol := strings.ToLower(strings.TrimSpace(rest[at+1 : open]))
	if protocol == "" {
		return badFormat()
	}
	tail := rest[open+1:]
	closeIdx := strings.Index(tail, ")")
	if closeIdx < 0 {
		return badFormat()
	}
	addr := tail[:closeIdx]
	after := tail[closeIdx+1:]
	if !strings.HasPrefix(after, "/") {
		return badFormat()
	}
	name, params, _ := strings.Cut(after[1:], "?")
	user, pass := creds, ""
	if u, p, hasPass := strings.Cut(creds, ":"); hasPass {
		user, pass = u, p
	}
	g := Group{
		Link:     link,
		Type:     strings.ToLower(strings.TrimSpace(typeName)),
		User:     user,
		Pass:     pass,
		Protocol: protocol,
		Name:     name,
		Params:   params,
	}
	if g.Protocol == "unix" {
		g.Host = addr
	} else if host, port, err := net.SplitHostPort(addr); err == nil {
		g.Host = host
		g.Port, _ = strconv.Atoi(port)
	} else {
		g.Host = addr
	}
	if g.Params != "" {
		if values, err := url.ParseQuery(g.Params); err == nil {
			g.Charset = values.Get("charset")
		}
	}
	return g, nil
}

// resolveGroup 合并 link、显式字段并补齐默认值，同时生成最终 DSN。
func resolveGroup(name string, cfg Group) (resolvedGroup, error) {
	g := Group{}
	if strings.TrimSpace(cfg.Link) != "" {
		parsed, err := ParseLink(cfg.Link)
		if err != nil {
			return resolvedGroup{}, fmt.Errorf("database: 分组 %s: %w", name, err)
		}
		g = parsed
	}
	// 显式字段覆盖 link 中解析出的值。
	overrideStr(&g.Type, cfg.Type)
	overrideStr(&g.Driver, cfg.Driver)
	overrideStr(&g.DSN, cfg.DSN)
	overrideStr(&g.Host, cfg.Host)
	if cfg.Port != 0 {
		g.Port = cfg.Port
	}
	overrideStr(&g.User, cfg.User)
	overrideStr(&g.Pass, cfg.Pass)
	overrideStr(&g.Name, cfg.Name)
	overrideStr(&g.Protocol, cfg.Protocol)
	overrideStr(&g.Charset, cfg.Charset)
	overrideStr(&g.Params, cfg.Params)
	overrideStr(&g.Prefix, cfg.Prefix)
	g.Debug = g.Debug || cfg.Debug
	g.DryRun = g.DryRun || cfg.DryRun
	if cfg.MaxIdleConnCount > 0 {
		g.MaxIdleConnCount = cfg.MaxIdleConnCount
	}
	if cfg.MaxOpenConnCount > 0 {
		g.MaxOpenConnCount = cfg.MaxOpenConnCount
	}
	if cfg.MaxConnLifeTime > 0 {
		g.MaxConnLifeTime = cfg.MaxConnLifeTime
	}
	g.Link = ""

	g.Type = strings.ToLower(strings.TrimSpace(g.Type))
	g.Protocol = strings.ToLower(strings.TrimSpace(g.Protocol))

	switch g.Type {
	case "":
		// 只填了 driver/dsn 或 host 等字段时默认按 mysql 处理。
		g.Type = "mysql"
		fallthrough
	case "mysql", "mariadb":
		if g.Driver == "" {
			g.Driver = "mysql"
		}
		if g.Protocol == "" {
			g.Protocol = "tcp"
		}
		if g.Host == "" {
			g.Host = "127.0.0.1"
		}
		if g.Port == 0 {
			g.Port = 3306
		}
		if g.Charset == "" {
			g.Charset = "utf8mb4"
		}
	case "pgsql", "postgres", "postgresql":
		if g.Driver == "" {
			g.Driver = "pgx"
		}
		if g.Host == "" {
			g.Host = "127.0.0.1"
		}
		if g.Port == 0 {
			g.Port = 5432
		}
	case "sqlite", "sqlite3":
		if g.Driver == "" {
			g.Driver = g.Type
		}
		if g.MaxIdleConnCount <= 0 {
			g.MaxIdleConnCount = 1
		}
		if g.MaxOpenConnCount <= 0 {
			g.MaxOpenConnCount = 1
		}
	default:
		if g.Driver == "" {
			g.Driver = g.Type
		}
		if g.DSN == "" {
			return resolvedGroup{}, fmt.Errorf("database: 分组 %s 的类型 %q 不支持，请使用 mysql/pgsql/sqlite，或同时提供 driver 与 dsn", name, g.Type)
		}
	}
	if g.MaxIdleConnCount <= 0 {
		g.MaxIdleConnCount = 10
	}
	if g.MaxOpenConnCount <= 0 {
		g.MaxOpenConnCount = 100
	}
	if g.MaxConnLifeTime <= 0 {
		g.MaxConnLifeTime = 30 * time.Minute
	}
	if g.Prefix != "" && !validIdentifier(g.Prefix) {
		return resolvedGroup{}, fmt.Errorf("database: 分组 %s 的表前缀 %q 不是合法标识符", name, g.Prefix)
	}

	dsn, err := buildDSN(g)
	if err != nil {
		return resolvedGroup{}, fmt.Errorf("database: 分组 %s: %w", name, err)
	}
	r := resolvedGroup{
		name:   name,
		group:  g,
		driver: g.Driver,
		dsn:    dsn,
		target: sanitizedTarget(g),
		dollar: g.Driver == "pgx" || strings.Contains(g.Driver, "postgres"),
	}
	return r, nil
}

func overrideStr(dst *string, value string) {
	if strings.TrimSpace(value) != "" {
		*dst = value
	}
}

// buildDSN 按数据库类型拼装驱动可识别的 DSN。
func buildDSN(g Group) (string, error) {
	if g.DSN != "" {
		return g.DSN, nil
	}
	switch g.Type {
	case "mysql", "mariadb":
		if g.Name == "" {
			return "", errors.New("缺少 name（数据库名）")
		}
		values := url.Values{}
		if g.Params != "" {
			parsed, err := url.ParseQuery(strings.TrimPrefix(g.Params, "?"))
			if err != nil {
				return "", fmt.Errorf("params 解析失败: %w", err)
			}
			for key, list := range parsed {
				for _, v := range list {
					values.Add(key, v)
				}
			}
		}
		// 默认参数方便直接扫描 time.Time 与使用本地时区；params 中显式指定时不覆盖。
		if values.Get("charset") == "" {
			values.Set("charset", g.Charset)
		}
		if values.Get("parseTime") == "" {
			values.Set("parseTime", "true")
		}
		if values.Get("loc") == "" {
			values.Set("loc", "Local")
		}
		addr := g.Host
		if g.Protocol != "unix" {
			addr = net.JoinHostPort(g.Host, strconv.Itoa(g.Port))
		}
		creds := ""
		if g.User != "" || g.Pass != "" {
			creds = g.User + ":" + g.Pass
		}
		return fmt.Sprintf("%s@%s(%s)/%s?%s", creds, g.Protocol, addr, g.Name, values.Encode()), nil
	case "pgsql", "postgres", "postgresql":
		u := &url.URL{
			Scheme: "postgres",
			Host:   net.JoinHostPort(g.Host, strconv.Itoa(g.Port)),
			Path:   "/" + g.Name,
		}
		if g.User != "" || g.Pass != "" {
			u.User = url.UserPassword(g.User, g.Pass)
		}
		values := url.Values{}
		if g.Params != "" {
			parsed, err := url.ParseQuery(strings.TrimPrefix(g.Params, "?"))
			if err != nil {
				return "", fmt.Errorf("params 解析失败: %w", err)
			}
			values = parsed
		}
		u.RawQuery = values.Encode()
		return u.String(), nil
	case "sqlite", "sqlite3":
		if g.Name == "" {
			return "", errors.New("缺少 name（sqlite 文件路径或 :memory:）")
		}
		return g.Name, nil
	default:
		return "", fmt.Errorf("类型 %q 需要提供 dsn", g.Type)
	}
}

// sanitizedTarget 生成不含密码的连接目标描述，用于日志与报错。
func sanitizedTarget(g Group) string {
	switch g.Type {
	case "sqlite", "sqlite3":
		if g.Name != "" {
			return g.Name
		}
	case "pgsql", "postgres", "postgresql":
		if g.DSN != "" {
			return g.Driver
		}
		return fmt.Sprintf("%s:%d/%s", g.Host, g.Port, g.Name)
	case "mysql", "mariadb":
		if g.DSN != "" {
			return g.Driver
		}
		return fmt.Sprintf("%s(%s)/%s", g.Protocol, net.JoinHostPort(g.Host, strconv.Itoa(g.Port)), g.Name)
	}
	if g.DSN != "" {
		return g.Driver
	}
	return fmt.Sprintf("%s:%d/%s", g.Host, g.Port, g.Name)
}

// groupNames 返回排序后的分组名，用于报错提示。
func groupNames(groups map[string]resolvedGroup) []string {
	return sortedKeys(groups)
}

var identifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// validIdentifier 判断是否为合法标识符（可带 schema 前缀）。
func validIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for _, part := range strings.Split(name, ".") {
		if !identifierPattern.MatchString(part) {
			return false
		}
	}
	return true
}
