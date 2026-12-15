package database

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/pdxrlj/gt/framework/logx"
)

type gormHookUser struct {
	gorm.Model
	Name string
	Age  int
}

func (u *gormHookUser) BeforeCreate(tx *gorm.DB) error {
	u.Name = u.Name + "_hooked"
	return nil
}

type gormCompany struct {
	ID    uint `gorm:"primarykey"`
	Name  string
	Users []gormCompanyUser `gorm:"foreignKey:CompanyID"`
}

type gormCompanyUser struct {
	ID        uint `gorm:"primarykey"`
	Name      string
	CompanyID uint
}

func TestGormAccess(t *testing.T) {
	db := newSQLite(t, func(g *Group) { g.Prefix = "app_" })
	ctx := context.Background()
	g := db.Gorm().WithContext(ctx)

	if err := g.AutoMigrate(&gormHookUser{}, &gormCompany{}, &gormCompanyUser{}); err != nil {
		t.Fatal(err)
	}

	// 表前缀对 AutoMigrate 生效。
	var table string
	if err := db.Gorm().WithContext(ctx).
		Raw("SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", "app_gorm_hook_users").
		Scan(&table).Error; err != nil || table != "app_gorm_hook_users" {
		t.Fatalf("table = %q, err = %v", table, err)
	}

	// 钩子：BeforeCreate 生效。
	user := &gormHookUser{Name: "alice", Age: 30}
	if err := g.WithContext(ctx).Create(user).Error; err != nil {
		t.Fatal(err)
	}
	if user.ID == 0 || user.Name != "alice_hooked" {
		t.Fatalf("hook user = %+v", user)
	}

	// 抽象层与 db.Gorm() 共用同一连接池与表前缀：Model 能读到 GORM 写入的数据。
	rec, err := db.Model("gorm_hook_users").Where("id", user.ID).One()
	if err != nil || rec == nil || rec.String("name") != "alice_hooked" {
		t.Fatalf("rec = %v, err = %v", rec, err)
	}

	// 软删除：GORM 默认查询过滤 deleted_at，Unscoped 可查全部。
	if err := g.WithContext(ctx).Delete(user).Error; err != nil {
		t.Fatal(err)
	}
	var alive int64
	if err := g.WithContext(ctx).Model(&gormHookUser{}).Count(&alive).Error; err != nil || alive != 0 {
		t.Fatalf("alive = %d, err = %v", alive, err)
	}
	var all int64
	if err := g.WithContext(ctx).Unscoped().Model(&gormHookUser{}).Count(&all).Error; err != nil || all != 1 {
		t.Fatalf("unscoped = %d, err = %v", all, err)
	}

	// GORM 关联：HasMany + Preload。
	company := gormCompany{Name: "gt", Users: []gormCompanyUser{{Name: "bob"}, {Name: "carol"}}}
	if err := g.WithContext(ctx).Create(&company).Error; err != nil {
		t.Fatal(err)
	}
	var loaded gormCompany
	if err := g.WithContext(ctx).Preload("Users").First(&loaded, company.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(loaded.Users) != 2 {
		t.Fatalf("preload users = %+v", loaded.Users)
	}

	// tx.Gorm() 与事务共用同一事务连接；回滚后 GORM 写入也回滚。
	boom := errors.New("boom")
	err = db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		if tx.Gorm() == nil || tx.Std() == nil {
			t.Fatal("tx.Gorm()/tx.Std() 不应为 nil")
		}
		if err := tx.Gorm().WithContext(ctx).Create(&gormHookUser{Name: "rollback"}).Error; err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	var rolled int64
	if err := db.Gorm().WithContext(ctx).Unscoped().Model(&gormHookUser{}).
		Where("name = ?", "rollback_hooked").Count(&rolled).Error; err != nil || rolled != 0 {
		t.Fatalf("rolled = %d, err = %v", rolled, err)
	}

	// 事务提交后 GORM 写入可见。
	if err := db.Transaction(ctx, func(ctx context.Context, tx *Tx) error {
		return tx.Gorm().WithContext(ctx).Create(&gormHookUser{Name: "committed"}).Error
	}); err != nil {
		t.Fatal(err)
	}
	var committed int64
	if err := db.Gorm().WithContext(ctx).Unscoped().Model(&gormHookUser{}).
		Where("name = ?", "committed_hooked").Count(&committed).Error; err != nil || committed != 1 {
		t.Fatalf("committed = %d, err = %v", committed, err)
	}
}

func TestGormDirectDebugLog(t *testing.T) {
	db := newSQLite(t, func(g *Group) { g.Debug = true })
	ctx := context.Background()
	if err := db.Gorm().WithContext(ctx).Exec("CREATE TABLE gorm_logs (id INTEGER PRIMARY KEY, name TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Gorm().WithContext(ctx).Exec("INSERT INTO gorm_logs (id, name) VALUES (?, ?)", 1, "gt").Error; err != nil {
		t.Fatal(err)
	}
	var name string
	if err := db.Gorm().WithContext(ctx).Raw("SELECT name FROM gorm_logs WHERE id = ?", 1).Scan(&name).Error; err != nil || name != "gt" {
		t.Fatalf("name = %q, err = %v", name, err)
	}
}

func TestManagerGorm(t *testing.T) {
	m, err := New(Config{DefaultGroup: {Type: "sqlite", Name: ":memory:"}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	g, err := m.Gorm()
	if err != nil || g == nil {
		t.Fatalf("gorm = %v, err = %v", g, err)
	}
}

func TestGormDryRunRespectsConfig(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	logx.SetDefault(logx.New(logx.Config{Output: &buf, Format: "json", DisableCaller: true}))
	t.Cleanup(func() { logx.SetDefault(old) })

	db := newSQLite(t, func(g *Group) { g.DryRun = true })
	ctx := context.Background()
	if err := db.Gorm().WithContext(ctx).Exec("CREATE TABLE dry_tbl (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	// dryRun 下直接使用 db.Gorm() 也不应真正执行。
	var count int
	if err := db.Std().QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'dry_tbl'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("dryRun 下 db.Gorm() 不应真正建表，count = %d", count)
	}
	if err := db.Gorm().WithContext(ctx).Exec("DELETE FROM dry_tbl WHERE id = ?", 1).Error; err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, `"dry_run":true`) || !strings.Contains(out, "DELETE FROM dry_tbl") {
		t.Fatalf("dryRun 直调 GORM 日志缺失:\n%s", out)
	}
}
