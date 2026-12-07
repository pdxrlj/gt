package gt

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// checkInterval 是两次版本检查的最小间隔。
const checkInterval = 24 * time.Hour

// checkTimeout 是网络请求超时，避免拖慢命令启动。
const checkTimeout = 2 * time.Second

type checkCache struct {
	CheckedAt     time.Time `json:"checked_at"`
	RemoteSHA     string    `json:"remote_sha"`
	RemoteDate    string    `json:"remote_date"`
	RemoteVersion string    `json:"remote_version"`
}

type githubCommit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Committer struct {
			Date string `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

// UpdateNotice 描述一次版本检查结果。
// commit 比对模式填 SHA 字段；版本号比对模式（go install pkg@tag 构建）填 Version 字段。
type UpdateNotice struct {
	RemoteSHA      string
	RemoteDate     string
	CurrentSHA     string
	RemoteVersion  string
	CurrentVersion string
	Available      bool
}

// CheckUpdate 检查是否有新版本。网络失败、无 commit 信息、用户关闭时静默返回 nil。
// 结果缓存在用户目录，24 小时内不重复请求。
// 无 commit 信息的构建（go install pkg@tag）退化为版本号比对，见 checkUpdateByVersion。
func CheckUpdate() *UpdateNotice {
	if strings.EqualFold(os.Getenv("GT_NO_UPDATE_CHECK"), "1") ||
		strings.EqualFold(os.Getenv("GT_NO_UPDATE_CHECK"), "true") {
		return nil
	}
	current := EffectiveCommit()
	if current == "" {
		// go install pkg@tag 构建没有 commit 信息（module cache 无 VCS 元数据），
		// 按模块版本号比对，让这类安装也能收到升级提示。
		return checkUpdateByVersion()
	}

	cachePath := updateCachePath()
	cache := loadCheckCache(cachePath)
	if cache != nil && time.Since(cache.CheckedAt) < checkInterval && cache.RemoteSHA != "" {
		return noticeFromCache(cache, current)
	}
	if cache == nil {
		cache = &checkCache{}
	}

	notice, ok := fetchUpdate(current)
	now := time.Now()
	if !ok {
		// 网络失败不更新缓存，下次启动立即重试。
		return nil
	}
	cache.CheckedAt = now
	cache.RemoteSHA = notice.RemoteSHA
	cache.RemoteDate = notice.RemoteDate
	saveCheckCache(cachePath, cache)
	return notice
}

func noticeFromCache(cache *checkCache, current string) *UpdateNotice {
	if cache.RemoteSHA == "" || sameCommit(cache.RemoteSHA, current) {
		return nil
	}
	// 缓存的远程提交可能已经过时：刚推送完新提交、或本机领先于远程时，
	// 缓存里的旧 SHA 与本地不同不代表有新版本。与 fetchUpdate 保持一致：
	// 本地提交时间更新时不提示，避免"刚推送完反而提示升级"的误报。
	if localAfterRemote(EffectiveCommitTime(), cache.RemoteDate) {
		return nil
	}
	return &UpdateNotice{
		RemoteSHA:  cache.RemoteSHA,
		RemoteDate: cache.RemoteDate,
		CurrentSHA: current,
		Available:  true,
	}
}

// checkUpdateByVersion 在无 commit 信息时按语义版本号比对（go install pkg@tag 构建）。
func checkUpdateByVersion() *UpdateNotice {
	current := EffectiveVersion()
	if current == "" {
		current = "v" + Version
	}
	if _, ts := parsePseudoVersion(current); ts != "" {
		return nil // 伪版本构建应走 commit 比对，此处兜底不提示
	}
	cachePath := updateCachePath()
	cache := loadCheckCache(cachePath)
	if cache != nil && time.Since(cache.CheckedAt) < checkInterval && cache.RemoteVersion != "" {
		return noticeFromVersions(cache.RemoteVersion, current)
	}
	if cache == nil {
		cache = &checkCache{}
	}
	latest, ok := fetchLatestVersion()
	if !ok {
		return nil
	}
	cache.CheckedAt = time.Now()
	cache.RemoteVersion = latest
	saveCheckCache(cachePath, cache)
	return noticeFromVersions(latest, current)
}

// noticeFromVersions 按语义版本比对；远程不高于当前版本时不提示。
func noticeFromVersions(remote, current string) *UpdateNotice {
	if remote == "" || !semverLess(current, remote) {
		return nil
	}
	return &UpdateNotice{
		RemoteVersion:  remote,
		CurrentVersion: current,
		Available:      true,
	}
}

// fetchUpdate 请求 GitHub API。ok 表示请求成功，notice.Available 表示远程更新。
func fetchUpdate(current string) (*UpdateNotice, bool) {
	client := &http.Client{Timeout: checkTimeout}
	resp, err := client.Get(checkURL)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, false
	}
	var commit githubCommit
	if err := json.Unmarshal(body, &commit); err != nil || commit.SHA == "" {
		return nil, false
	}
	notice := &UpdateNotice{
		RemoteSHA:  commit.SHA,
		RemoteDate: commit.Commit.Committer.Date,
		CurrentSHA: current,
		Available:  false,
	}
	if sameCommit(commit.SHA, current) {
		return notice, true
	}
	// GitHub API 有 CDN 缓存，刚推送完可能拿到旧 commit。
	// 用构建时注入（或 build info）的提交时间兜底：本地更新就不提示，避免刚升级完反而收到升级提示。
	if localAfterRemote(EffectiveCommitTime(), commit.Commit.Committer.Date) {
		// API 返回的是旧 commit（CDN 延迟），不要把它写进缓存，
		// 否则接下来 24 小时都会拿旧 SHA 判断，造成持续误报。
		return nil, false
	}
	notice.Available = true
	return notice, true
}

// localAfterRemote 比较本地与远端提交时间，仅当两者都能解析时才判断。
func localAfterRemote(local, remote string) bool {
	if local == "" || remote == "" {
		return false
	}
	l, err := time.Parse(time.RFC3339, local)
	if err != nil {
		return false
	}
	r, err := time.Parse(time.RFC3339, remote)
	if err != nil {
		return false
	}
	return l.After(r)
}

// sameCommit 支持完整 SHA 与短 SHA 混用：只要一方是另一方的前缀就视为同一提交。
func sameCommit(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

// tagURL 列出仓库全部 tag，供无 commit 信息构建做版本号比对。
const tagURL = "https://api.github.com/repos/pdxrlj/gt/tags?per_page=100"

// fetchLatestVersion 请求 GitHub API 取最高的语义版本 tag。
func fetchLatestVersion() (string, bool) {
	client := &http.Client{Timeout: checkTimeout}
	resp, err := client.Get(tagURL)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", false
	}
	var tags []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &tags); err != nil {
		return "", false
	}
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	latest := maxSemver(names)
	if latest == "" {
		return "", false
	}
	return latest, true
}

// FormatNotice 返回给终端的升级提示。
func (n *UpdateNotice) FormatNotice() string {
	if n == nil || !n.Available {
		return ""
	}
	if n.CurrentSHA == "" {
		// go install pkg@tag 构建：无 commit 信息，按版本号提示
		return fmt.Sprintf("提示: 发现新版本 %s（当前 %s）。运行 go install github.com/pdxrlj/gt/cmd/gt@latest 或 gt upgrade 更新。",
			n.RemoteVersion, n.CurrentVersion)
	}
	short := n.RemoteSHA
	if len(short) > 7 {
		short = short[:7]
	}
	date := n.RemoteDate
	if len(date) >= 10 {
		date = date[:10]
	}
	return fmt.Sprintf("提示: 发现新版本 (%s, %s)，当前 %s。运行 gt upgrade 更新。", short, date, shortOf(n.CurrentSHA))
}

func shortOf(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func updateCachePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), ".gt-update-check.json")
	}
	return filepath.Join(home, ".gt", "update-check.json")
}

func loadCheckCache(path string) *checkCache {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var c checkCache
	if err := json.Unmarshal(data, &c); err != nil {
		return nil
	}
	return &c
}

func saveCheckCache(path string, c *checkCache) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	data, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}
