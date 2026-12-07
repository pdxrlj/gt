package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWriteVersionDetail(t *testing.T) {
	var buf bytes.Buffer
	writeVersionDetail(&buf, "D:/bin/gt.exe")
	got := buf.String()
	for _, want := range []string{
		"提交:", "提交时间:", "源码:", "命令:", "Go:", "D:/bin/gt.exe",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("版本详情缺少 %q:\n%s", want, got)
		}
	}
}

func TestFormatCommitTime(t *testing.T) {
	// 期望值用同样的 Parse+Local+Format 计算，避免测试依赖机器时区。
	for _, in := range []string{"2026-12-07T18:58:03+08:00", "2026-12-07T10:55:54Z"} {
		parsed, err := time.Parse(time.RFC3339, in)
		if err != nil {
			t.Fatal(err)
		}
		want := parsed.Local().Format("2006-01-02 15:04:05.000")
		if got := formatCommitTime(in); got != want {
			t.Errorf("%q: 得到 %q，期望 %q", in, got, want)
		}
	}
	if got := formatCommitTime(""); got != "未知" {
		t.Fatalf("空值应显示未知，得到 %q", got)
	}
	if got := formatCommitTime("not-a-time"); got != "not-a-time" {
		t.Fatalf("无法解析应原样返回，得到 %q", got)
	}
}

func TestValueOr(t *testing.T) {
	if got := valueOr("", "fallback"); got != "fallback" {
		t.Fatalf("空值应回退，得到 %q", got)
	}
	if got := valueOr("abc", "fallback"); got != "abc" {
		t.Fatalf("非空值应原样返回，得到 %q", got)
	}
}
