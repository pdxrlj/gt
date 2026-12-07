package gt

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

var projectNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// ProjectOptions 描述一次 gt new 的生成参数。
type ProjectOptions struct {
	Name   string // 项目名，同时作为目录名
	Module string // Go module 名，默认等于 Name
	Output string // 父目录，默认当前工作目录
	Tidy   bool   // 生成后是否执行 go mod tidy
	Target string // Generate 填充：实际生成目录
}

// NewProject 用项目名构造默认参数。
func NewProject(name string) (ProjectOptions, error) {
	if !projectNamePattern.MatchString(name) {
		return ProjectOptions{}, fmt.Errorf("项目名 %q 不合法：需以字母开头，仅含字母、数字、- 和 _", name)
	}
	return ProjectOptions{Name: name, Module: name, Tidy: true}, nil
}

// Generate 复制框架源码并渲染项目模板，写入清单，并把实际目录写回 opts.Target。
func Generate(opts *ProjectOptions) error {
	if opts.Name == "" {
		return fmt.Errorf("项目名不能为空")
	}
	if !projectNamePattern.MatchString(opts.Name) {
		return fmt.Errorf("项目名 %q 不合法：需以字母开头，仅含字母、数字、- 和 _", opts.Name)
	}
	if opts.Module == "" {
		opts.Module = opts.Name
	}
	base := opts.Output
	if base == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("读取当前目录失败: %w", err)
		}
		base = cwd
	}
	target := filepath.Join(base, opts.Name)
	entries, err := os.ReadDir(target)
	if err == nil && len(entries) > 0 {
		return fmt.Errorf("目标目录 %s 已存在且非空", target)
	}
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("检查目标目录失败: %w", err)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("创建目标目录失败: %w", err)
	}
	opts.Target = target

	files, err := renderAll(*opts)
	if err != nil {
		return err
	}
	if err := writeFiles(target, files); err != nil {
		return err
	}

	m := newManifest(opts.Module)
	m.Name = opts.Name
	for rel, data := range files {
		m.Files[rel] = fingerprint(data)
	}
	if err := saveManifest(target, m); err != nil {
		return err
	}

	if opts.Tidy {
		cmd := exec.Command("go", "mod", "tidy")
		cmd.Dir = target
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("项目已生成，但 go mod tidy 失败: %w\n%s", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// renderAll 返回一次生成涉及的全部文件：相对路径 -> 内容。
// new 与 update 共用，保证更新时用的是当前命令内嵌的最新框架与模板。
func renderAll(opts ProjectOptions) (map[string][]byte, error) {
	files, err := renderFramework(opts.Module)
	if err != nil {
		return nil, err
	}
	tmplFiles, err := renderTemplates(opts)
	if err != nil {
		return nil, err
	}
	for rel, data := range tmplFiles {
		files[rel] = data
	}
	return files, nil
}

// writeFiles 把文件 map 写到目标目录。
func writeFiles(root string, files map[string][]byte) error {
	for _, rel := range sortedKeys(files) {
		dest := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, files[rel], 0o644); err != nil {
			return err
		}
	}
	return nil
}

// frameworkImportPrefix 是本仓库 framework 包的 import 前缀（含左引号），
// 生成项目时整体替换为目标模块的 internal/framework 路径。
// 若 go.mod 模块名变更，必须同步更新此处，否则生成项目的 import 会指向不存在的模块。
const frameworkImportPrefix = `"github.com/pdxrlj/gt/framework/`

// renderFramework 返回框架源码，模块路径已替换为 module。
// 框架的 *_test.go 不随框架复制进生成项目：测试是本仓库的开发资产，
// 混进用户项目只会造成噪音。
func renderFramework(module string) (map[string][]byte, error) {
	files := make(map[string][]byte)
	err := fs.WalkDir(frameworkFS, "framework", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := filepath.ToSlash(path)
		if strings.HasSuffix(name, "_test.go") {
			return nil
		}
		data, err := frameworkFS.ReadFile(path)
		if err != nil {
			return fmt.Errorf("读取框架文件 %s 失败: %w", path, err)
		}
		// 框架源码在本仓库以 github.com/pdxrlj/gt/framework 编译；
		// 生成项目中放到 internal/framework，替换为项目自己的完整路径。
		data = bytes.ReplaceAll(data,
			[]byte(frameworkImportPrefix),
			[]byte(`"`+module+`/internal/framework/`))
		// 源路径 framework/xxx 在生成项目中放到 internal/framework/xxx。
		files["internal/"+name] = data
		return nil
	})
	return files, err
}

// renderTemplates 渲染项目模板，返回相对路径 -> 内容。
func renderTemplates(opts ProjectOptions) (map[string][]byte, error) {
	last := opts.Module
	if i := strings.LastIndex(last, "/"); i >= 0 {
		last = last[i+1:]
	}
	pkg := strings.ReplaceAll(last, "-", "_")
	pkg = strings.ReplaceAll(pkg, ".", "_")
	if pkg == "" || !projectNamePattern.MatchString(pkg) {
		pkg = "app"
	}
	data := struct {
		Module  string
		Name    string
		Package string
	}{Module: opts.Module, Name: opts.Name, Package: pkg}

	files := make(map[string][]byte)
	err := fs.WalkDir(projectFS, "templates/project", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		raw, err := projectFS.ReadFile(path)
		if err != nil {
			return fmt.Errorf("读取模板 %s 失败: %w", path, err)
		}
		tmpl, err := template.New(filepath.Base(path)).Parse(string(raw))
		if err != nil {
			return fmt.Errorf("解析模板 %s 失败: %w", path, err)
		}
		var rendered bytes.Buffer
		if err := tmpl.Execute(&rendered, data); err != nil {
			return fmt.Errorf("渲染模板 %s 失败: %w", path, err)
		}

		rel := strings.TrimPrefix(filepath.ToSlash(path), "templates/project/")
		rel = strings.TrimSuffix(rel, ".tmpl")
		switch rel {
		case "gitignore":
			rel = ".gitignore"
		case "env.example":
			rel = ".env.example"
		case "editorconfig":
			rel = ".editorconfig"
		}
		files[rel] = rendered.Bytes()
		return nil
	})
	return files, err
}
