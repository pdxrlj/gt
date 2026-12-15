package database

import (
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/pdxrlj/gt/framework/config"
)

func TestParseLink(t *testing.T) {
	g, err := ParseLink("mysql:root:123456@tcp(127.0.0.1:3306)/app?charset=utf8mb4&loc=Local&parseTime=true")
	if err != nil {
		t.Fatal(err)
	}
	if g.Type != "mysql" || g.User != "root" || g.Pass != "123456" || g.Host != "127.0.0.1" || g.Port != 3306 || g.Name != "app" || g.Protocol != "tcp" {
		t.Fatalf("unexpected group: %+v", g)
	}
	if g.Charset != "utf8mb4" || g.Params != "charset=utf8mb4&loc=Local&parseTime=true" {
		t.Fatalf("charset/params = %q / %q", g.Charset, g.Params)
	}

	// 密码里包含 @ 与 : 也能正确解析。
	g, err = ParseLink("mysql:admin:p@ss:word@tcp(db.local:3307)/shop")
	if err != nil {
		t.Fatal(err)
	}
	if g.User != "admin" || g.Pass != "p@ss:word" || g.Host != "db.local" || g.Port != 3307 || g.Name != "shop" {
		t.Fatalf("password parse: %+v", g)
	}

	// 不带密码的简写。
	g, err = ParseLink("mysql:root@tcp(127.0.0.1:3306)/app")
	if err != nil {
		t.Fatal(err)
	}
	if g.User != "root" || g.Pass != "" {
		t.Fatalf("user only: %+v", g)
	}

	// unix socket：地址整体作为 Host。
	g, err = ParseLink("mysql:root:pass@unix(/tmp/mysql.sock)/app")
	if err != nil {
		t.Fatal(err)
	}
	if g.Protocol != "unix" || g.Host != "/tmp/mysql.sock" || g.Port != 0 {
		t.Fatalf("unix socket: %+v", g)
	}

	// postgres 与省略端口的地址。
	g, err = ParseLink("pgsql:postgres:secret@tcp(db.local)/mydb")
	if err != nil {
		t.Fatal(err)
	}
	if g.Type != "pgsql" || g.Host != "db.local" || g.Port != 0 || g.Name != "mydb" {
		t.Fatalf("pgsql: %+v", g)
	}

	for _, bad := range []string{
		"",
		"mysql",
		"mysql:root:pass",
		"mysql:root:pass@tcp(127.0.0.1:3306)",
		"mysql:root:pass@tcp(127.0.0.1:3306)app",
		"mysql:root:pass@(127.0.0.1:3306)/app",
	} {
		if _, err := ParseLink(bad); err == nil {
			t.Errorf("ParseLink(%q) should fail", bad)
		}
	}
}

