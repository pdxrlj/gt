package gt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func generateForTest(t *testing.T, name string) ProjectOptions {
	t.Helper()
	opts, err := NewProject(name)
	if err != nil {
		t.Fatal(err)
	}
	opts.Output = t.TempDir()
	opts.Tidy = false
	if err := Generate(&opts); err != nil {
		t.Fatal(err)
	}
	return opts
}

// 没有本地改动时，update 应更新框架文件、跳过模板文件，并留下备份。
func TestUpdateFrameworkOnlyByDefault(t *testing.T) {
	opts := generateForTest(t, "upd-demo")

	// 模拟框架升级：把文件内容改成"旧版本"，并把清单指纹同步改成旧内容的指纹，
	// 这样 update 才会认定"用户没改过，但版本旧了"。
	frameworkFile := "internal/framework/logx/logx.go"
	oldContent := "package logx // 旧版本\n"
	writePath := filepath.Join(opts.Target, filepath.FromSlash(frameworkFile))
	if err := os.WriteFile(writePath, []byte(oldContent), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := loadManifest(opts.Target)
	if err != nil {
		t.Fatal(err)
	}
	m.Files[frameworkFile] = fingerprint([]byte(oldContent))
	if err := saveManifest(opts.Target, m); err != nil {
		t.Fatal(err)
	}

	result, err := Update(UpdateOptions{Path: opts.Target, Backup: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.FromVersion != Version || result.ToVersion != Version {
		t.Fatalf("version = %s -> %s", result.FromVersion, result.ToVersion)
	}
	found := false
	for _, c := range result.Framework {
		if c.Path == frameworkFile && c.Action == "updated" {
			found = true
		}
	}
	if !found {
		t.Fatalf("framework file not updated: %+v", result.Framework)
	}
	for _, c := range result.Templates {
		if c.Action == "updated" {
			t.Fatalf("模板文件默认不应更新: %+v", c)
		}
	}
	if result.BackupDir == "" {
		t.Fatal("备份目录未生成")
	}
	if _, err := os.Stat(filepath.Join(result.BackupDir, filepath.FromSlash(frameworkFile))); err != nil {
		t.Fatalf("备份文件缺失: %v", err)
	}
}

// 用户改过的框架文件默认跳过，force 才覆盖。
func TestUpdateSkipsUserModifiedFrameworkFile(t *testing.T) {
	opts := generateForTest(t, "upd-modified")
	path := filepath.Join(opts.Target, "internal", "framework", "httpx", "base.go")
	if err := os.WriteFile(path, []byte("// 我的改动\npackage httpx\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := Update(UpdateOptions{Path: opts.Target, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	if result.SkippedByUser == 0 {
		t.Fatal("应跳过用户改过的文件")
	}
	if got := readFile(t, path); !strings.Contains(got, "我的改动") {
		t.Fatalf("用户改动被覆盖: %q", got)
	}

	forced, err := Update(UpdateOptions{Path: opts.Target, Backup: false, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if forced.SkippedByUser != 0 {
		t.Fatalf("force 后仍有跳过: %+v", forced)
	}
	if got := readFile(t, path); strings.Contains(got, "我的改动") {
		t.Fatalf("force 未覆盖用户改动: %q", got)
	}
}

// dry-run 不写文件、不建备份。
func TestUpdateDryRun(t *testing.T) {
	opts := generateForTest(t, "upd-dry")
	base := filepath.Join(opts.Target, "internal", "framework", "httpx", "base.go")
	before := readFile(t, base)

	result, err := Update(UpdateOptions{Path: opts.Target, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.BackupDir != "" {
		t.Fatal("dry-run 不应创建备份")
	}
	if after := readFile(t, base); after != before {
		t.Fatal("dry-run 不应写文件")
	}
	if len(result.Framework) == 0 {
		t.Fatal("dry-run 应报告改动")
	}
}

// -templates 会更新未被用户改过的模板文件。
func TestUpdateWithTemplates(t *testing.T) {
	opts := generateForTest(t, "upd-tmpl")
	// 模拟模板升级：把 cmd/app/main.go 改成旧内容，并同步清单指纹。
	oldContent := "package main // 旧版本\n"
	mainPath := filepath.Join(opts.Target, "cmd", "app", "main.go")
	if err := os.WriteFile(mainPath, []byte(oldContent), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := loadManifest(opts.Target)
	if err != nil {
		t.Fatal(err)
	}
	m.Files["cmd/app/main.go"] = fingerprint([]byte(oldContent))
	if err := saveManifest(opts.Target, m); err != nil {
		t.Fatal(err)
	}

	result, err := Update(UpdateOptions{Path: opts.Target, Templates: true, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range result.Templates {
		if c.Path == "cmd/app/main.go" && c.Action == "updated" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cmd/app/main.go 未更新: %+v", result.Templates)
	}
}

// 非 gt 项目应被拒绝。
func TestUpdateRejectsNonGTProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(UpdateOptions{Path: dir}); err == nil {
		t.Fatal("非 gt 项目应报错")
	}
}

// 老项目无清单时，仍能更新框架并补上清单。
func TestUpdateLegacyProjectWithoutManifest(t *testing.T) {
	opts := generateForTest(t, "upd-legacy")
	if err := os.Remove(filepath.Join(opts.Target, manifestName)); err != nil {
		t.Fatal(err)
	}
	result, err := Update(UpdateOptions{Path: opts.Target, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	if result.FromVersion != "pre-1.1" {
		t.Fatalf("from = %q", result.FromVersion)
	}
	if _, err := os.Stat(filepath.Join(opts.Target, manifestName)); err != nil {
		t.Fatal("未补写清单")
	}
	// 再次更新应全部 unchanged。
	again, err := Update(UpdateOptions{Path: opts.Target, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range again.Framework {
		if c.Action == "updated" || c.Action == "added" {
			t.Fatalf("重复更新不应有改动: %+v", c)
		}
	}
}

// 老项目（无清单）的框架文件即使内容与当前模板不同，也应按框架资产更新。
func TestUpdateLegacyProjectUpdatesFrameworkFile(t *testing.T) {
	opts := generateForTest(t, "upd-legacy-diff")
	if err := os.Remove(filepath.Join(opts.Target, manifestName)); err != nil {
		t.Fatal(err)
	}
	frameworkFile := "internal/framework/logx/logx.go"
	path := filepath.Join(opts.Target, filepath.FromSlash(frameworkFile))
	if err := os.WriteFile(path, []byte("package logx // 旧版本\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := Update(UpdateOptions{Path: opts.Target, Backup: true})
	if err != nil {
		t.Fatal(err)
	}
	updated := false
	for _, c := range result.Framework {
		if c.Path == frameworkFile && c.Action == "updated" {
			updated = true
		}
	}
	if !updated {
		t.Fatalf("无清单老项目的框架文件未更新: %+v", result.Framework)
	}
	if strings.Contains(readFile(t, path), "旧版本") {
		t.Fatal("框架文件内容未覆盖")
	}
}

// 老项目 go.mod 缺少 GORM 依赖时，更新数据库框架后应提示执行 go mod tidy。
func TestUpdateMarksTidyNeededForLegacyGoMod(t *testing.T) {
	opts := generateForTest(t, "upd-tidy")
	// 模拟旧项目：go.mod 没有 GORM 依赖，且数据库框架文件是旧版本、没有清单。
	modPath := filepath.Join(opts.Target, "go.mod")
	mod := readFile(t, modPath)
	mod = strings.ReplaceAll(mod, "gorm.io/driver/mysql", "example.com/old/mysql")
	mod = strings.ReplaceAll(mod, "gorm.io/driver/postgres", "example.com/old/postgres")
	mod = strings.ReplaceAll(mod, "gorm.io/gorm", "example.com/old/gorm")
	mod = strings.ReplaceAll(mod, "github.com/glebarez/sqlite", "example.com/old/sqlite")
	if err := os.WriteFile(modPath, []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(opts.Target, manifestName)); err != nil {
		t.Fatal(err)
	}
	dbFile := "internal/framework/database/database.go"
	if err := os.WriteFile(filepath.Join(opts.Target, filepath.FromSlash(dbFile)), []byte("package database // 旧版本\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := Update(UpdateOptions{Path: opts.Target, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	if !result.TidyNeeded {
		t.Fatal("缺少 GORM 依赖的老项目更新数据库框架后应标记 TidyNeeded")
	}
	if !strings.Contains(readFile(t, filepath.Join(opts.Target, filepath.FromSlash(dbFile))), "gorm.io/gorm") {
		t.Fatal("数据库框架文件未更新")
	}

	// 新生成的项目 go.mod 已包含 GORM，不需要 tidy。
	fresh := generateForTest(t, "upd-tidy-fresh")
	if err := os.Remove(filepath.Join(fresh.Target, manifestName)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fresh.Target, filepath.FromSlash(dbFile)), []byte("package database // 旧版本\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := Update(UpdateOptions{Path: fresh.Target, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	if again.TidyNeeded {
		t.Fatal("已包含 GORM 依赖的项目不应提示 TidyNeeded")
	}
}

// gt 源码仓库自身不能执行 update（会覆盖框架源码）。
func TestUpdateRejectsGTSourceRepo(t *testing.T) {
	// 用当前测试所在源码根作为样本：它同时有 framework/ 与 cmd/gt。
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	if !isGTSourceRepo(root) {
		t.Skip("当前目录不是 gt 源码仓库")
	}
	if _, err := Update(UpdateOptions{Path: root, Backup: false}); err == nil {
		t.Fatal("gt 源码仓库应拒绝 update")
	}
}

// 生成项目应写入清单，且不含源模块路径。
func TestGenerateWritesManifest(t *testing.T) {
	opts := generateForTest(t, "manifest-demo")
	m, err := loadManifest(opts.Target)
	if err != nil {
		t.Fatal(err)
	}
	if m == nil || m.Version != Version || m.Module != "manifest-demo" || m.Name != "manifest-demo" {
		t.Fatalf("manifest = %+v", m)
	}
	if len(m.Files) == 0 {
		t.Fatal("manifest 没有记录文件")
	}
	if _, ok := m.Files["internal/framework/httpx/base.go"]; !ok {
		t.Fatal("manifest 未记录框架文件")
	}
	if _, ok := m.Files["cmd/app/main.go"]; !ok {
		t.Fatal("manifest 未记录模板文件")
	}
	assertNotContains(t, filepath.Join(opts.Target, manifestName), "github.com/pdxrlj/gt")
}
