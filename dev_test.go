package gt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevRejectsNonGoProject(t *testing.T) {
	dir := t.TempDir()
	if err := Dev(DevOptions{Path: dir}); err == nil {
		t.Fatal("非 Go 项目应报错")
	}
}

func TestDevRejectsMissingMain(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Dev(DevOptions{Path: dir})
	if err == nil || !strings.Contains(err.Error(), "main.go") {
		t.Fatalf("err = %v", err)
	}
}

func TestDevTarget(t *testing.T) {
	t.Run("旧结构根目录入口", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := devTarget(dir)
		if err != nil || got != "." {
			t.Fatalf("target=%q err=%v", got, err)
		}
	})

	t.Run("新结构 cmd/app 入口", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "cmd", "app", "main.go")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package main"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := devTarget(dir)
		if err != nil || got != "./cmd/app" {
			t.Fatalf("target=%q err=%v", got, err)
		}
	})

	t.Run("多个入口需显式指定", func(t *testing.T) {
		dir := t.TempDir()
		for _, name := range []string{"app", "worker"} {
			path := filepath.Join(dir, "cmd", name, "main.go")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("package main"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := devTarget(dir); err == nil || !strings.Contains(err.Error(), "-main") {
			t.Fatalf("err=%v", err)
		}
	})
}

func TestScanSources(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"main.go", "config/app.yaml", ".env", "go.mod",
		"server/http/handler.go", "README.md", ".gt-backup/old.go",
	}
	for _, rel := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := scanSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"main.go", "config/app.yaml", ".env", "go.mod", "server/http/handler.go"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("未监听 %s: %+v", want, got)
		}
	}
	for _, unwanted := range []string{"README.md", ".gt-backup/old.go"} {
		if _, ok := got[unwanted]; ok {
			t.Fatalf("不应监听 %s", unwanted)
		}
	}
}

func TestSourcesChanged(t *testing.T) {
	a := map[string]int64{"main.go": 1, "go.mod": 2}
	if sourcesChanged(a, map[string]int64{"main.go": 1, "go.mod": 2}) {
		t.Fatal("相同快照不应判定为变化")
	}
	if !sourcesChanged(a, map[string]int64{"main.go": 3, "go.mod": 2}) {
		t.Fatal("内容变化未检出")
	}
	if !sourcesChanged(a, map[string]int64{"main.go": 1, "go.mod": 2, "new.go": 1}) {
		t.Fatal("新增文件未检出")
	}
	if !sourcesChanged(a, map[string]int64{"main.go": 1}) {
		t.Fatal("删除文件未检出")
	}
}
