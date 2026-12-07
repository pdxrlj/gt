package gt

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateNoticeFormat(t *testing.T) {
	n := &UpdateNotice{
		RemoteSHA:  "abcdef1234567890",
		RemoteDate: "2026-12-07T09:33:54Z",
		CurrentSHA: "1234567aaaaaaa",
		Available:  true,
	}
	got := n.FormatNotice()
	for _, want := range []string{"abcdef1", "2026-12-07", "1234567", "gt upgrade"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notice %q 缺少 %q", got, want)
		}
	}
}

func TestNoticeFromCache(t *testing.T) {
	if noticeFromCache(&checkCache{RemoteSHA: "1234567"}, "1234567") != nil {
		t.Fatal("相同 commit 不应提示")
	}
	if noticeFromCache(&checkCache{RemoteSHA: "abcdef1"}, "1234567") == nil {
		t.Fatal("不同 commit 应提示")
	}
}

func TestNoticeFromCacheSkipsStaleRemote(t *testing.T) {
	old := CommitTime
	CommitTime = "2026-12-07T20:00:00+08:00"
	t.Cleanup(func() { CommitTime = old })

	// 缓存的远程提交比本地旧（例如刚推送完新提交，缓存还停留在旧 SHA），
	// SHA 不同但不应提示升级。
	if noticeFromCache(&checkCache{RemoteSHA: "oldsha1", RemoteDate: "2026-12-07T10:00:00Z"}, "newsha1") != nil {
		t.Fatal("缓存的远程提交比本地旧时不应提示")
	}
	// 缓存的远程提交比本地新，正常提示。
	if noticeFromCache(&checkCache{RemoteSHA: "newer12", RemoteDate: "2026-12-08T10:00:00Z"}, "newsha1") == nil {
		t.Fatal("缓存的远程提交比本地新时应提示")
	}
}

func TestNoticeFromVersions(t *testing.T) {
	if noticeFromVersions("v1.1.0", "v1.1.0") != nil {
		t.Fatal("相同版本不应提示")
	}
	if noticeFromVersions("v1.0.0", "v1.1.0") != nil {
		t.Fatal("远程更旧不应提示")
	}
	n := noticeFromVersions("v1.2.0", "v1.1.0")
	if n == nil || !n.Available {
		t.Fatal("远程更新应提示")
	}
	got := n.FormatNotice()
	for _, want := range []string{"v1.2.0", "v1.1.0", "go install github.com/pdxrlj/gt/cmd/gt@latest", "gt upgrade"} {
		if !strings.Contains(got, want) {
			t.Fatalf("notice %q 缺少 %q", got, want)
		}
	}
}

func TestEffectiveCommitPrefersInjected(t *testing.T) {
	old := Commit
	Commit = "abcdef0"
	t.Cleanup(func() { Commit = old })
	if got := EffectiveCommit(); got != "abcdef0" {
		t.Fatalf("注入值应优先，得到 %q", got)
	}
}

func TestCheckCacheRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	want := &checkCache{
		CheckedAt:     time.Now().Truncate(time.Second),
		RemoteSHA:     "abcdef1",
		RemoteDate:    "2026-12-07T09:33:54Z",
		RemoteVersion: "v1.2.0",
	}
	saveCheckCache(path, want)
	got := loadCheckCache(path)
	if got == nil || got.RemoteSHA != want.RemoteSHA || got.RemoteDate != want.RemoteDate || got.RemoteVersion != want.RemoteVersion {
		t.Fatalf("cache = %+v", got)
	}
}

func TestCheckUpdateDisabled(t *testing.T) {
	t.Setenv("GT_NO_UPDATE_CHECK", "1")
	if got := CheckUpdate(); got != nil {
		t.Fatalf("关闭后仍返回提示: %+v", got)
	}
}

func TestCacheJSONUsesExpectedFields(t *testing.T) {
	data, err := json.Marshal(&checkCache{RemoteSHA: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "remote_sha") {
		t.Fatalf("cache json = %s", string(data))
	}
}
