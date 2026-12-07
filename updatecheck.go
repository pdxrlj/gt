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
	CheckedAt  time.Time `json:"checked_at"`
	RemoteSHA  string    `json:"remote_sha"`
	RemoteDate string    `json:"remote_date"`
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
type UpdateNotice struct {
	RemoteSHA  string
	RemoteDate string
	CurrentSHA string
	Available  bool
}

// CheckUpdate 检查是否有新版本。网络失败、无 commit 信息、用户关闭时静默返回 nil。
// 结果缓存在用户目录，24 小时内不重复请求。
func CheckUpdate() *UpdateNotice {
	if strings.EqualFold(os.Getenv("GT_NO_UPDATE_CHECK"), "1") ||
		strings.EqualFold(os.Getenv("GT_NO_UPDATE_CHECK"), "true") {
		return nil
	}
	current := EffectiveCommit()
	if current == "" {
		return nil // 既无注入也无 build info，无法比对，静默跳过
	}

	cachePath := updateCachePath()
	cache := loadCheckCache(cachePath)
	if cache != nil && time.Since(cache.CheckedAt) < checkInterval {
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
	return &UpdateNotice{
		RemoteSHA:  cache.RemoteSHA,
		RemoteDate: cache.RemoteDate,
		CurrentSHA: current,
		Available:  true,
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
// sameCommit 支持完整 SHA 与短 SHA 混用：只要一方是另一方的前缀就视为同一提交。
func sameCommit(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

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

// FormatNotice 返回给终端的升级提示。
func (n *UpdateNotice) FormatNotice() string {
	if n == nil || !n.Available {
		return ""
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
