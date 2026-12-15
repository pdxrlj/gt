package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	gormsqlite "github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormschema "gorm.io/gorm/schema"

	"github.com/pdxrlj/gt/framework/logx"
)

const logModule = "database"

// ErrDryRun 在 dryRun 模式下由需要真实结果集的方法（Query）返回，SQL 只打印不执行。
// 上层便捷方法（GetOne/GetAll/Model 等）在 dryRun 下返回空结果与 nil 错误。
var ErrDryRun = errors.New("database: dry run，SQL 未执行")

// Option 配置 Manager 的可选行为。
type Option func(*Manager)

// WithPingTimeout 设置首次建连时的 Ping 超时；d <= 0 表示不 Ping。
func WithPingTimeout(d time.Duration) Option {
	return func(m *Manager) { m.pingTimeout = d }
}

// Manager 按分组管理数据库连接，对应 GoFrame 的 gdb 实例集合。
// 首次访问某个分组时才真正建立连接，未使用的分组不会占用连接。
type Manager struct {
	mu          sync.Mutex
	groups      map[string]resolvedGroup
	dbs         map[string]*DB
	pingTimeout time.Duration
}

// New 解析并校验全部分组配置，不会立即建立连接。
func New(cfg Config, opts ...Option) (*Manager, error) {
	m := &Manager{
		groups:      make(map[string]resolvedGroup, len(cfg)),
		dbs:         make(map[string]*DB, len(cfg)),
		pingTimeout: 5 * time.Second,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	for _, name := range sortedKeys(cfg) {
		if strings.TrimSpace(name) == "" {
			return nil, errors.New("database: 分组名不能为空")
		}
		resolved, err := resolveGroup(name, cfg[name])
		if err != nil {
			return nil, err
		}
		m.groups[name] = resolved
	}
	return m, nil
}

// Groups 返回已配置的分组名（排序后）。
func (m *Manager) Groups() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return groupNames(m.groups)
}

// Has 判断是否存在指定分组。
func (m *Manager) Has(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.groups[name]
	return ok
}

// DB 返回指定分组的连接，name 为空时使用 default 分组。
// 首次访问会建立连接并按配置 Ping；连接失败不会缓存，下次调用会重试。
func (m *Manager) DB(name ...string) (*DB, error) {
	group := DefaultGroup
	if len(name) > 0 && strings.TrimSpace(name[0]) != "" {
		group = name[0]
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if db, ok := m.dbs[group]; ok {
		return db, nil
	}
	resolved, ok := m.groups[group]
	if !ok {
		names := groupNames(m.groups)
		if len(names) == 0 {
			return nil, fmt.Errorf("database: 未配置任何数据库分组（尝试访问 %q）", group)
		}
		return nil, fmt.Errorf("database: 分组 %q 未配置（已配置: %s）", group, strings.Join(names, ", "))
	}
	db, err := openDB(resolved)
	if err != nil {
		return nil, err
	}
	if m.pingTimeout > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), m.pingTimeout)
		err = db.Ping(ctx)
		cancel()
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("database: 分组 %s 连接失败（%s）: %w", group, resolved.target, err)
		}
	}
	m.dbs[group] = db
	logx.At(context.Background(), logModule, logx.EventDBConnect, "数据库连接成功").
		Str("group", group).Str("driver", resolved.driver).Str("target", resolved.target).Info()
	return db, nil
}

// Gorm 返回指定分组的底层 *gorm.DB，name 为空时使用 default 分组。
func (m *Manager) Gorm(name ...string) (*gorm.DB, error) {
	db, err := m.DB(name...)
	if err != nil {
		return nil, err
	}
	return db.Gorm(), nil
}

// Ping 依次打开并 Ping 全部已配置分组，适合健康检查使用。
func (m *Manager) Ping(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, name := range m.Groups() {
		db, err := m.DB(name)
		if err != nil {
			return err
		}
		if err := db.Ping(ctx); err != nil {
			return fmt.Errorf("database: 分组 %s Ping 失败: %w", name, err)
		}
	}
	return nil
}