func TestResolveMySQLDSN(t *testing.T) {
	r, err := resolveGroup("default", Group{
		Type: "mysql",
		User: "root",
		Pass: "p@ss:word",
		Host: "127.0.0.1",
		Port: 3306,
		Name: "app",
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.driver != "mysql" || r.dollar {
		t.Fatalf("driver = %s, dollar = %v", r.driver, r.dollar)
	}
	cfg, err := mysql.ParseDSN(r.dsn)
	if err != nil {
		t.Fatalf("ParseDSN(%q): %v", r.dsn, err)
	}
	if cfg.User != "root" || cfg.Passwd != "p@ss:word" || cfg.Addr != "127.0.0.1:3306" || cfg.DBName != "app" {
		t.Fatalf("dsn config = %+v", cfg)
	}
	if !cfg.ParseTime || cfg.Loc != time.Local || !strings.Contains(r.dsn, "charset=utf8mb4") {
		t.Fatalf("default params missing: dsn=%q parseTime=%v loc=%v", r.dsn, cfg.ParseTime, cfg.Loc)
	}

	// link 提供参数时以 link 为准，显式字段覆盖 link 中的值。
	r, err = resolveGroup("default", Group{
		Link: "mysql:root:old@tcp(10.0.0.1:3306)/olddb?charset=latin1&parseTime=false&loc=UTC",
		Host: "127.0.0.1",
		Name: "newdb",
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = mysql.ParseDSN(r.dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:3306" || cfg.DBName != "newdb" || cfg.Passwd != "old" {
		t.Fatalf("override failed: %+v", cfg)
	}
	if cfg.ParseTime || cfg.Loc != time.UTC || !strings.Contains(r.dsn, "charset=latin1") {
		t.Fatalf("link params should win defaults: dsn=%q parseTime=%v loc=%v", r.dsn, cfg.ParseTime, cfg.Loc)
	}

	// 缺少库名应报错。
	if _, err := resolveGroup("default", Group{Type: "mysql"}); err == nil {
		t.Fatal("missing name should fail")
	}
}

func TestResolvePostgresDSN(t *testing.T) {
	r, err := resolveGroup("pg", Group{Type: "pgsql", User: "postgres", Pass: "p@ss", Host: "db.local", Port: 5433, Name: "shop", Params: "sslmode=disable"})
	if err != nil {
		t.Fatal(err)
	}
	if r.driver != "pgx" || !r.dollar {
		t.Fatalf("driver = %s, dollar = %v", r.driver, r.dollar)
	}
	u, err := url.Parse(r.dsn)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "postgres" || u.Host != "db.local:5433" || u.Path != "/shop" || u.Query().Get("sslmode") != "disable" {
		t.Fatalf("dsn = %s", r.dsn)
	}
	pass, _ := u.User.Password()
	if u.User.Username() != "postgres" || pass != "p@ss" {
		t.Fatalf("user info = %v", u.User)
	}
	if r.target != "db.local:5433/shop" {
		t.Fatalf("target = %q", r.target)
	}
}

func TestResolveDefaultsAndOverrides(t *testing.T) {
	r, err := resolveGroup("default", Group{Name: "app"})
	if err != nil {
		t.Fatal(err)
	}
	g := r.group
	if g.Type != "mysql" || g.Driver != "mysql" || g.Host != "127.0.0.1" || g.Port != 3306 || g.Protocol != "tcp" || g.Charset != "utf8mb4" {
		t.Fatalf("defaults = %+v", g)
	}
	if g.MaxIdleConnCount != 10 || g.MaxOpenConnCount != 100 || g.MaxConnLifeTime != 30*time.Minute {
		t.Fatalf("pool defaults = %+v", g)
	}

	r, err = resolveGroup("lite", Group{Type: "sqlite", Name: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	if r.driver != "sqlite" || r.dsn != ":memory:" || r.group.MaxOpenConnCount != 1 || r.group.MaxIdleConnCount != 1 {
		t.Fatalf("sqlite resolve = %+v / %+v", r, r.group)
	}

	r, err = resolveGroup("custom", Group{Type: "mysql", Driver: "custom-driver", DSN: "user:pass@tcp(x)/y", Prefix: "t_", MaxOpenConnCount: 5})
	if err != nil {
		t.Fatal(err)
	}
	if r.driver != "custom-driver" || r.dsn != "user:pass@tcp(x)/y" || r.group.Prefix != "t_" || r.group.MaxOpenConnCount != 5 {
		t.Fatalf("custom = %+v", r)
	}

	if _, err := resolveGroup("bad", Group{Type: "oracle"}); err == nil {
		t.Fatal("unsupported type without dsn should fail")
	}
	if _, err := resolveGroup("badprefix", Group{Type: "mysql", Name: "db", Prefix: "t_;drop"}); err == nil {
		t.Fatal("invalid prefix should fail")
	}
	if _, err := resolveGroup("badsqlite", Group{Type: "sqlite"}); err == nil {
		t.Fatal("sqlite without name should fail")
	}
}

// 配置解码：YAML 的 database 段（link 写法 + 拆开写法）与系统环境变量覆盖。
func TestConfigDecodeAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	yaml := `
database:
  default:
    link: "mysql:root:pass@tcp(127.0.0.1:3306)/app?charset=utf8mb4"
  user:
    type: mysql
    host: 10.0.0.2
    port: 3307
    user: root
    pass: pass
    name: user_db
    debug: true
    maxConnLifeTime: 10m
    maxOpenConnCount: 50
`
	path := filepath.Join(dir, "app.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_DEFAULT_HOST", "192.168.1.10")
	t.Setenv("DATABASE_DEFAULT_PASS", "from-os")
	t.Setenv("DATABASE_DEFAULT_MAXCONNLIFETIME", "15m")
	t.Setenv("DATABASE_USER_DEBUG", "false")

	var cfg struct {
		Database Config `config:"database"`
	}
	if err := config.Load(&cfg, config.WithFiles(path), config.WithEnvFiles(filepath.Join(dir, "missing.env"))); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Database) != 2 {
		t.Fatalf("groups = %+v", cfg.Database)
	}
	def := cfg.Database["default"]
	if def.Link == "" || def.Host != "192.168.1.10" || def.Pass != "from-os" || def.MaxConnLifeTime != 15*time.Minute {
		t.Fatalf("default = %+v", def)
	}
	user := cfg.Database["user"]
	if user.Type != "mysql" || user.Host != "10.0.0.2" || user.Port != 3307 || user.Name != "user_db" || user.MaxOpenConnCount != 50 || user.MaxConnLifeTime != 10*time.Minute {
		t.Fatalf("user = %+v", user)
	}
	if user.Debug {
		t.Fatalf("系统环境变量 DATABASE_USER_DEBUG=false 应覆盖 YAML 的 debug=true: %+v", user)
	}
	if !reflect.DeepEqual(sortedKeys(cfg.Database), []string{"default", "user"}) {
		t.Fatalf("group keys = %v", sortedKeys(cfg.Database))
	}

	m, err := New(cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Has("default") || !m.Has("user") || m.Has("missing") {
		t.Fatalf("Has failed: %v", m.Groups())
	}
	if got := m.Groups(); !reflect.DeepEqual(got, []string{"default", "user"}) {
		t.Fatalf("Groups = %v", got)
	}
	// 只解析配置不建连：可以通过 resolvedGroup 检查最终结果。
	if _, err := m.DB("missing"); err == nil {
		t.Fatal("unknown group should fail")
	}
}
