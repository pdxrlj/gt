// Package config 提供按指定顺序加载、深度合并的配置读取器。
//
// 约定：
//   - 结构体字段使用 `config:"name"` 标签（由 mapstructure 解码）。
//   - YAML 文件按顺序合并，后加载的文件覆盖先加载的文件；嵌套 map 递归合并。
//   - .env 文件最先加载，且优先级最高：覆盖系统同名环境变量，并在 YAML 合并完成后
//     再次写入配置；同时供 ${VAR} / ${VAR:default} 展开。
//   - 优先级：YAML < 系统环境变量 < .env。系统环境变量与 .env 使用同一套 key 映射规则，
//     容器部署时可直接用 APP_PORT、DATABASE_DEFAULT_HOST 覆盖 YAML；单段系统变量
//     （如 PATH、HOME）不参与合并，可用 WithoutSystemEnv 整体关闭。
//   - env key 映射到配置路径时大小写不敏感，delimiter 和 "_" 都会转成 "."：
//     APP.PORT=8080 与 APP_PORT=8080 都对应 app.port。
//   - 文件前缀/后缀只用于按名称扫描；WithFiles 传入的是完整路径，不受前后缀影响。
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/go-viper/mapstructure/v2"
	"go.yaml.in/yaml/v3"
)

// Option 配置 Loader 的选项。
type Option func(*Loader)

// Loader 配置加载器。
type Loader struct {
	dir          string
	prefix       string
	suffix       string
	names        []string
	files        []string
	envFiles     []string
	envAsConfig  bool
	systemEnv    bool
	expandEnv    bool
	allowMissing bool
	delimiter    string
}

// New 创建加载器，默认读取 ./config 下以 .yaml 结尾的文件，并加载 .env。
func New(opts ...Option) *Loader {
	l := &Loader{
		dir:         "config",
		suffix:      ".yaml",
		envFiles:    []string{".env"},
		envAsConfig: true,
		systemEnv:   true,
		expandEnv:   true,
		delimiter:   ".",
	}
	for _, opt := range opts {
		if opt != nil {
			opt(l)
		}
	}
	return l
}

// Load 是 New(opts...).Load(out) 的便捷写法。
func Load(out any, opts ...Option) error {
	return New(opts...).Load(out)
}

// WithDir 设置按名称扫描配置文件的目录。
func WithDir(dir string) Option {
	return func(l *Loader) { l.dir = dir }
}

// WithPrefix 设置文件名前缀，例如 "app." 会匹配 app.base.yaml。
func WithPrefix(prefix string) Option {
	return func(l *Loader) { l.prefix = prefix }
}

// WithSuffix 设置文件名后缀，默认 ".yaml"。
func WithSuffix(suffix string) Option {
	return func(l *Loader) { l.suffix = suffix }
}

// WithNames 按给定顺序读取 base+name+suffix 文件，忽略目录扫描。
func WithNames(names ...string) Option {
	return func(l *Loader) { l.names = append([]string(nil), names...) }
}

// WithFiles 直接按给定顺序读取完整路径；此时 prefix/suffix/names 均被忽略。
func WithFiles(files ...string) Option {
	return func(l *Loader) { l.files = append([]string(nil), files...) }
}

// WithEnvFiles 按顺序读取 env 文件，默认 ".env"。
func WithEnvFiles(files ...string) Option {
	return func(l *Loader) { l.envFiles = append([]string(nil), files...) }
}

// WithoutEnv 不读取任何 env 文件。
func WithoutEnv() Option {
	return func(l *Loader) {
		l.envFiles = nil
		l.envAsConfig = false
	}
}

// WithoutEnvAsConfig 只把 env 用于 ${VAR} 展开，不合并进配置结构体。
func WithoutEnvAsConfig() Option {
	return func(l *Loader) { l.envAsConfig = false }
}

// WithoutSystemEnv 不把进程环境变量合并进配置（.env 文件仍会合并）。
// 默认会把至少两段的环境变量按同样的规则映射为配置路径，
// 方便容器部署时用 APP_PORT、DATABASE_DEFAULT_HOST 这类变量覆盖 YAML。
func WithoutSystemEnv() Option {
	return func(l *Loader) { l.systemEnv = false }
}

// WithoutExpandEnv 关闭 YAML 中的 ${VAR} 展开。
func WithoutExpandEnv() Option {
	return func(l *Loader) { l.expandEnv = false }
}

// WithAllowMissing 允许配置文件不存在时跳过。
func WithAllowMissing(allow bool) Option {
	return func(l *Loader) { l.allowMissing = allow }
}

// WithDelimiter 设置 env key 拆成嵌套配置的分割符，默认 "."。
func WithDelimiter(delimiter string) Option {
	return func(l *Loader) {
		if delimiter != "" {
			l.delimiter = delimiter
		}
	}
}