// Close 关闭全部已打开的连接。
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []error
	for name, db := range m.dbs {
		if err := db.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭分组 %s 失败: %w", name, err))
		}
	}
	m.dbs = make(map[string]*DB)
	return errors.Join(errs...)
}

var defaultManager atomic.Pointer[Manager]

// Open 是 New + SetDefault 的便捷写法：创建 Manager 并设为全局默认。
func Open(cfg Config, opts ...Option) (*Manager, error) {
	m, err := New(cfg, opts...)
	if err != nil {
		return nil, err
	}
	SetDefault(m)
	return m, nil
}

// SetDefault 设置全局默认 Manager，传 nil 表示清除。
func SetDefault(m *Manager) { defaultManager.Store(m) }

// Default 返回全局默认 Manager，未设置时为 nil。
func Default() *Manager { return defaultManager.Load() }

// Get 通过全局默认 Manager 获取分组连接（默认 default 分组），对应 GoFrame 的 g.DB()。
func Get(name ...string) (*DB, error) {
	m := Default()
	if m == nil {
		return nil, errors.New("database: 未初始化默认 Manager，请先调用 database.Open 或 database.SetDefault")
	}
	return m.DB(name...)
}

// Close 关闭全局默认 Manager 的全部连接。
func Close() error {
	if m := Default(); m != nil {
		return m.Close()
	}
	return nil
}

// DB 是单个数据库分组的连接句柄，对外保持 GoFrame gdb 风格的链式 API，
// 底层由 GORM 执行；通过 Gorm() 可以直接使用 GORM 的 AutoMigrate、关联、钩子、软删除等能力。
type DB struct {
	group  string
	driver string
	sqldb  *sql.DB
	gormDB *gorm.DB
	prefix string
	debug  bool
	dryRun bool
	dollar bool
}

func openDB(r resolvedGroup) (*DB, error) {
	sqldb, err := sql.Open(r.driver, r.dsn)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "unknown driver") {
			return nil, fmt.Errorf("database: 分组 %s 打开失败: %w（请确认已导入对应驱动，例如 _ \"github.com/go-sql-driver/mysql\"）", r.name, err)
		}
		return nil, fmt.Errorf("database: 分组 %s 打开失败: %w", r.name, err)
	}
	g := r.group
	sqldb.SetMaxIdleConns(g.MaxIdleConnCount)
	sqldb.SetMaxOpenConns(g.MaxOpenConnCount)
	sqldb.SetConnMaxLifetime(g.MaxConnLifeTime)

	dialector, err := buildDialector(r, sqldb)
	if err != nil {
		_ = sqldb.Close()
		return nil, err
	}
	gormDB, err := gorm.Open(dialector, &gorm.Config{
		// 日志由框架统一走 logx（db.Gorm() 的直接调用也会输出 database.sql 事件）。
		Logger: &gormLogger{group: r.name, debug: g.Debug, dryRun: g.DryRun},
		// 表前缀对 db.Gorm() 的模型（AutoMigrate / 关联 / 软删除）同样生效。
		NamingStrategy:         gormschema.NamingStrategy{TablePrefix: g.Prefix},
		SkipDefaultTransaction: true,
		// 建连与 Ping 由 Manager 控制，避免 gorm.Open 立即探测数据库。
		DisableAutomaticPing: true,
		// dryRun 对 db.Gorm() 的直接调用同样生效：只构建 SQL 不执行。
		DryRun: g.DryRun,
	})
	if err != nil {
		_ = sqldb.Close()
		return nil, fmt.Errorf("database: 分组 %s 初始化 GORM 失败: %w", r.name, err)
	}
	// db.Gorm()/tx.Gorm() 直接调用也纳入链路追踪。
	registerGormTracing(gormDB)
	return &DB{
		group:  r.name,
		driver: r.driver,
		sqldb:  sqldb,
		gormDB: gormDB,
		prefix: g.Prefix,
		debug:  g.Debug,
		dryRun: g.DryRun,
		dollar: r.dollar,
	}, nil
}

