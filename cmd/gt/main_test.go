package main

import (
	"bytes"
	"strings"
	"testing"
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

func TestValueOr(t *testing.T) {
	if got := valueOr("", "fallback"); got != "fallback" {
		t.Fatalf("空值应回退，得到 %q", got)
	}
	if got := valueOr("abc", "fallback"); got != "abc" {
		t.Fatalf("非空值应原样返回，得到 %q", got)
	}
}
