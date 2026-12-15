package gt

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// UpdateOptions 描述一次 gt update 的行为。
type UpdateOptions struct {
	Path      string // 项目目录，默认当前目录
	Templates bool   // 是否同时更新模板文件（业务代码），默认 false
	Backup    bool   // 是否备份将被覆盖的文件，默认 true
	DryRun    bool   // 只报告改动，不落盘
	Force     bool   // 覆盖用户手工修改过的文件
}

// FileChange 描述一个文件的更新结果。
type FileChange struct {
	Path   string
	Action string // updated / added / unchanged / skipped
	Reason string
}

// UpdateResult 汇总一次更新。
type UpdateResult struct {
	Project       string
	Module        string
	FromVersion   string
	ToVersion     string
	Framework     []FileChange
	Templates     []FileChange
	BackupDir     string
	SkippedByUser int
	// TidyNeeded 表示本次更新改动了数据库框架文件，但项目 go.mod 还没有 GORM 依赖，
	// 需要用户执行 go mod tidy 补齐依赖后才能编译。
	TidyNeeded bool
}

// Update 把当前 gt 命令内嵌的框架（可选模板）更新到已生成的项目。
// 默认只更新 framework/，因为模板生成后属于业务代码，覆盖会丢失改动。
func Update(opts UpdateOptions) (*UpdateResult, error) {
	root := opts.Path
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("读取当前目录失败: %w", err)
		}
		root = cwd
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := requireGTProject(root); err != nil {
		return nil, err
	}
	if isGTSourceRepo(root) {
		return nil, fmt.Errorf("%s 是 gt 脚手架源码仓库，不能对自身执行 update", root)
	}

	manifest, err := loadManifest(root)
	if err != nil {
		return nil, err
	}
	module, name, err := projectIdentity(root, manifest)
	if err != nil {
		return nil, err
	}

	newFiles, err := renderAll(ProjectOptions{Name: name, Module: module})
	if err != nil {
		return nil, err
	}

	result := &UpdateResult{
		Project:     name,
		Module:      module,
		ToVersion:   Version,
		FromVersion: "unknown",
	}
	if manifest != nil {
		result.FromVersion = manifest.Version
	} else {
		// 老版本项目没有清单，从项目文件反推是否为已知旧版。
		result.FromVersion = "pre-1.1"
	}

	// 分类：framework 属于框架资产，其余属于模板生成的业务代码。
	frameworkFiles := make(map[string][]byte)
	templateFiles := make(map[string][]byte)
	for rel, data := range newFiles {
		if isFrameworkPath(rel) {
			frameworkFiles[rel] = data
		} else {
			templateFiles[rel] = data
		}
	}

	updates := make(map[string][]byte)

	plan := func(files map[string][]byte, allow bool) []FileChange {
		var out []FileChange
		for _, rel := range sortedKeys(files) {
			change := planFile(root, rel, files[rel], manifest, opts.Force, allow)
			out = append(out, change)
			if change.Action == "updated" || change.Action == "added" {
				updates[rel] = files[rel]
			}
			if change.Action == "skipped" {
				result.SkippedByUser++
			}
		}
		return out
	}

	result.Framework = plan(frameworkFiles, true)
	if opts.Templates {
		result.Templates = plan(templateFiles, true)
	} else {
		// 不更新模板时仍报告哪些模板有新版本，便于用户决定是否加 -templates。
		for _, rel := range sortedKeys(templateFiles) {
			change := planFile(root, rel, templateFiles[rel], manifest, false, false)
			result.Templates = append(result.Templates, change)
		}
	}

	// 即使没有文件需要更新，老项目也要补写清单，避免每次都被当成 legacy。
	needRewriteManifest := manifest == nil || manifest.Version != Version
	result.TidyNeeded = needsTidy(root, updates)
	if opts.DryRun || (len(updates) == 0 && !needRewriteManifest) {
		return result, nil
	}

	if opts.Backup {
		backupDir, err := backupFiles(root, updates)
		if err != nil {
			return nil, err
		}
		result.BackupDir = backupDir
	}
	if err := writeFiles(root, updates); err != nil {
		return nil, err
	}

	// 清单刷新：保留用户新增的文件不记录，只记录当前 managed 文件的新指纹。
	m := newManifest(module)
	m.Name = name
	for rel, data := range newFiles {
		m.Files[rel] = fingerprint(data)
	}
	// 用户改过且未覆盖的文件保留原指纹，避免下次更新误判。
	if manifest != nil {
		for _, rel := range sortedKeys(newFiles) {
			if _, updated := updates[rel]; !updated {
				if old, ok := manifest.Files[rel]; ok {
					m.Files[rel] = old
				}
			}
		}
	}
	if err := saveManifest(root, m); err != nil {
		return nil, err
	}
	return result, nil
}