// buildDialector 按配置选择 GORM 方言，复用已打开的 *sql.DB（连接池配置与 Ping 逻辑保持不变）。
func buildDialector(r resolvedGroup, sqldb *sql.DB) (gorm.Dialector, error) {
	switch r.group.Type {
	case "mysql", "mariadb":
		return mysql.New(mysql.Config{Conn: sqldb, SkipInitializeWithVersion: true}), nil
	case "pgsql", "postgres", "postgresql":
		return postgres.New(postgres.Config{Conn: sqldb}), nil
	case "sqlite", "sqlite3":
		return gormsqlite.Dialector{Conn: sqldb, DriverName: r.driver, DSN: r.dsn}, nil
	}
	driver := strings.ToLower(r.driver)
	switch {
	case strings.Contains(driver, "mysql"):
		return mysql.New(mysql.Config{Conn: sqldb, SkipInitializeWithVersion: true}), nil
	case strings.Contains(driver, "pgx") || strings.Contains(driver, "postgres"):
		return postgres.New(postgres.Config{Conn: sqldb}), nil
	case strings.Contains(driver, "sqlite"):
		return gormsqlite.Dialector{Conn: sqldb, DriverName: r.driver, DSN: r.dsn}, nil
	}
	return nil, fmt.Errorf("database: 分组 %s 的类型 %q（驱动 %q）没有对应的 GORM 方言，请使用 mysql / pgsql / sqlite", r.name, r.group.Type, r.driver)
}

// Group 返回分组名。
func (db *DB) Group() string { return db.group }

// Driver 返回 database/sql 驱动名。
func (db *DB) Driver() string { return db.driver }

// Prefix 返回表名前缀。
func (db *DB) Prefix() string { return db.prefix }

// Std 返回底层 *sql.DB，用于框架未封装的高级用法。
func (db *DB) Std() *sql.DB { return db.sqldb }

// Gorm 返回底层 *gorm.DB，已应用分组表前缀与日志配置。
// 可直接使用 GORM 能力：AutoMigrate、关联（HasMany/BelongsTo/Preload）、钩子、软删除等；
// 建议配合 WithContext(ctx) 使用：
//
//	db.Gorm().WithContext(ctx).AutoMigrate(&User{})
func (db *DB) Gorm() *gorm.DB { return db.gormDB }

// isPostgres 判断当前分组是否使用 PostgreSQL 方言。
func (db *DB) isPostgres() bool {
	return db.gormDB != nil && db.gormDB.Dialector != nil && db.gormDB.Dialector.Name() == "postgres"
}

// Ping 检查连接可用性。
func (db *DB) Ping(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return db.sqldb.PingContext(ctx)
}

// Close 关闭底层连接池。
func (db *DB) Close() error { return db.sqldb.Close() }

// Exec 执行写操作（INSERT/UPDATE/DELETE/DDL），返回 sql.Result。
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.execContext(ctx, query, args...)
}

// Query 执行查询并返回 *sql.Rows，调用方负责关闭；需要简单取值时优先用 GetOne/GetAll。
func (db *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.queryContext(ctx, query, args...)
}

// GetOne 查询单行，没有数据时返回 nil, nil。
func (db *DB) GetOne(ctx context.Context, query string, args ...any) (Record, error) {
	return getOne(ctx, db, query, args...)
}

// GetAll 查询多行。
func (db *DB) GetAll(ctx context.Context, query string, args ...any) (Records, error) {
	return getAll(ctx, db, query, args...)
}

// GetValue 查询单行单列的值，没有数据时返回 nil, nil。
func (db *DB) GetValue(ctx context.Context, query string, args ...any) (any, error) {
	return getValue(ctx, db, query, args...)
}

// GetCount 执行 COUNT 查询并返回整数结果。
func (db *DB) GetCount(ctx context.Context, query string, args ...any) (int, error) {
	return getCount(ctx, db, query, args...)
}

// Model 创建带表前缀的链式模型：Model("user") 访问 prefix+"user"。
func (db *DB) Model(table string) *Model {
	return newModel(db, db, table, true)
}

// Table 创建不带表前缀的链式模型，访问原始表名。
func (db *DB) Table(table string) *Model {
	return newModel(db, db, table, false)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
