package gt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 生成一份旧结构项目（用当前仓库的旧模板不可得，手工构造最小可编译版本）。
func makeLegacyProject(t *testing.T, name string) string {
	t.Helper()
	// 用新生成器拿到全部框架源码，再手动摆回旧结构。
	opts, err := NewProject(name)
	if err != nil {
		t.Fatal(err)
	}
	opts.Output = t.TempDir()
	opts.Tidy = false
	if err := Generate(&opts); err != nil {
		t.Fatal(err)
	}

	// framework: internal/framework -> framework
	if err := os.Rename(filepath.Join(opts.Target, "internal", "framework"), filepath.Join(opts.Target, "framework")); err != nil {
		t.Fatal(err)
	}
	// config/config.go -> config/config.go（新结构在 internal/config）
	if err := os.Rename(filepath.Join(opts.Target, "internal", "config", "config.go"), filepath.Join(opts.Target, "config", "config.go")); err != nil {
		t.Fatal(err)
	}
	// interfaces/http -> server/http
	if err := os.MkdirAll(filepath.Join(opts.Target, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(opts.Target, "internal", "interfaces", "http"), filepath.Join(opts.Target, "server", "http")); err != nil {
		t.Fatal(err)
	}
	// 旧结构没有 cmd/ 与 internal/app/
	_ = os.RemoveAll(filepath.Join(opts.Target, "cmd"))
	_ = os.RemoveAll(filepath.Join(opts.Target, "internal", "app"))

	// 写旧入口与旧 server.go（RegisterRoutes 无参数）
	mainGo := `package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"` + name + `/framework/httpx"
	"` + name + `/server/http"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	router := httpx.New()
	http.RegisterRoutes(router)
	_ = ctx
}
`
	if err := os.WriteFile(filepath.Join(opts.Target, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	serverGo := `package http

import (
	"net/http"

	"` + name + `/framework/httpx"
)

func RegisterRoutes(router *httpx.Base) {
	router.Raw(http.MethodGet, "/healthz", httpx.Health)
}
`
	if err := os.WriteFile(filepath.Join(opts.Target, "server", "http", "server.go"), []byte(serverGo), 0o644); err != nil {
		t.Fatal(err)
	}
	// 改写所有 import 到旧路径
	rewrite := func(root string) {
		filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			data, _ := os.ReadFile(path)
			s := string(data)
			s = strings.ReplaceAll(s, `"`+name+`/internal/framework/`, `"`+name+`/framework/`)
			s = strings.ReplaceAll(s, `"`+name+`/internal/config"`, `"`+name+`/config"`)
			s = strings.ReplaceAll(s, `"`+name+`/internal/interfaces/http`, `"`+name+`/server/http`)
			os.WriteFile(path, []byte(s), 0o644)
			return nil
		})
	}
	rewrite(opts.Target)
	return opts.Target
}

func TestMigrateDryRun(t *testing.T) {
	root := makeLegacyProject(t, "legacy-dry")
	before := readFile(t, filepath.Join(root, "main.go"))

	result, err := Migrate(MigrateOptions{Path: root, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Module != "legacy-dry" || len(result.Moved) == 0 {
		t.Fatalf("result = %+v", result)
	}
	if got := readFile(t, filepath.Join(root, "main.go")); got != before {
		t.Fatal("dry-run 不应改文件")
	}
	if _, err := os.Stat(filepath.Join(root, "cmd", "app", "main.go")); err == nil {
		t.Fatal("dry-run 不应生成新文件")
	}
}

func TestMigrateRewritesStructure(t *testing.T) {
	root := makeLegacyProject(t, "legacy-real")
	result, err := Migrate(MigrateOptions{Path: root, Backup: false})
	if err != nil {
		t.Fatal(err)
	}
	if result.BackupDir != "" {
		t.Fatal("Backup=false 不应有备份目录")
	}

	for _, rel := range []string{
		"internal/framework/httpx/base.go",
		"internal/config/config.go",
		"internal/interfaces/http/server.go",
		"cmd/app/main.go",
		"internal/app/app.go",
		"MIGRATION.md",
		"README.md",
		".editorconfig",
		"Dockerfile",
		"air.toml",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			t.Errorf("缺少 %s: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "main.go")); err == nil {
		t.Fatal("根目录 main.go 应被移除")
	}
	// import 必须指向新路径，且不能残留旧路径。
	assertContains(t, filepath.Join(root, "internal", "framework", "httpx", "base.go"), `"legacy-real/internal/framework/logx"`)
	assertNotContains(t, filepath.Join(root, "internal", "framework", "httpx", "base.go"), `"legacy-real/framework/`)
	assertNotContains(t, filepath.Join(root, "internal", "interfaces", "http", "server.go"), `"legacy-real/server/http`)
	// 清单已刷新为新结构。
	m, err := loadManifest(root)
	if err != nil || m == nil {
		t.Fatalf("manifest = %+v, err = %v", m, err)
	}
	if _, ok := m.Files["internal/app/app.go"]; !ok {
		t.Fatal("manifest 未记录新结构文件")
	}
}

func TestMigrateRejectsNonLegacy(t *testing.T) {
	dir := t.TempDir()
	if _, err := Migrate(MigrateOptions{Path: dir}); err == nil {
		t.Fatal("非旧结构项目应报错")
	}
}
