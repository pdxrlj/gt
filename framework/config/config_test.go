package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type appConfig struct {
	Name  string   `config:"name"`
	Port  int      `config:"port"`
	Debug bool     `config:"debug"`
	Tags  []string `config:"tags"`
}

type serverConfig struct {
	Addr    string        `config:"addr"`
	Timeout time.Duration `config:"timeout"`
}

type testConfig struct {
	App    appConfig    `config:"app"`
	Server serverConfig `config:"server"`
	Log    struct {
		Level string `config:"level"`
	} `config:"log"`
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMergesInOrderWithPrefixSuffixAndEnv(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "APP_NAME=demo\nAPP.PORT=9090\nLOG.LEVEL=debug\n")
	writeFile(t, filepath.Join(dir, "app.base.yaml"), `
app:
  name: ${APP_NAME}
  port: ${APP_PORT}
  debug: false
  tags:
    - a
server:
  addr: ":8080"
  timeout: 2s
`)
	writeFile(t, filepath.Join(dir, "app.dev.yaml"), `
app:
  debug: true
  port: 7777
server:
  timeout: 3s
`)
	writeFile(t, filepath.Join(dir, "app.local.yaml"), `
app:
  name: local-${APP_NAME}
`)

	t.Cleanup(func() {
		_ = os.Unsetenv("APP_NAME")
		_ = os.Unsetenv("APP_PORT")
		_ = os.Unsetenv("LOG_LEVEL")
	})

	var cfg testConfig
	err := Load(&cfg,
		WithDir(dir),
		WithPrefix("app."),
		WithSuffix(".yaml"),
		WithNames("base", "dev", "local"),
		WithEnvFiles(filepath.Join(dir, ".env")),
	)
	if err != nil {
		t.Fatal(err)
	}

	// APP_NAME/APP.PORT 来自 .env，覆盖 YAML 中的值；env 路径大小写与下划线不敏感。
	if cfg.App.Name != "demo" || cfg.App.Port != 9090 || !cfg.App.Debug {
		t.Fatalf("app = %+v", cfg.App)
	}
	if !reflect.DeepEqual(cfg.App.Tags, []string{"a"}) {
		t.Fatalf("tags = %v", cfg.App.Tags)
	}
	if cfg.Server.Addr != ":8080" || cfg.Server.Timeout != 3*time.Second {
		t.Fatalf("server = %+v", cfg.Server)
	}
	if cfg.Log.Level != "debug" {
		t.Fatalf("log = %+v", cfg.Log)
	}
	if os.Getenv("APP_NAME") != "demo" {
		t.Fatalf("APP_NAME = %q", os.Getenv("APP_NAME"))
	}
}

func TestScanByPrefixAndSuffix(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.a.yaml"), "app:\n  name: a\n")
	writeFile(t, filepath.Join(dir, "app.b.yaml"), "app:\n  name: b\n  port: 1234\n")
	writeFile(t, filepath.Join(dir, "other.yaml"), "app:\n  name: ignored\n")

	var cfg testConfig
	if err := Load(&cfg, WithDir(dir), WithPrefix("app."), WithSuffix(".yaml"), WithoutEnv()); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "b" || cfg.App.Port != 1234 {
		t.Fatalf("cfg = %+v", cfg.App)
	}
}

func TestExplicitFilesKeepOrder(t *testing.T) {
	dir := t.TempDir()
	b := filepath.Join(dir, "b.yaml")
	a := filepath.Join(dir, "a.yaml")
	writeFile(t, b, "app:\n  name: b\n  port: 1234\n")
	writeFile(t, a, "app:\n  name: a\n")

	var cfg testConfig
	if err := Load(&cfg, WithFiles(b, a), WithoutEnv()); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "a" || cfg.App.Port != 1234 {
		t.Fatalf("cfg = %+v", cfg.App)
	}
}

func TestEnvFileWinsOverOSEnv(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "APP_NAME=from-file\n")
	writeFile(t, filepath.Join(dir, "app.yaml"), "app:\n  name: ${APP_NAME}\n")
	t.Setenv("APP_NAME", "from-os")

	var cfg testConfig
	if err := Load(&cfg, WithFiles(filepath.Join(dir, "app.yaml")), WithEnvFiles(filepath.Join(dir, ".env"))); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "from-file" {
		t.Fatalf("name = %q", cfg.App.Name)
	}
	if os.Getenv("APP_NAME") != "from-file" {
		t.Fatalf("APP_NAME = %q", os.Getenv("APP_NAME"))
	}
}

func TestEnvFilesMergeInOrder(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, ".env")
	second := filepath.Join(dir, ".env.local")
	writeFile(t, first, "APP.PORT=1000\n")
	writeFile(t, second, "APP.PORT=2000\n")
	yaml := filepath.Join(dir, "app.yaml")
	writeFile(t, yaml, "app:\n  name: base\n  port: 3000\n")
	t.Cleanup(func() { _ = os.Unsetenv("APP_PORT") })

	var cfg testConfig
	if err := Load(&cfg, WithFiles(yaml), WithEnvFiles(first, second)); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Port != 2000 {
		t.Fatalf("port = %d, want 2000 (last env file wins)", cfg.App.Port)
	}
}

func TestWithoutEnvAsConfigOnlyExpands(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "APP_PORT=1000\n")
	yaml := filepath.Join(dir, "app.yaml")
	writeFile(t, yaml, "app:\n  name: ${APP_PORT}\n  port: 3000\n")
	t.Cleanup(func() { _ = os.Unsetenv("APP_PORT") })

	var cfg testConfig
	if err := Load(&cfg, WithFiles(yaml), WithEnvFiles(filepath.Join(dir, ".env")), WithoutEnvAsConfig()); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "1000" || cfg.App.Port != 3000 {
		t.Fatalf("cfg = %+v", cfg.App)
	}
	if os.Getenv("APP_PORT") != "1000" {
		t.Fatalf("APP_PORT = %q", os.Getenv("APP_PORT"))
	}
}

func TestSystemEnvMergedAndEnvFileWins(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.yaml"), "app:\n  name: base\n  port: 3000\n  debug: false\n")
	writeFile(t, filepath.Join(dir, ".env"), "APP_PORT=4000\n")
	t.Setenv("APP_NAME", "from-os")
	t.Setenv("APP_DEBUG", "true")

	var cfg testConfig
	if err := Load(&cfg, WithFiles(filepath.Join(dir, "app.yaml")), WithEnvFiles(filepath.Join(dir, ".env"))); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "from-os" || !cfg.App.Debug {
		t.Fatalf("系统环境变量未合并: %+v", cfg.App)
	}
	if cfg.App.Port != 4000 {
		t.Fatalf("port = %d, want 4000（.env 应覆盖系统环境变量）", cfg.App.Port)
	}
}

func TestWithoutSystemEnv(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.yaml"), "app:\n  name: base\n")
	t.Setenv("APP_NAME", "from-os")

	var cfg testConfig
	if err := Load(&cfg, WithFiles(filepath.Join(dir, "app.yaml")), WithEnvFiles(filepath.Join(dir, "missing.env")), WithoutSystemEnv()); err != nil {
		t.Fatal(err)
	}
	if cfg.App.Name != "base" {
		t.Fatalf("name = %q, want base", cfg.App.Name)
	}
}

func TestAllowMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	var cfg testConfig
	if err := Load(&cfg, WithFiles(missing), WithoutEnv()); err == nil {
		t.Fatal("missing file should fail by default")
	}
	if err := Load(&cfg, WithFiles(missing), WithoutEnv(), WithAllowMissing(true)); err != nil {
		t.Fatalf("allow missing: %v", err)
	}
}
