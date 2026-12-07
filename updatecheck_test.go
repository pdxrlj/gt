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
		CheckedAt:  time.Now().Truncate(time.Second),
		RemoteSHA:  "abcdef1",
		RemoteDate: "2026-12-07T09:33:54Z",
	}
	saveCheckCache(path, want)
	got := loadCheckCache(path)
	if got == nil || got.RemoteSHA != want.RemoteSHA || got.RemoteDate != want.RemoteDate {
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
