package gt

import (
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Version 是脚手架版本，写入生成项目的 .gt-manifest.json，
// upgrade / update 用它判断是否需要更新。
const Version = "1.1.0"

// SourceDir 由构建脚本通过 -ldflags "-X ...SourceDir=<路径>" 注入，
// 记录 gt 命令的源码仓库位置，供 upgrade 使用。手动 go install 时为空，
// upgrade 会退回到当前目录与 module cache 查找。
var SourceDir string

// Commit 由构建脚本注入当前 git commit，用于启动时检查是否有新版本。
var Commit string

// CommitTime 由构建脚本注入当前 commit 的提交时间（RFC3339），
// 用于规避 GitHub API 缓存延迟造成的误报：本地提交比 API 返回的更新时不提示。
var CommitTime string

// EffectiveCommit 返回当前构建的 commit（短 SHA）。回退顺序：
// -ldflags 注入的 Commit → build info 的 vcs.revision（本地 VCS 构建）
// → 伪版本中的 SHA（go install pkg@branch）。都没有时返回空串。
func EffectiveCommit() string {
	if Commit != "" {
		return Commit
	}
	if rev := buildInfoSetting("vcs.revision"); len(rev) >= 7 {
		return rev[:7]
	}
	sha, _ := parsePseudoVersion(EffectiveVersion())
	return sha
}

// EffectiveCommitTime 返回当前 commit 的提交时间（RFC3339），回退逻辑同 EffectiveCommit。
func EffectiveCommitTime() string {
	if CommitTime != "" {
		return CommitTime
	}
	if t := buildInfoSetting("vcs.time"); t != "" {
		return t
	}
	_, ts := parsePseudoVersion(EffectiveVersion())
	return ts
}

// EffectiveVersion 返回构建的模块版本：go install pkg@version 时为 tag（v1.1.0）
// 或伪版本（v0.0.0-...-sha）；本地构建为 "(devel)"，此时返回空串。
// go install 从 module cache 构建没有 VCS 信息，但模块版本始终可用。
func EffectiveVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	v := info.Main.Version
	if v == "" || v == "(devel)" {
		return ""
	}
	return v
}

func buildInfoSetting(key string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == key {
			return s.Value
		}
	}
	return ""
}

// parsePseudoVersion 解析 Go 伪版本 v0.0.0-20060102150405-<12位十六进制SHA>，
// 返回 7 位短 SHA 与 RFC3339 提交时间；非伪版本或解析失败返回空串。
func parsePseudoVersion(v string) (sha, commitTime string) {
	i := strings.LastIndex(v, "-")
	if i < 0 {
		return "", ""
	}
	shaPart := v[i+1:]
	if len(shaPart) != 12 {
		return "", ""
	}
	for _, r := range shaPart {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return "", ""
		}
	}
	j := strings.LastIndex(v[:i], "-")
	if j < 0 {
		return "", ""
	}
	ts := v[j+1 : i]
	if len(ts) != 14 {
		return "", ""
	}
	t, err := time.Parse("20060102150405", ts)
	if err != nil {
		return "", ""
	}
	return shaPart[:7], t.UTC().Format(time.RFC3339)
}

// semverLess 比较两个 vX.Y.Z[-pre] 语义版本，a 低于 b 时返回 true。
// 数字段缺失按 0；同版本号时正式版高于预发布版，预发布标识按字典序。
func semverLess(a, b string) bool {
	ab, ap := splitSemver(a)
	bb, bp := splitSemver(b)
	for i := 0; i < 3; i++ {
		if ab[i] != bb[i] {
			return ab[i] < bb[i]
		}
	}
	if ap == bp || ap == "" {
		return false
	}
	if bp == "" {
		return true
	}
	return ap < bp
}

func splitSemver(v string) ([3]int, string) {
	v = strings.TrimPrefix(v, "v")
	pre := ""
	if i := strings.Index(v, "-"); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	var nums [3]int
	for i, part := range strings.SplitN(v, ".", 3) {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			n = 0
		}
		nums[i] = n
	}
	return nums, pre
}

// maxSemver 返回列表中最高的语义版本（要求 v 前缀），忽略无法解析的项；
// 全部无效时返回空串。
func maxSemver(list []string) string {
	best := ""
	for _, v := range list {
		if !strings.HasPrefix(v, "v") {
			continue
		}
		if best == "" || semverLess(best, v) {
			best = v
		}
	}
	return best
}

// checkURL 是版本检查接口，返回最新 commit 信息。
const checkURL = "https://api.github.com/repos/pdxrlj/gt/commits/master"
