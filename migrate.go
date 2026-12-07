package gt

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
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
	files, err := renderMigrateFiles(module, name)
	if err != nil {
		return nil, err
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

// renderMigrateFiles 渲染 migrate 写入的三个文件：入口、组装层、迁移说明。
// 模板在 templates/migrate/ 下，文件路径即目标相对路径（去掉 .tmpl 后缀）。
func renderMigrateFiles(module, name string) (map[string][]byte, error) {
	data := struct {
		Module string
		Name   string
	}{Module: module, Name: name}

	files := make(map[string][]byte)
	err := fs.WalkDir(migrateFS, "templates/migrate", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		raw, err := migrateFS.ReadFile(path)
		if err != nil {
			return fmt.Errorf("读取迁移模板 %s 失败: %w", path, err)
		}
		tmpl, err := template.New(filepath.Base(path)).Parse(string(raw))
		if err != nil {
			return fmt.Errorf("解析迁移模板 %s 失败: %w", path, err)
		}
		var rendered bytes.Buffer
		if err := tmpl.Execute(&rendered, data); err != nil {
			return fmt.Errorf("渲染迁移模板 %s 失败: %w", path, err)
		}
		rel := strings.TrimPrefix(filepath.ToSlash(path), "templates/migrate/")
		files[strings.TrimSuffix(rel, ".tmpl")] = rendered.Bytes()
		return nil
	})
	return files, err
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
