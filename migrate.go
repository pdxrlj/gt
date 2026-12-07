package gt

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MigrateOptions 描述一次结构迁移。
type MigrateOptions struct {
	Path   string
	Backup bool
	DryRun bool
}

// MigrateResult 汇总迁移结果。
type MigrateResult struct {
	Project   string
	Module    string
	BackupDir string
	Moved     []string
	Written   []string
}

var moduleLineRe = regexp.MustCompile(`(?m)^module\s+(\S+)`)

// Migrate 把旧结构（根目录 framework / main.go / server/http）搬迁到
// internal 分层结构。业务代码原样保留，只改 import 路径，避免丢失用户改动。
func Migrate(opts MigrateOptions) (*MigrateResult, error) {
	root := opts.Path
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		root = cwd
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if isGTSourceRepo(root) {
		return nil, fmt.Errorf("%s 是 gt 源码仓库，不能执行 migrate", root)
	}
	oldFramework := filepath.Join(root, "framework", "httpx", "base.go")
	if _, err := os.Stat(oldFramework); err != nil {
		return nil, fmt.Errorf("%s 不是旧结构的 gt 项目（缺少根目录 framework/）", root)
	}
	if _, err := os.Stat(filepath.Join(root, "internal", "framework", "httpx", "base.go")); err == nil {
		return nil, fmt.Errorf("%s 已经是新结构，无需 migrate", root)
	}

	module, err := readModule(root)
	if err != nil {
		return nil, err
	}
	name := module
	if i := strings.LastIndex(module, "/"); i >= 0 {
		name = module[i+1:]
	}
	manifest, err := loadManifest(root)
	if err != nil {
		return nil, err
	}
	if manifest != nil && manifest.Name != "" {
		name = manifest.Name
	}

	result := &MigrateResult{Project: name, Module: module}

	// 迁移计划：源目录 -> 目标目录（整个目录搬迁，保留业务代码）。
	moves := []struct{ from, to string }{
		{"framework", "internal/framework"},
		{"config/config.go", "internal/config/config.go"},
		{"server/http", "internal/interfaces/http"},
	}
	for _, m := range moves {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(m.from))); err == nil {
			result.Moved = append(result.Moved, m.from+" -> "+m.to)
		}
	}

	// 需要写入的新文件：入口、组装层、迁移说明。
	files := map[string][]byte{
		"cmd/app/main.go":     []byte(renderMigrateMain(module)),
		"internal/app/app.go": []byte(renderMigrateApp(module, name)),
		"MIGRATION.md":        []byte(renderMigrationDoc(name)),
	}
	for rel := range files {
		result.Written = append(result.Written, rel)
	}

	if opts.DryRun {
		return result, nil
	}

	// 顺序很重要：先备份原文件，再搬迁（搬迁会删除源目录）。
	if opts.Backup {
		backup, err := backupMigration(root, moves)
		if err != nil {
			return nil, err
		}
		result.BackupDir = backup
	}
	for _, m := range moves {
		src, dst := filepath.Join(root, filepath.FromSlash(m.from)), filepath.Join(root, filepath.FromSlash(m.to))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := moveTree(src, dst); err != nil {
			return nil, err
		}
	}

	// 搬迁后统一改写所有 Go 文件的 import 路径。
	if err := rewriteImports(root, module); err != nil {
		return nil, err
	}
	// 删除根目录旧的 main.go（内容已被 cmd/app/main.go 取代）。
	_ = os.Remove(filepath.Join(root, "main.go"))
	if err := writeFiles(root, files); err != nil {
		return nil, err
	}
	if err := writeProjectDocs(root, name, module); err != nil {
		return nil, err
	}

	// 刷新清单：按新结构重新记录所有生成/搬迁文件。
	m := newManifest(module)
	m.Name = name
	managed, err := collectManagedFiles(root)
	if err != nil {
		return nil, err
	}
	m.Files = managed
	if err := saveManifest(root, m); err != nil {
		return nil, err
	}
	return result, nil
}

func readModule(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("读取 go.mod 失败: %w", err)
	}
	match := moduleLineRe.FindSubmatch(data)
	if match == nil {
		return "", fmt.Errorf("go.mod 中没有 module 声明")
	}
	return string(match[1]), nil
}

// moveTree 把 src 移动到 dst，若 dst 已存在则逐文件覆盖。
func moveTree(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return os.Rename(src, dst)
	}
	if err := copyDir(src, dst); err != nil {
		return err
	}
	// 复制完成后删除源目录，避免新旧结构并存。
	if err := os.RemoveAll(src); err != nil {
		return err
	}
	// 源目录被移走后，清空留下的父目录（如 server/）。
	parent := filepath.Dir(src)
	if parent == src {
		return nil
	}
	entries, err := os.ReadDir(parent)
	if err == nil && len(entries) == 0 {
		_ = os.Remove(parent)
	}
	return nil
}

