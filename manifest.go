package gt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const manifestName = ".gt-manifest.json"

// Manifest 记录生成项目时每个文件的指纹，update 据此判断哪些文件被用户改过。
// 只记录框架与模板文件，不记录用户后续新增的业务文件。
type Manifest struct {
	Version string            `json:"version"`
	Module  string            `json:"module"`
	Name    string            `json:"name"`
	Files   map[string]string `json:"files"` // 相对路径 -> sha256
}

// newManifest 构造一份空清单。
func newManifest(module string) *Manifest {
	return &Manifest{Version: Version, Module: module, Files: make(map[string]string)}
}

// loadManifest 读取项目清单。文件不存在时返回 nil，表示老版本生成的项目。
func loadManifest(root string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(root, manifestName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取 %s 失败: %w", manifestName, err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", manifestName, err)
	}
	if m.Files == nil {
		m.Files = make(map[string]string)
	}
	return &m, nil
}

// saveManifest 写入清单，格式化后便于人工查看。
func saveManifest(root string, m *Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(root, manifestName), data, 0o644)
}

// fingerprint 计算文件内容的 sha256。
func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// fileFingerprint 读取文件并计算指纹，文件不存在时返回 ("", false)。
func fileFingerprint(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return fingerprint(data), true
}

// collectManagedFiles 把一次生成涉及的全部文件按相对路径收集起来，
// 用当前内容计算指纹写入清单。
func collectManagedFiles(root string) (map[string]string, error) {
	out := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// 隐藏目录（如 .git）不纳入清单。
			if strings.HasPrefix(d.Name(), ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, ".") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = fingerprint(data)
		return nil
	})
	return out, err
}

// sortedKeys 返回 map 的有序键，保证输出与备份顺序稳定。
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
