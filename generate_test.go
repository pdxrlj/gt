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
		"cmd/app/main.go",
		"Makefile",
		"README.md",
		".editorconfig",
		".gitignore",
		".env.example",
		"Dockerfile",
		"air.toml",
		"internal/app/app.go",
		"internal/config/config.go",
		"config/app.base.yaml",
		"internal/domain/hello/entity.go",
		"internal/domain/hello/repository.go",
		"internal/domain/hello/service.go",
		"internal/application/hello/usecase.go",
		"internal/infrastructure/persistence/hello/memory.go",
		"internal/interfaces/http/server.go",
		"internal/interfaces/http/hello/dto.go",
		"internal/interfaces/http/hello/handler.go",
		"internal/interfaces/http/hello/handler_test.go",
		"internal/framework/config/config.go",
		"internal/framework/httpx/base.go",
		"internal/framework/logx/logx.go",
	}
	for _, file := range files {
		if _, err := os.Stat(filepath.Join(opts.Target, filepath.FromSlash(file))); err != nil {
			t.Errorf("missing generated file %s: %v", file, err)
		}
	}

	assertContains(t, filepath.Join(opts.Target, "go.mod"), "module demo-api")
	assertContains(t, filepath.Join(opts.Target, "cmd", "app", "main.go"), `"demo-api/internal/app"`)
	assertContains(t, filepath.Join(opts.Target, "internal", "app", "app.go"), `"demo-api/internal/framework/httpx"`)
	assertContains(t, filepath.Join(opts.Target, "internal", "framework", "httpx", "base.go"), `"demo-api/internal/framework/logx"`)
	assertNotContains(t, filepath.Join(opts.Target, "internal", "framework", "httpx", "base.go"), `"github.com/pdxrlj/gt/framework/`)
	assertContains(t, filepath.Join(opts.Target, ".gitignore"), "/demo-api")
	assertContains(t, filepath.Join(opts.Target, "config", "app.base.yaml"), "port: ${APP_PORT:8080}")
	assertContains(t, filepath.Join(opts.Target, "internal", "config", "config.go"), `config:"name"`)
	assertContains(t, filepath.Join(opts.Target, "internal", "interfaces", "http", "server.go"), "httpx.Health")
	assertContains(t, filepath.Join(opts.Target, "internal", "interfaces", "http", "hello", "handler.go"), "httpx.ErrBadRequest")

	// 框架的 *_test.go 不应混入生成项目。
	for _, file := range []string{
		"internal/framework/httpx/base_test.go",
		"internal/framework/logx/logx_test.go",
		"internal/framework/config/config_test.go",
	} {
		if _, err := os.Stat(filepath.Join(opts.Target, filepath.FromSlash(file))); err == nil {
			t.Errorf("框架测试文件不应生成: %s", file)
		}
	}

	// 硬断言：生成项目里不得残留本工具的模块路径（import 替换必须全部生效）。
	if err := filepath.WalkDir(opts.Target, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "github.com/pdxrlj/gt") {
			t.Errorf("%s 残留工具模块路径 github.com/pdxrlj/gt", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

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