// rewriteImports 把旧路径的 import 改成 internal 新路径。
func rewriteImports(root, module string) error {
	replacements := [][2]string{
		{`"` + module + `/framework/`, `"` + module + `/internal/framework/`},
		{`"` + module + `/config"`, `"` + module + `/internal/config"`},
		{`"` + module + `/server/http/`, `"` + module + `/internal/interfaces/http/`},
		{`"` + module + `/server/http"`, `"` + module + `/internal/interfaces/http"`},
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		next := data
		for _, pair := range replacements {
			next = bytes.ReplaceAll(next, []byte(pair[0]), []byte(pair[1]))
		}
		if !bytes.Equal(data, next) {
			return os.WriteFile(path, next, 0o644)
		}
		return nil
	})
}

func backupMigration(root string, moves []struct{ from, to string }) (string, error) {
	dir := filepath.Join(root, ".gt-backup", "migrate-"+time.Now().Format("20060102-150405"))
	for _, m := range moves {
		src := filepath.Join(root, filepath.FromSlash(m.from))
		info, err := os.Stat(src)
		if err != nil {
			continue
		}
		dest := filepath.Join(dir, filepath.FromSlash(m.from))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		if info.IsDir() {
			if err := copyDir(src, dest); err != nil {
				return "", err
			}
		} else {
			data, err := os.ReadFile(src)
			if err != nil {
				return "", err
			}
			if err := os.WriteFile(dest, data, 0o644); err != nil {
				return "", err
			}
		}
	}
	// 根目录 main.go 也备份一份。
	if data, err := os.ReadFile(filepath.Join(root, "main.go")); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "main.go"), data, 0o644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func renderMigrateMain(module string) string {
	return fmt.Sprintf(`package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"%s/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx); err != nil {
		os.Exit(1)
	}
}
`, module)
}

// renderMigrateApp 生成的组装层兼容旧结构的 RegisterRoutes（无 handler 参数）。
func renderMigrateApp(module, name string) string {
	return fmt.Sprintf(`// Package app 负责组装依赖与编排启动流程。
package app

import (
	"context"

	appconfig "%s/internal/config"
	"%s/internal/framework/httpx"
	"%s/internal/framework/logx"
	interfaceshttp "%s/internal/interfaces/http"
)

func Run(ctx context.Context) error {
	cfg, err := appconfig.Load()
	if err != nil {
		logx.Init(logx.Config{App: "%s"})
		logx.At(ctx, "app", logx.EventInit, "配置加载失败").Err(err).Error()
		return err
	}

	logx.Init(logx.Config{App: cfg.App.Name, Level: cfg.Log.Level, Format: cfg.Log.Format})
	logx.At(ctx, "app", logx.EventInit, "项目启动").Str("addr", cfg.Addr()).Info()

	router := httpx.New()
	interfaceshttp.RegisterRoutes(router)

	srv := httpx.NewServer(router, httpx.ServerOptions{Addr: cfg.Addr()})
	if err := srv.Start(ctx); err != nil {
		logx.At(ctx, "app", logx.EventServerStop, "服务退出").Err(err).Error()
		return err
	}
	return nil
}
`, module, module, module, module, name)
}

func renderMigrationDoc(name string) string {
	return fmt.Sprintf(`# %s 目录迁移说明

项目已从旧结构迁移到 gt 标准分层结构：

- `+"`framework/`"+` → `+"`internal/framework/`"+`
- `+"`config/config.go`"+` → `+"`internal/config/config.go`"+`
- `+"`server/http/`"+` → `+"`internal/interfaces/http/`"+`
- 根目录 `+"`main.go`"+` → `+"`cmd/app/main.go`"+`，新增 `+"`internal/app/app.go`"+` 负责组装

业务代码原样保留在 `+"`internal/interfaces/http/`"+` 下，import 路径已自动改写，
迁移后可直接编译运行。原始文件备份在 `+"`.gt-backup/migrate-*`"+` 目录。

## 后续可选：拆分到领域分层

新生成的项目采用 `+"`domain / application / infrastructure / interfaces`"+` 四层结构。
要把现有业务模块拆过去，按以下步骤：

1. 在 `+"`internal/domain/<模块>`"+` 定义实体、仓储接口与领域服务
2. 把业务逻辑从 Handler 移到领域服务，Handler 只留参数绑定与响应封装
3. 在 `+"`internal/application/<模块>`"+` 编写用例编排
4. 在 `+"`internal/infrastructure/persistence/<模块>`"+` 实现仓储接口
5. 在 `+"`internal/app/app.go`"+` 里替换依赖组装

可参考 `+"`gt new demo`"+` 生成的新项目结构。
`, name)
}

// writeProjectDocs 用当前模板覆盖工程化文件，让老项目也拿到新文档。
func writeProjectDocs(root, name, module string) error {
	files, err := renderTemplates(ProjectOptions{Name: name, Module: module})
	if err != nil {
		return err
	}
	for _, rel := range []string{"README.md", ".editorconfig", "Dockerfile", "air.toml", "Makefile", ".gitignore"} {
		data, ok := files[rel]
		if !ok {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
