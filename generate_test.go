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
		"docker-compose.yml",
		"internal/app/app.go",
		"internal/config/config.go",
		"config/app.base.yaml",
		"internal/domain/hello/entity.go",
		"internal/domain/hello/repository.go",
		"internal/domain/hello/service.go",
		"internal/application/hello/usecase.go",
		"internal/infrastructure/persistence/hello/memory.go",
		"internal/infrastructure/persistence/hello/database.go",
		"internal/interfaces/http/server.go",
		"internal/interfaces/http/hello/dto.go",
		"internal/interfaces/http/hello/handler.go",
		"internal/interfaces/http/hello/handler_test.go",
		"internal/framework/config/config.go",
		"internal/framework/database/config.go",
		"internal/framework/database/database.go",
		"internal/framework/database/logger.go",
		"internal/framework/database/mapping.go",
		"internal/framework/database/model.go",
		"internal/framework/database/query.go",
		"internal/framework/database/record.go",
		"internal/framework/database/relation.go",
		"internal/framework/database/tx.go",
		"internal/framework/trace/local.go",
		"internal/framework/trace/otel.go",
		"internal/framework/trace/trace.go",
		"internal/framework/httpx/base.go",
		"internal/framework/logx/logx.go",
		"sql/init.sql",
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
	assertContains(t, filepath.Join(opts.Target, "internal", "interfaces", "http", "hello", "handler.go"), "/hello/history")

	// 数据库配置与使用：config 段、配置结构、app 组装、仓储实现、建表脚本。
	assertContains(t, filepath.Join(opts.Target, "config", "app.base.yaml"), "mysql:")
	assertContains(t, filepath.Join(opts.Target, "config", "app.base.yaml"), "maxConnLifeTime")
	assertContains(t, filepath.Join(opts.Target, "internal", "config", "config.go"), `config:"database"`)
	assertContains(t, filepath.Join(opts.Target, "internal", "app", "app.go"), "database.New")
	assertContains(t, filepath.Join(opts.Target, "internal", "app", "app.go"), "go-sql-driver/mysql")
	assertContains(t, filepath.Join(opts.Target, "internal", "infrastructure", "persistence", "hello", "database.go"), `Model("hello_greeting")`)
	assertContains(t, filepath.Join(opts.Target, "sql", "init.sql"), "CREATE TABLE IF NOT EXISTS hello_greeting")
	assertContains(t, filepath.Join(opts.Target, "README.md"), "## 数据库")
	assertContains(t, filepath.Join(opts.Target, "README.md"), "db.Gorm()")
	assertContains(t, filepath.Join(opts.Target, "README.md"), "HasMany")
	assertContains(t, filepath.Join(opts.Target, "go.mod"), "gorm.io/gorm")
	assertContains(t, filepath.Join(opts.Target, "internal", "framework", "database", "database.go"), "gorm.io/gorm")

	// 链路追踪与统一启动：OpenTelemetry 依赖、trace 初始化、compose 与 Jaeger。
	assertContains(t, filepath.Join(opts.Target, "go.mod"), "go.opentelemetry.io/otel")
	assertContains(t, filepath.Join(opts.Target, "internal", "config", "config.go"), `config:"trace"`)
	assertContains(t, filepath.Join(opts.Target, "internal", "app", "app.go"), "trace.Init")
	assertContains(t, filepath.Join(opts.Target, "internal", "app", "app.go"), "trace.Shutdown")
	assertContains(t, filepath.Join(opts.Target, "config", "app.base.yaml"), "mode: local")
	assertContains(t, filepath.Join(opts.Target, ".env.example"), "TRACE_ENABLED")
	assertContains(t, filepath.Join(opts.Target, "README.md"), "## 链路追踪")
	assertContains(t, filepath.Join(opts.Target, "docker-compose.yml"), "jaegertracing/all-in-one")
	assertContains(t, filepath.Join(opts.Target, "docker-compose.yml"), "TRACE_MODE")
	assertContains(t, filepath.Join(opts.Target, "Makefile"), "docker compose up -d --build")

	// 入口包固定为 cmd/app：Makefile/Dockerfile/air.toml/README 必须与之一致。
	for _, file := range []string{"Makefile", "Dockerfile", "air.toml", "README.md"} {
		content := readFile(t, filepath.Join(opts.Target, file))
		if !strings.Contains(content, "./cmd/app") {
			t.Errorf("%s 应使用 ./cmd/app 入口", file)
		}
		if strings.Contains(content, "./cmd/demo-api") || strings.Contains(content, "cmd/demo-api") {
			t.Errorf("%s 仍指向不存在的 cmd/demo-api", file)
		}
	}
	assertContains(t, filepath.Join(opts.Target, "air.toml"), "./.tmp/demo-api")

	// 框架的 *_test.go 不应混入生成项目。
	for _, file := range []string{
		"internal/framework/httpx/base_test.go",
		"internal/framework/logx/logx_test.go",
		"internal/framework/config/config_test.go",
		"internal/framework/database/database_test.go",
		"internal/framework/database/config_test.go",
		"internal/framework/database/gorm_test.go",
		"internal/framework/database/relation_test.go",
		"internal/framework/trace/trace_test.go",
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
