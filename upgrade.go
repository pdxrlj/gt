package gt

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// UpgradeOptions 描述一次 gt upgrade。
type UpgradeOptions struct {
	From string // 显式指定 gt 源码目录；为空时自动查找
}

// UpgradeResult 汇总升级结果。
type UpgradeResult struct {
	Source   string
	Version  string
	Binary   string
	OldBytes int64
	NewBytes int64
}

// Upgrade 从源码重新构建并安装 gt 命令。
// 源码定位顺序：-from 显式指定 > 构建时注入的 SourceDir > 当前目录 > module cache。
func Upgrade(opts UpgradeOptions) (*UpgradeResult, error) {
	source, err := locateSource(opts.From)
	if err != nil {
		return nil, err
	}
	if err := requireSourceDir(source); err != nil {
		return nil, err
	}

	binary, err := installedBinary()
	if err != nil {
		return nil, err
	}
	oldBytes := fileSize(binary)

	cmd := exec.Command("go", "install", "./cmd/gt")
	cmd.Dir = source
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("安装 gt 失败: %w\n%s", err, strings.TrimSpace(string(out)))
	}

	newBinary, err := installedBinary()
	if err != nil {
		return nil, err
	}
	return &UpgradeResult{
		Source:   source,
		Version:  Version,
		Binary:   newBinary,
		OldBytes: oldBytes,
		NewBytes: fileSize(newBinary),
	}, nil
}

// locateSource 按优先级寻找 gt 源码目录。
func locateSource(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		return abs, nil
	}
	if SourceDir != "" {
		if _, err := os.Stat(SourceDir); err == nil {
			return SourceDir, nil
		}
	}
	if cwd, err := os.Getwd(); err == nil && isSourceDir(cwd) {
		return cwd, nil
	}
	if dir := findInModuleCache(); dir != "" {
		return dir, nil
	}
	return "", fmt.Errorf("找不到 gt 源码目录，请用 gt upgrade -from <目录> 指定")
}

// requireSourceDir 校验目录是 gt 源码仓库。
func requireSourceDir(dir string) error {
	if !isSourceDir(dir) {
		return fmt.Errorf("%s 不是 gt 源码仓库（缺少 go.mod 或 cmd/gt）", dir)
	}
	return nil
}

func isSourceDir(dir string) bool {
	goMod := filepath.Join(dir, "go.mod")
	cmdDir := filepath.Join(dir, "cmd", "gt")
	if _, err := os.Stat(goMod); err != nil {
		return false
	}
	info, err := os.Stat(cmdDir)
	return err == nil && info.IsDir()
}

// findInModuleCache 在 GOMODCACHE 中查找已下载的 gt 模块，取版本号最大的一个。
func findInModuleCache() string {
	out, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return ""
	}
	cache := strings.TrimSpace(string(out))
	root := filepath.Join(cache, "github.com", "pdxrlj")
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var candidates []string
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "gt_template@") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if isSourceDir(dir) {
			candidates = append(candidates, dir)
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Sort(sort.Reverse(sort.StringSlice(candidates)))
	return candidates[0]
}

// installedBinary 返回 GOPATH/bin 下 gt 可执行文件的绝对路径。
func installedBinary() (string, error) {
	out, err := exec.Command("go", "env", "GOPATH").Output()
	if err != nil {
		return "", fmt.Errorf("读取 GOPATH 失败: %w", err)
	}
	gopath := strings.TrimSpace(string(out))
	if gopath == "" {
		return "", fmt.Errorf("GOPATH 为空")
	}
	name := "gt"
	if os.PathSeparator == '\\' || strings.Contains(strings.ToLower(os.Getenv("OS")), "windows") {
		name = "gt.exe"
	}
	return filepath.Join(gopath, "bin", name), nil
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}