// planFile 判断单个文件该如何处理。
// allow=false 表示该类文件本次不更新（模板默认如此），只报告状态。
func planFile(root, rel string, next []byte, manifest *Manifest, force, allow bool) FileChange {
	change := FileChange{Path: rel, Action: "unchanged"}
	path := filepath.Join(root, filepath.FromSlash(rel))
	current, exists := fileFingerprint(path)
	want := fingerprint(next)

	if !exists {
		if allow {
			change.Action = "added"
		} else {
			change.Action = "skipped"
			change.Reason = "新模板文件，需 -templates 才会添加"
		}
		return change
	}
	if current == want {
		return change
	}

	// 无清单的老项目无法判断本地是否改过，框架资产按"可更新"处理（默认会先备份）；
	// 有清单时：清单里记录了指纹就比对指纹，清单里没有但同名文件已存在则视为用户自建。
	modifiedByUser := false
	if manifest != nil {
		if wantHash, tracked := manifest.Files[rel]; tracked && wantHash != "" {
			modifiedByUser = current != wantHash
		} else {
			modifiedByUser = true
		}
	}
	if modifiedByUser && !force {
		change.Action = "skipped"
		change.Reason = "本地文件已被修改"
		return change
	}
	if !allow {
		change.Action = "skipped"
		change.Reason = "模板文件默认不覆盖，需 -templates"
		return change
	}
	change.Action = "updated"
	if manifest == nil {
		change.Reason = "无清单，按框架资产更新"
	}
	return change
}

// isGTSourceRepo 判断目录是否 gt 脚手架自身的源码仓库。
// 这种目录同时具备 framework/ 与 cmd/gt，误执行 update 会覆盖框架源码。
func isGTSourceRepo(root string) bool {
	info, err := os.Stat(filepath.Join(root, "cmd", "gt", "main.go"))
	return err == nil && !info.IsDir()
}

// requireGTProject 确认目标目录确实是一个 gt 生成的项目。
// 新结构为 internal/framework，老结构为根目录 framework，两者都认。
func requireGTProject(root string) error {
	frameworkDir := "internal/framework"
	if _, err := os.Stat(filepath.Join(root, "internal", "framework", "httpx", "base.go")); err != nil {
		frameworkDir = "framework"
	}
	for _, rel := range []string{
		"go.mod",
		frameworkDir + "/httpx/base.go",
		frameworkDir + "/logx/logx.go",
	} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			return fmt.Errorf("%s 不是 gt 项目（缺少 %s）", root, rel)
		}
	}
	return nil
}

// projectIdentity 从清单或 go.mod 推断项目名与 module。
func projectIdentity(root string, manifest *Manifest) (string, string, error) {
	if manifest != nil && manifest.Module != "" {
		name := manifest.Name
		if name == "" {
			name = lastPathSegment(manifest.Module)
		}
		return name, manifest.Module, nil
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", "", fmt.Errorf("读取 go.mod 失败: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			module := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			module = strings.Trim(module, `"`)
			return lastPathSegment(module), module, nil
		}
	}
	return "", "", fmt.Errorf("go.mod 中没有 module 声明")
}

func lastPathSegment(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func isFrameworkPath(rel string) bool {
	return rel == "internal/framework" || strings.HasPrefix(rel, "internal/framework/") ||
		rel == "framework" || strings.HasPrefix(rel, "framework/")
}

// needsTidy 判断更新数据库框架后项目是否还缺少 GORM 依赖。
// 老项目从 database/sql 版本升级到 GORM 版本时 go.mod 不会自动更新，需要提示用户 tidy。
func needsTidy(root string, updates map[string][]byte) bool {
	if len(updates) == 0 {
		return false
	}
	touched := false
	for rel := range updates {
		if strings.HasPrefix(rel, "internal/framework/database/") || strings.HasPrefix(rel, "framework/database/") {
			touched = true
			break
		}
	}
	if !touched {
		return false
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return false
	}
	return !strings.Contains(string(data), "gorm.io/gorm")
}

// backupFiles 把将被覆盖的文件按原相对路径复制到隐藏备份目录。
func backupFiles(root string, files map[string][]byte) (string, error) {
	stamp := time.Now().Format("20060102-150405")
	dir := filepath.Join(root, ".gt-backup", stamp)
	for _, rel := range sortedKeys(files) {
		src := filepath.Join(root, filepath.FromSlash(rel))
		data, err := os.ReadFile(src)
		if err != nil {
			if os.IsNotExist(err) {
				continue // 新增文件无需备份
			}
			return "", err
		}
		dest := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// SortChanges 按路径排序，便于 CLI 稳定输出。
func SortChanges(changes []FileChange) {
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
}