// Load 按 env → yaml 的顺序加载并合并，最后解码到 out。
func (l *Loader) Load(out any) error {
	rv := reflect.ValueOf(out)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return errors.New("config: out 必须是非 nil 指针")
	}

	sources, err := l.resolveSources()
	if err != nil {
		return err
	}

	// env 先加载到进程环境，保证后续 YAML 中的 ${VAR} 使用 .env 的值。
	// 但 env 到配置的合并延后到 YAML 之后，使 .env 拥有最高优先级。
	var envPairs []envPair
	for _, path := range sources {
		if isEnvFile(path) {
			pairs, err := l.loadEnvFile(path)
			if err != nil {
				return err
			}
			envPairs = append(envPairs, pairs...)
		}
	}

	merged := make(map[string]any)
	for _, path := range sources {
		if !isEnvFile(path) {
			if err := l.loadYAML(path, merged); err != nil {
				return err
			}
		}
	}

	if l.envAsConfig {
		// 优先级：YAML < 系统环境变量 < .env 文件。
		// 系统环境变量只合并至少两段的 key（如 APP_PORT），避免 PATH/HOME 这类
		// 单段系统变量意外命中配置字段。
		if l.systemEnv {
			for _, kv := range os.Environ() {
				key, value, ok := strings.Cut(kv, "=")
				if !ok || key == "" {
					continue
				}
				path := envConfigPath(key, l.delimiter)
				if len(path) < 2 {
					continue
				}
				setPath(merged, path, value)
			}
		}
		// 后加载的 env 文件覆盖先加载的；.env 整体覆盖 YAML 与系统环境变量。
		for _, pair := range envPairs {
			setPath(merged, envConfigPath(pair.key, l.delimiter), pair.value)
		}
	}

	return decode(merged, out)
}

func (l *Loader) resolveSources() ([]string, error) {
	var sources []string
	sources = append(sources, l.envFiles...)

	if len(l.files) > 0 {
		sources = append(sources, l.files...)
		return sources, nil
	}

	if len(l.names) > 0 {
		for _, name := range l.names {
			sources = append(sources, filepath.Join(l.dir, l.prefix+name+l.suffix))
		}
		return sources, nil
	}

	entries, err := os.ReadDir(l.dir)
	if err != nil {
		if os.IsNotExist(err) && l.allowMissing {
			return sources, nil
		}
		return nil, fmt.Errorf("读取配置目录 %s 失败: %w", l.dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || isEnvFile(name) {
			continue
		}
		if l.prefix != "" && !strings.HasPrefix(name, l.prefix) {
			continue
		}
		if l.suffix != "" && !strings.HasSuffix(name, l.suffix) {
			continue
		}
		sources = append(sources, filepath.Join(l.dir, name))
	}
	sort.Strings(sources)
	return sources, nil
}

func (l *Loader) loadYAML(path string, merged map[string]any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) && l.allowMissing {
			return nil
		}
		return fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	content := string(data)
	if l.expandEnv {
		content = expandEnv(content)
	}
	var values map[string]any
	if err := yaml.Unmarshal([]byte(content), &values); err != nil {
		return fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	mergeMap(merged, values)
	return nil
}

func (l *Loader) loadEnvFile(path string) ([]envPair, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		// env 文件默认可选，不因缺失导致启动失败。
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取 env 文件 %s 失败: %w", path, err)
	}

	pairs := parseEnv(string(data))
	for i := range pairs {
		key := strings.ReplaceAll(pairs[i].key, l.delimiter, "_")
		if l.expandEnv {
			pairs[i].value = expandEnv(pairs[i].value)
		}
		// .env 优先级最高：即使系统已有同名变量也覆盖。
		// 多个 env 文件按加载顺序覆盖，最后一个生效。
		if err := os.Setenv(key, pairs[i].value); err != nil {
			return nil, fmt.Errorf("设置环境变量 %s 失败: %w", key, err)
		}
	}
	return pairs, nil
}

func isEnvFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	return base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env")
}

var envPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::([^}]*))?\}`)

func expandEnv(content string) string {
	return envPattern.ReplaceAllStringFunc(content, func(match string) string {
		groups := envPattern.FindStringSubmatch(match)
		if len(groups) < 2 {
			return match
		}
		if value, ok := os.LookupEnv(groups[1]); ok {
			return value
		}
		if len(groups) > 2 {
			return groups[2]
		}
		return match
	})
}

type envPair struct {
	key   string
	value string
}

func parseEnv(content string) []envPair {
	var pairs []envPair
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			first, last := value[0], value[len(value)-1]
			if first == last && (first == '"' || first == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		pairs = append(pairs, envPair{key: key, value: value})
	}
	return pairs
}

// mergeMap 深度合并：子 map 递归合并，其他类型后值覆盖前值。
func mergeMap(dst, src map[string]any) {
	for key, value := range src {
		if srcMap, ok := value.(map[string]any); ok {
			if dstMap, ok := dst[key].(map[string]any); ok {
				mergeMap(dstMap, srcMap)
				continue
			}
		}
		dst[key] = value
	}
}

// envConfigPath 把 env key 归一化为配置路径：大小写不敏感，delimiter 和 "_" 都视为 "."。
func envConfigPath(key, delimiter string) []string {
	normalized := strings.ToLower(key)
	normalized = strings.ReplaceAll(normalized, delimiter, ".")
	normalized = strings.ReplaceAll(normalized, "_", ".")
	raw := strings.Split(normalized, ".")
	parts := make([]string, 0, len(raw))
	for _, part := range raw {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

func setPath(merged map[string]any, parts []string, value any) {
	if len(parts) == 0 {
		return
	}
	current := merged
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}

func decode(values map[string]any, out any) error {
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		TagName:          "config",
		Result:           out,
		WeaklyTypedInput: true,
		Squash:           true,
		DecodeHook:       mapstructure.StringToTimeDurationHookFunc(),
	})
	if err != nil {
		return fmt.Errorf("创建配置解码器失败: %w", err)
	}
	if err := decoder.Decode(values); err != nil {
		return fmt.Errorf("解码配置失败: %w", err)
	}
	return nil
}
