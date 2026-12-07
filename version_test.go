package gt

import "testing"

func TestParsePseudoVersion(t *testing.T) {
	sha, ts := parsePseudoVersion("v0.0.0-20261207115500-bb0f399fcf3c")
	if sha != "bb0f399" {
		t.Fatalf("sha = %q", sha)
	}
	if ts != "2026-12-07T11:55:00Z" {
		t.Fatalf("time = %q", ts)
	}
	for _, v := range []string{"", "v1.1.0", "v1.2.0-rc.1", "v0.0.0-20261207115500-zzzzzzzzzzzz", "v0.0.0-202612071155-bb0f399fcf3c"} {
		if sha, ts := parsePseudoVersion(v); sha != "" || ts != "" {
			t.Fatalf("parsePseudoVersion(%q) = %q, %q，应为空", v, sha, ts)
		}
	}
}

func TestSemverLess(t *testing.T) {
	less := [][2]string{
		{"v1.1.0", "v1.2.0"},
		{"v1.9.0", "v1.10.0"},
		{"v0.1.0", "v1.1.0"},
		{"v1.1.0-rc.1", "v1.1.0"},
		{"v1.1.0", "v2.0.0"},
		{"1.1.0", "v1.1.1"}, // 缺 v 前缀也可比较
	}
	for _, c := range less {
		if !semverLess(c[0], c[1]) {
			t.Fatalf("%s 应小于 %s", c[0], c[1])
		}
		if semverLess(c[1], c[0]) {
			t.Fatalf("%s 不应小于 %s", c[1], c[0])
		}
	}
	if semverLess("v1.1.0", "v1.1.0") {
		t.Fatal("相同版本不应更小")
	}
}

func TestMaxSemver(t *testing.T) {
	if got := maxSemver([]string{"v0.1.0", "v1.1.0", "garbage", "v1.10.0"}); got != "v1.10.0" {
		t.Fatalf("maxSemver = %q", got)
	}
	if got := maxSemver([]string{"", "x", "1.2.3"}); got != "" {
		t.Fatalf("无 v 前缀应忽略，得到 %q", got)
	}
}
