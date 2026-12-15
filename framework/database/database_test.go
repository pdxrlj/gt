package database

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pdxrlj/gt/framework/logx"
)

func TestMain(m *testing.M) {
	old := slog.Default()
	logx.SetDefault(logx.New(logx.Config{Output: io.Discard}))
	code := m.Run()
	logx.SetDefault(old)
	os.Exit(code)
}

func newSQLite(t *testing.T, opts ...func(*Group)) *DB {
	t.Helper()
	g := Group{Type: "sqlite", Name: ":memory:"}
	for _, opt := range opts {
		opt(&g)
	}
	m, err := New(Config{DefaultGroup: g})
	if err != nil {
		t.Fatal(err)
	}
	db, err := m.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return db
}

func TestSQLiteCRUDAndModel(t *testing.T) {
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		age INTEGER,
		status INTEGER,
		deleted_at TEXT,
		created_at DATETIME
	)`); err != nil {
		t.Fatal(err)
	}

	id1, err := db.Model("users").Ctx(ctx).
		Data(map[string]any{"name": "alice", "age": 30, "status": 1, "created_at": "2026-01-02 03:04:05"}).
		InsertAndGetID()
	if err != nil {
		t.Fatal(err)
	}
	if id1 != 1 {
		t.Fatalf("id1 = %d", id1)
	}
	id2, err := db.Model("users").Ctx(ctx).
		Data(Record{"name": "bob", "age": 20, "status": 1}).
		InsertAndGetID()
	if err != nil {
		t.Fatal(err)
	}

	// 结构体写入：db 标签优先，字段名自动转 snake_case。
	type userRow struct {
		Name   string `db:"name"`
		Age    int
		Status int
	}
	if _, err := db.Model("users").Ctx(ctx).Data(&userRow{Name: "carol", Age: 25, Status: 0}).Insert(); err != nil {
		t.Fatal(err)
	}

	// 原生 SQL：GetOne/GetAll/GetValue/GetCount。
	rec, err := db.GetOne(ctx, "SELECT name, age, status, created_at FROM users WHERE id = ?", id1)
	if err != nil {
		t.Fatal(err)
	}
	if rec.String("name") != "alice" || rec.Int("age") != 30 || rec.Int64("age") != 30 || !rec.Bool("status") || !rec.Has("age") {
		t.Fatalf("record = %+v", rec)
	}
	if rec.Float64("age") != 30 {
		t.Fatalf("float = %v", rec.Float64("age"))
	}
	if ts := rec.Time("created_at"); ts.Year() != 2026 || ts.Month() != 1 || ts.Day() != 2 {
		t.Fatalf("created_at = %v", ts)
	}
	if rec.IsEmpty() || len(rec.Map()) != 4 {
		t.Fatalf("record meta: empty=%v map=%v", rec.IsEmpty(), rec.Map())
	}
	missing, err := db.GetOne(ctx, "SELECT * FROM users WHERE id = ?", 9999)
	if err != nil || missing != nil {
		t.Fatalf("missing = %v, err = %v", missing, err)
	}
	all, err := db.GetAll(ctx, "SELECT id, name FROM users ORDER BY id")
	if err != nil || len(all) != 3 {
		t.Fatalf("all = %v, err = %v", all, err)
	}
	value, err := db.GetValue(ctx, "SELECT name FROM users WHERE id = ?", id2)
	if err != nil || value != "bob" {
		t.Fatalf("value = %v, err = %v", value, err)
	}
	count, err := db.GetCount(ctx, "SELECT COUNT(*) FROM users")
	if err != nil || count != 3 {
		t.Fatalf("count = %d, err = %v", count, err)
	}

	// Model 查询：Fields / Where / 排序 / 分页。
	records, err := db.Model("users").Ctx(ctx).
		Fields("name, age").
		Where("age >=", 25).
		OrderDesc("age").
		All()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].String("name") != "alice" || records[1].String("name") != "carol" {
		t.Fatalf("records = %+v", records)
	}
	if len(records[0]) != 2 {
		t.Fatalf("Fields 未生效: %+v", records[0])
	}

	// 运算符后缀、LIKE、切片 IN、显式 WhereIn。
	if n, err := db.Model("users").Where("age >", 20).Count(); err != nil || n != 2 {
		t.Fatalf("Where age > 20 count = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").Where("name LIKE ?", "a%").Count(); err != nil || n != 1 {
		t.Fatalf("LIKE count = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").Where("id", []int64{id1, id2}).Count(); err != nil || n != 2 {
		t.Fatalf("slice Where count = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").WhereIn("id", []int64{id1, id2}).Count(); err != nil || n != 2 {
		t.Fatalf("WhereIn count = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").WhereIn("id", []int{}).Count(); err != nil || n != 0 {
		t.Fatalf("empty WhereIn count = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").WhereNotIn("id", []int64{id1}).Count(); err != nil || n != 2 {
		t.Fatalf("WhereNotIn count = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").WhereNull("deleted_at").Count(); err != nil || n != 3 {
		t.Fatalf("WhereNull count = %d, err = %v", n, err)
	}

	// One / Value / 分页 / Table。
	one, err := db.Model("users").Ctx(ctx).Where("id", id2).One()
	if err != nil || one == nil || one.String("name") != "bob" {
		t.Fatalf("one = %v, err = %v", one, err)
	}
	name, err := db.Model("users").Where("id", id1).Value("name")
	if err != nil || name != "alice" {
		t.Fatalf("value = %v, err = %v", name, err)
	}
	page1, err := db.Model("users").OrderAsc("id").Page(1, 2).All()
	if err != nil || len(page1) != 2 {
		t.Fatalf("page1 = %+v, err = %v", page1, err)
	}
	page2, err := db.Model("users").OrderAsc("id").Page(2, 2).All()
	if err != nil || len(page2) != 1 {
		t.Fatalf("page2 = %+v, err = %v", page2, err)
	}
	offsetRow, err := db.Model("users").OrderAsc("id").Limit(1).Offset(1).All()
	if err != nil || len(offsetRow) != 1 || offsetRow[0].String("name") != "bob" {
		t.Fatalf("offset = %+v, err = %v", offsetRow, err)
	}
	onlyOffset, err := db.Model("users").OrderAsc("id").Offset(2).All()
	if err != nil || len(onlyOffset) != 1 || onlyOffset[0].String("name") != "carol" {
		t.Fatalf("only offset = %+v, err = %v", onlyOffset, err)
	}
	if n, err := db.Table("users").Count(); err != nil || n != 3 {
		t.Fatalf("Table count = %d, err = %v", n, err)
	}

	// Update / Delete 及安全校验。
	if _, err := db.Model("users").Where("id", id2).Data(map[string]any{"age": 21, "deleted_at": "2026-02-01"}).Update(); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Model("users").WhereNotNull("deleted_at").Count(); err != nil || n != 1 {
		t.Fatalf("WhereNotNull count = %d, err = %v", n, err)
	}
	if _, err := db.Model("users").Update(); err == nil {
		t.Fatal("Update without Data should fail")
	}
	if _, err := db.Model("users").Data(map[string]any{"age": 1}).Update(); err == nil {
		t.Fatal("Update without Where should fail")
	}
	if _, err := db.Model("users").Delete(); err == nil {
		t.Fatal("Delete without Where should fail")
	}
	if _, err := db.Model("users").Where("id", id2).Delete(); err != nil {
		t.Fatal(err)
	}
	if n, err := db.Model("users").Count(); err != nil || n != 2 {
		t.Fatalf("count after delete = %d, err = %v", n, err)
	}

	// 常见错误：非法标识符、空数据、缺少 Data。
	if _, err := db.Model("users").Where("id; DROP TABLE users", 1).All(); err == nil {
		t.Fatal("invalid where column should fail")
	}
	if _, err := db.Model("users").WhereIn("id", 1).All(); err == nil {
		t.Fatal("WhereIn with non-slice should fail")
	}
	if _, err := db.Model("users").Fields("id; drop").All(); err == nil {
		t.Fatal("invalid field should fail")
	}
	if _, err := db.Model("users").OrderDesc("id desc; drop").All(); err == nil {
		t.Fatal("invalid order column should fail")
	}
	if _, err := db.Model("users").Limit(-1).All(); err == nil {
		t.Fatal("negative limit should fail")
	}
	if _, err := db.Model("users").Page(1, 0).All(); err == nil {
		t.Fatal("zero page size should fail")
	}
	if _, err := db.Model("bad table").All(); err == nil {
		t.Fatal("invalid table should fail")
	}
	if _, err := db.Model("users").Insert(); err == nil {
		t.Fatal("Insert without Data should fail")
	}
	if _, err := db.Model("users").Data(map[string]any{}).Insert(); err == nil {
		t.Fatal("empty Data should fail")
	}
	if _, err := db.Model("users").Data(map[string]any{"bad col": 1}).Insert(); err == nil {
		t.Fatal("invalid data column should fail")
	}
	if _, err := db.Model("users").Data(123).Insert(); err == nil {
		t.Fatal("unsupported Data type should fail")
	}
}

func TestModelPrefix(t *testing.T) {
	db := newSQLite(t, func(g *Group) { g.Prefix = "app_" })
	ctx := context.Background()
	if _, err := db.Exec(ctx, "CREATE TABLE app_users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Model("users").Ctx(ctx).Data(map[string]any{"name": "prefixed"}).Insert(); err != nil {
		t.Fatal(err)
	}
	rec, err := db.Model("users").Where("name", "prefixed").One()
	if err != nil || rec == nil {
		t.Fatalf("rec = %v, err = %v", rec, err)
	}
	// Table 不受前缀影响。
	if _, err := db.Table("app_users").Where("id", 1).One(); err != nil {
		t.Fatal(err)
	}
	if db.Prefix() != "app_" || db.Group() != "default" || db.Driver() != "sqlite" {
		t.Fatalf("meta: prefix=%q group=%q driver=%q", db.Prefix(), db.Group(), db.Driver())
	}
}

type ProfileBase struct {
	ID int64 `db:"id"`
}

type profileRow struct {
	ProfileBase
	UserName  string `db:"user_name"`
	Age       int
	Score     float64
	Active    bool
	Note      *string
	CreatedAt time.Time `db:"created_at"`
	Missing   string
}

type profilePlain struct {
	Note string `db:"note"`
	Age  int
}

func TestModelScan(t *testing.T) {
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE profiles (
		id INTEGER PRIMARY KEY,
		user_name TEXT,
		age INTEGER,
		score REAL,
		active INTEGER,
		note TEXT,
		created_at DATETIME
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Model("profiles").Ctx(ctx).Data(map[string]any{
		"id": 1, "user_name": "alice", "age": 30, "score": 9.5, "active": 1, "note": "hi", "created_at": "2026-01-02 03:04:05",
	}).Insert(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Model("profiles").Ctx(ctx).Data(map[string]any{
		"id": 2, "user_name": "bob", "age": 20, "score": 7.25, "active": 0, "note": nil,
	}).Insert(); err != nil {
		t.Fatal(err)
	}

	var rows []profileRow
	if err := db.Model("profiles").Ctx(ctx).OrderAsc("id").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	first := rows[0]
	if first.ID != 1 || first.UserName != "alice" || first.Age != 30 || first.Score != 9.5 || !first.Active || first.Note == nil || *first.Note != "hi" {
		t.Fatalf("first = %+v", first)
	}
	if first.CreatedAt.Year() != 2026 || first.Missing != "" {
		t.Fatalf("first time/missing = %+v", first)
	}
	second := rows[1]
	if second.ID != 2 || second.UserName != "bob" || second.Age != 20 || second.Score != 7.25 || second.Active || second.Note != nil {
		t.Fatalf("second = %+v", second)
	}

	var ptrs []*profileRow
	if err := db.Model("profiles").Ctx(ctx).Where("id", 1).Scan(&ptrs); err != nil {
		t.Fatal(err)
	}
	if len(ptrs) != 1 || ptrs[0].UserName != "alice" {
		t.Fatalf("ptrs = %+v", ptrs)
	}

	var single profileRow
	if err := db.Model("profiles").Ctx(ctx).Where("id", 2).Scan(&single); err != nil {
		t.Fatal(err)
	}
	if single.UserName != "bob" || single.Note != nil {
		t.Fatalf("single = %+v", single)
	}
	// 没有数据时结构体保持零值、不报错。
	var none profileRow
	if err := db.Model("profiles").Ctx(ctx).Where("id", 99).Scan(&none); err != nil {
		t.Fatal(err)
	}
	if none.ID != 0 {
		t.Fatalf("none = %+v", none)
	}
	// NULL 扫描到非指针字段时保留零值。
	var plain profilePlain
	if err := db.Model("profiles").Ctx(ctx).Where("id", 2).Scan(&plain); err != nil {
		t.Fatal(err)
	}
	if plain.Note != "" || plain.Age != 20 {
		t.Fatalf("plain = %+v", plain)
	}

	if err := db.Model("profiles").Scan(profileRow{}); err == nil {
		t.Fatal("non-pointer Scan should fail")
	}
	var bad *int
	if err := db.Model("profiles").Scan(&bad); err == nil {
		t.Fatal("unsupported Scan dest should fail")
	}
	var badSlice []int
	if err := db.Model("profiles").Scan(&badSlice); err == nil {
		t.Fatal("non-struct slice Scan should fail")
	}
}

func TestTransaction(t *testing.T) {
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, "CREATE TABLE accounts (id INTEGER PRIMARY KEY, balance INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO accounts (id, balance) VALUES (?, ?)", 1, 100); err != nil {
		t.Fatal(err)
	}

	// 提交：事务内读写都能看到自己的改动。
	err := db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		if _, err := tx.Model("accounts").Ctx(ctx).Where("id", 1).Data(map[string]any{"balance": 90}).Update(); err != nil {
			return err
		}
		balance, err := tx.GetValue(ctx, "SELECT balance FROM accounts WHERE id = ?", 1)
		if err != nil {
			return err
		}
		if toInt64(balance) != 90 {
			t.Fatalf("tx balance = %v", balance)
		}
		if n, err := tx.GetCount(ctx, "SELECT COUNT(*) FROM accounts"); err != nil || n != 1 {
			t.Fatalf("tx count = %d, err = %v", n, err)
		}
		recs, err := tx.GetAll(ctx, "SELECT id, balance FROM accounts")
		if err != nil || len(recs) != 1 {
			t.Fatalf("tx all = %v, err = %v", recs, err)
		}
		rows, err := tx.Query(ctx, "SELECT balance FROM accounts WHERE id = ?", 1)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatal("tx query no rows")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := db.GetValue(ctx, "SELECT balance FROM accounts WHERE id = ?", 1); toInt64(v) != 90 {
		t.Fatalf("balance after commit = %v", v)
	}

	// 回滚：返回错误时不保留改动。
	boom := errors.New("boom")
	err = db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE accounts SET balance = ? WHERE id = ?", 0, 1); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if v, _ := db.GetValue(ctx, "SELECT balance FROM accounts WHERE id = ?", 1); toInt64(v) != 90 {
		t.Fatalf("balance after rollback = %v", v)
	}

	// panic：回滚后继续抛出。
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("panic should propagate")
			}
		}()
		_ = db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
			if _, err := tx.Exec(ctx, "UPDATE accounts SET balance = ? WHERE id = ?", 1, 1); err != nil {
				return err
			}
			panic("tx panic")
		})
	}()
	if v, _ := db.GetValue(ctx, "SELECT balance FROM accounts WHERE id = ?", 1); toInt64(v) != 90 {
		t.Fatalf("balance after panic = %v", v)
	}

	if err := db.Transaction(ctx, nil); err == nil {
		t.Fatal("nil callback should fail")
	}
}

func TestDryRun(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	logx.SetDefault(logx.New(logx.Config{Output: &buf, Format: "json", DisableCaller: true}))
	t.Cleanup(func() { logx.SetDefault(old) })

	db := newSQLite(t, func(g *Group) { g.DryRun = true })
	ctx := context.Background()
	if _, err := db.Model("users").Ctx(ctx).Data(map[string]any{"name": "gt"}).Insert(); err != nil {
		t.Fatal(err)
	}
	if rec, err := db.Model("users").Ctx(ctx).Where("id", 1).One(); err != nil || rec != nil {
		t.Fatalf("dry run one = %v, err = %v", rec, err)
	}
	if recs, err := db.Model("users").Ctx(ctx).All(); err != nil || len(recs) != 0 {
		t.Fatalf("dry run all = %v, err = %v", recs, err)
	}
	if v, err := db.Model("users").Ctx(ctx).Value("name"); err != nil || v != nil {
		t.Fatalf("dry run value = %v, err = %v", v, err)
	}
	if n, err := db.Model("users").Ctx(ctx).Count(); err != nil || n != 0 {
		t.Fatalf("dry run count = %d, err = %v", n, err)
	}
	if rows, err := db.Query(ctx, "SELECT 1"); !errors.Is(err, ErrDryRun) || rows != nil {
		t.Fatalf("dry run query = %v, err = %v", rows, err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Model("users").Ctx(ctx).Data(map[string]any{"name": "tx"}).Insert()
		return err
	}); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	for _, want := range []string{"INSERT INTO `users` (`name`) VALUES (?)", `"dry_run":true`, "database.sql", "DELETE FROM users", "BEGIN", "COMMIT"} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run log missing %q:\n%s", want, out)
		}
	}
}

func TestDebugSQLLog(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	logx.SetDefault(logx.New(logx.Config{Output: &buf, Format: "json", DisableCaller: true}))
	t.Cleanup(func() { logx.SetDefault(old) })

	db := newSQLite(t, func(g *Group) { g.Debug = true })
	ctx := context.Background()
	if _, err := db.Exec(ctx, "CREATE TABLE logs (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)"); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if _, err := db.Model("logs").Ctx(ctx).Data(map[string]any{"name": "gt"}).Insert(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`"event":"database.sql"`, `"group":"default"`, "\"sql\":\"INSERT INTO `logs` (`name`) VALUES (?)\"", `"args":"[gt]"`, `"affected":1`} {
		if !strings.Contains(out, want) {
			t.Errorf("debug log missing %q:\n%s", want, out)
		}
	}

	buf.Reset()
	if _, err := db.GetAll(ctx, "SELECT * FROM no_such_table"); err == nil {
		t.Fatal("query missing table should fail")
	}
	out = buf.String()
	if !strings.Contains(out, "SQL 执行失败") || !strings.Contains(out, `"event":"database.sql"`) || !strings.Contains(out, `"err":`) || !strings.Contains(out, `"level":"ERROR"`) {
		t.Errorf("error log unexpected:\n%s", out)
	}

	// 事务日志。
	buf.Reset()
	if err := db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.Model("logs").Ctx(ctx).Data(map[string]any{"name": "tx"}).Insert()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	out = buf.String()
	if !strings.Contains(out, `"event":"database.transaction"`) || !strings.Contains(out, `"action":"COMMIT"`) {
		t.Errorf("tx log unexpected:\n%s", out)
	}
}

func TestUnknownDriverError(t *testing.T) {
	m, err := New(Config{DefaultGroup: {Type: "unknowndb", Driver: "nope", DSN: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.DB(); err == nil || !strings.Contains(err.Error(), "unknown driver") || !strings.Contains(err.Error(), "go-sql-driver/mysql") {
		t.Fatalf("err = %v", err)
	}
	empty, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := empty.DB(); err == nil || !strings.Contains(err.Error(), "未配置任何数据库分组") {
		t.Fatalf("empty manager err = %v", err)
	}
}

func TestGlobalDefaultManager(t *testing.T) {
	prev := Default()
	t.Cleanup(func() { SetDefault(prev) })
	SetDefault(nil)
	if _, err := Get(); err == nil {
		t.Fatal("Get without default manager should fail")
	}

	m, err := Open(Config{DefaultGroup: {Type: "sqlite", Name: ":memory:"}})
	if err != nil {
		t.Fatal(err)
	}
	db, err := Get()
	if err != nil || db.Group() != DefaultGroup {
		t.Fatalf("Get = %v, err = %v", db, err)
	}
	if err := Close(); err != nil {
		t.Fatal(err)
	}
	if len(m.Groups()) != 1 {
		t.Fatalf("groups = %v", m.Groups())
	}
}

func TestRebindDollar(t *testing.T) {
	cases := []struct{ in, want string }{
		{"SELECT * FROM t WHERE a = ? AND b = ?", "SELECT * FROM t WHERE a = $1 AND b = $2"},
		{"SELECT * FROM t WHERE name = '?' AND id = ?", "SELECT * FROM t WHERE name = '?' AND id = $1"},
		{"SELECT * FROM t WHERE name = 'it''s ?' AND id = ?", "SELECT * FROM t WHERE name = 'it''s ?' AND id = $1"},
		{`SELECT "col?" FROM t WHERE id = ?`, `SELECT "col?" FROM t WHERE id = $1`},
		{"SELECT * FROM t WHERE id = ? -- ?", "SELECT * FROM t WHERE id = $1 -- ?"},
		{"SELECT 1", "SELECT 1"},
	}
	for _, c := range cases {
		if got := rebindDollar(c.in); got != c.want {
			t.Errorf("rebindDollar(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// 只有 PostgreSQL 驱动才转换占位符。
	r, err := resolveGroup("default", Group{Type: "pgsql", Name: "db"})
	if err != nil {
		t.Fatal(err)
	}
	pg := &DB{dollar: r.dollar}
	if got := pg.rebindQuery("SELECT ?"); got != "SELECT $1" {
		t.Fatalf("pg rebind = %q", got)
	}
	my := &DB{dollar: false}
	if got := my.rebindQuery("SELECT ?"); got != "SELECT ?" {
		t.Fatalf("mysql rebind = %q", got)
	}
}

func TestRecordGetters(t *testing.T) {
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.Local)
	r := Record{
		"str": "12",
		"raw": []byte("hi"),
		"nil": nil,
		"int": int64(7),
		"f":   3.5,
		"b":   int64(1),
		"t":   "2026-01-02 03:04:05",
		"tt":  now,
	}
	if r.String("raw") != "hi" || r.String("nil") != "" || r.String("missing") != "" {
		t.Fatalf("String = %q/%q/%q", r.String("raw"), r.String("nil"), r.String("missing"))
	}
	if r.Int("str") != 12 || r.Int64("int") != 7 || r.Float64("f") != 3.5 || !r.Bool("b") || r.Bool("nil") {
		t.Fatalf("getters failed: %+v", r)
	}
	if !r.Time("t").Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)) || !r.Time("tt").Equal(now) || !r.Time("nil").IsZero() {
		t.Fatalf("Time failed: %v / %v", r.Time("t"), r.Time("tt"))
	}
	if r.Value("int") != int64(7) || !r.Has("str") || r.Has("nope") || r.IsEmpty() {
		t.Fatalf("meta failed")
	}
	copied := r.Map()
	copied["str"] = "changed"
	if r.String("str") != "12" {
		t.Fatal("Map 应返回浅拷贝")
	}
	if (Record{}).IsEmpty() != true {
		t.Fatal("empty record")
	}
}

func TestModelDataReuseAndQualifiedColumns(t *testing.T) {
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	// GORM Create(map) 会把自增主键写回 map（@id），框架内部必须传副本，
	// 保证调用方的 map 与 Model.data 不被污染，可以重复 Insert。
	data := map[string]any{"name": "alice"}
	m := db.Model("users").Ctx(ctx).Data(data)
	if _, err := m.Insert(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Insert(); err != nil {
		t.Fatalf("同一 Model 重复 Insert 失败: %v", err)
	}
	if len(data) != 1 || data["name"] != "alice" {
		t.Fatalf("调用方 data 被污染: %v", data)
	}
	if _, err := db.Model("users").Ctx(ctx).Data(data).Insert(); err != nil {
		t.Fatalf("复用 data map Insert 失败: %v", err)
	}

	// 带表名限定的列：Value 与 Count 都要正常工作。
	value, err := db.Model("users").Where("id", 1).Value("users.name")
	if err != nil || value != "alice" {
		t.Fatalf("Value(users.name) = %v, err = %v", value, err)
	}
	if n, err := db.Model("users").Count("users.id"); err != nil || n != 3 {
		t.Fatalf("Count(users.id) = %d, err = %v", n, err)
	}
	if n, err := db.Model("users").Count("name"); err != nil || n != 3 {
		t.Fatalf("Count(name) = %d, err = %v", n, err)
	}
}

func TestInsertAndGetIDReturning(t *testing.T) {
	// 1) SQLite 也支持 RETURNING，直接调用 returning 辅助方法验证主键回填逻辑。
	db := newSQLite(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE TABLE uid_items (uid INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if id, err := db.Model("items").Ctx(ctx).Data(map[string]any{"name": "a"}).insertAndGetIDReturning(); err != nil || id != 1 {
		t.Fatalf("returning id = %d, err = %v", id, err)
	}
	if id, err := db.Model("items").Ctx(ctx).Data(map[string]any{"name": "b"}).insertAndGetIDReturning(); err != nil || id != 2 {
		t.Fatalf("returning id2 = %d, err = %v", id, err)
	}
	if uid, err := db.Model("uid_items").Ctx(ctx).PrimaryKey("uid").Data(map[string]any{"name": "c"}).insertAndGetIDReturning(); err != nil || uid != 1 {
		t.Fatalf("returning custom pk = %d, err = %v", uid, err)
	}
	if _, err := db.Model("items").Ctx(ctx).PrimaryKey("bad pk").Data(map[string]any{"name": "x"}).InsertAndGetID(); err == nil {
		t.Fatal("非法主键列应报错")
	}

	// 2) PostgreSQL（dryRun，不实际建连）：InsertAndGetID 使用 RETURNING 取回主键。
	var buf bytes.Buffer
	old := slog.Default()
	logx.SetDefault(logx.New(logx.Config{Output: &buf, Format: "json", DisableCaller: true}))
	t.Cleanup(func() { logx.SetDefault(old) })

	m, err := New(Config{DefaultGroup: {
		Type: "pgsql", Host: "127.0.0.1", Port: 5432, User: "postgres", Name: "app", DryRun: true,
	}}, WithPingTimeout(0))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	pg, err := m.DB()
	if err != nil {
		t.Fatal(err)
	}
	if !pg.isPostgres() {
		t.Fatalf("dialect = %s, 期望 postgres", pg.Gorm().Dialector.Name())
	}
	if _, err := pg.Model("users").Data(map[string]any{"name": "alice"}).InsertAndGetID(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`INSERT INTO \"users\"`, `RETURNING \"id\"`, `"dry_run":true`} {
		if !strings.Contains(out, want) {
			t.Fatalf("postgres returning log missing %q:/n%s", want, out)
		}
	}
	buf.Reset()
	if _, err := pg.Model("users").PrimaryKey("uid").Data(map[string]any{"name": "bob"}).InsertAndGetID(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `RETURNING \"uid\"`) {
		t.Fatalf("postgres custom pk returning log missing:/n%s", buf.String())
	}
}
