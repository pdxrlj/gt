package gt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateProject(t *testing.T) {
	dir := t.TempDir()
	opts, err := NewProject("demo-api")
	if err != nil {
		t.Fatal(err)
	}
	opts.Output = dir
	opts.Tidy = false
	if err := Generate(&opts); err != nil {
		t.Fatal(err)
	}

	files := []string{
		"go.mod",
		"main.go",
		"Makefile",
		".gitignore",
		".env.example",
		"config/config.go",
		"config/app.base.yaml",
		"framework/config/config.go",
		"framework/httpx/base.go",
		"framework/logx/logx.go",
		"server/http/server.go",
		"server/http/hello/api.go",
		"server/http/hello/handler.go",
		"server/http/hello/handler_test.go",
		"server/http/hello/hello.dto.go",
		"server/http/hello/hello.go",
	}
	for _, file := range files {
		if _, err := os.Stat(filepath.Join(opts.Target, filepath.FromSlash(file))); err != nil {
			t.Errorf("missing generated file %s: %v", file, err)
		}
	}

	assertContains(t, filepath.Join(opts.Target, "go.mod"), "module demo-api")
	assertContains(t, filepath.Join(opts.Target, "main.go"), `"demo-api/framework/httpx"`)
	assertContains(t, filepath.Join(opts.Target, "main.go"), `"demo-api/framework/logx"`)
	assertContains(t, filepath.Join(opts.Target, "framework", "httpx", "base.go"), `"demo-api/framework/logx"`)
	assertNotContains(t, filepath.Join(opts.Target, "framework", "httpx", "base.go"), `"github.com/pdxrlj/gt_template/framework/`)
	assertContains(t, filepath.Join(opts.Target, ".gitignore"), "/demo-api")
	assertContains(t, filepath.Join(opts.Target, "config", "app.base.yaml"), "port: ${APP_PORT:8080}")
	assertContains(t, filepath.Join(opts.Target, "config", "config.go"), `config:"name"`)
	assertContains(t, filepath.Join(opts.Target, "server", "http", "server.go"), "httpx.Health")
	assertContains(t, filepath.Join(opts.Target, "server", "http", "hello", "handler.go"), "httpx.ErrConflict")

	if err := Generate(&opts); err == nil {
		t.Fatal("second generation into non-empty dir must fail")
	}
}

func TestGenerateRejectsInvalidName(t *testing.T) {
	if _, err := NewProject("1demo"); err == nil {
		t.Fatal("invalid project name accepted")
	}
	if _, err := NewProject("../demo"); err == nil {
		t.Fatal("path traversal accepted")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func assertContains(t *testing.T, path, want string) {
	t.Helper()
	if got := readFile(t, path); !strings.Contains(got, want) {
		t.Fatalf("%s does not contain %q", path, want)
	}
}

func assertNotContains(t *testing.T, path, unwanted string) {
	t.Helper()
	if got := readFile(t, path); strings.Contains(got, unwanted) {
		t.Fatalf("%s still contains %q", path, unwanted)
	}
}
