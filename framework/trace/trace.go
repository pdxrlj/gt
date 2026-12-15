// Package trace 提供框架统一的链路追踪能力。
//
// 两种运行模式（通过 Config.Mode 选择）：
//   - local：内置轻量链路，不依赖 OpenTelemetry 与外部 Collector，
//     Span 以 trace.span 事件输出到 logx，适合本地开发与轻量部署；
//   - otel：使用 OpenTelemetry SDK，经 OTLP HTTP 导出到 Collector / Jaeger 等后端。
//
// 关闭（Enabled=false）时所有方法都是空操作，不产生额外开销。
package trace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	oteltrace "go.opentelemetry.io/otel/trace"
)

const defaultMaxAttrLen = 2048

// 模式常量。
const (
	ModeLocal = "local"
	ModeOTel  = "otel"
)

// StatusCode 是 Span 状态。
type StatusCode int

const (
	StatusUnset StatusCode = iota
	StatusOK
	StatusError
)

// SpanKind 是 Span 类型。
type SpanKind int

const (
	KindInternal SpanKind = iota
	KindServer
	KindClient
)

func (k SpanKind) String() string {
	switch k {
	case KindServer:
		return "server"
	case KindClient:
		return "client"
	default:
		return "internal"
	}
}

// Config 是链路追踪配置，字段带 config 标签，可直接作为项目配置的一部分。
type Config struct {
	Enabled       bool     `config:"enabled"`       // 是否启用链路追踪
	Mode          string   `config:"mode"`          // local（默认，内置轻量链路）/ otel（OpenTelemetry）
	ServiceName   string   `config:"serviceName"`   // 服务名，默认 app
	Endpoint      string   `config:"endpoint"`      // otel 模式 OTLP HTTP 地址，默认 http://127.0.0.1:4318
	SampleRatio   float64  `config:"sampleRatio"`   // 采样比例 0~1，默认 1
	RecordRequest *bool    `config:"recordRequest"` // 是否记录请求参数，默认 true
	RecordDBArgs  bool     `config:"recordDBArgs"`  // 是否记录 SQL 参数，默认 false
	MaxAttrLen    int      `config:"maxAttrLen"`    // 单个属性最大长度，默认 2048
	RedactKeys    []string `config:"redactKeys"`    // 追加需要脱敏的字段名
}

// runtimeState 是当前生效的追踪状态，通过 atomic.Pointer 无锁读取。
type runtimeState struct {
	enabled  bool
	mode     string
	cfg      Config
	tracer   oteltrace.Tracer
	provider interface{ Shutdown(context.Context) error }
	redact   map[string]bool
}

var active atomic.Pointer[runtimeState]

// Init 按配置初始化链路追踪；Enabled=false 时关闭追踪。
// 重复调用会先关闭旧 Provider 再切换为新配置。
func Init(cfg Config) error {
	cfg = normalizeConfig(cfg)
	if !cfg.Enabled {
		shutdownState(active.Swap(nil))
		return nil
	}
	st := &runtimeState{
		enabled: true,
		mode:    cfg.Mode,
		cfg:     cfg,
		redact:  buildRedact(cfg.RedactKeys),
	}
	switch cfg.Mode {
	case ModeLocal:
		// 内置轻量模式无需额外初始化。
	case ModeOTel:
		provider, tracer, err := newOTelProvider(cfg)
		if err != nil {
			return err
		}
		st.provider = provider
		st.tracer = tracer
	default:
		return fmt.Errorf("trace: 不支持的 mode %q（可选 local / otel）", cfg.Mode)
	}
	shutdownState(active.Swap(st))
	return nil
}

// Shutdown 关闭当前追踪 Provider 并刷新缓冲的 Span；ctx 控制刷新超时。
func Shutdown(ctx context.Context) error {
	state := active.Swap(nil)
	if state == nil || state.provider == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return state.provider.Shutdown(ctx)
}

func shutdownState(state *runtimeState) {
	if state == nil || state.provider == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = state.provider.Shutdown(ctx)
}

func normalizeConfig(cfg Config) Config {
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == "" {
		cfg.Mode = ModeLocal
	}
	if strings.TrimSpace(cfg.ServiceName) == "" {
		cfg.ServiceName = "app"
	}
	if cfg.SampleRatio <= 0 || cfg.SampleRatio > 1 {
		cfg.SampleRatio = 1
	}
	if cfg.MaxAttrLen <= 0 {
		cfg.MaxAttrLen = defaultMaxAttrLen
	}
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	return cfg
}

// Enabled 返回链路追踪是否启用。
func Enabled() bool {
	st := active.Load()
	return st != nil && st.enabled
}

// Mode 返回当前模式（local / otel），未启用时返回空串。
func Mode() string {
	st := active.Load()
	if st == nil || !st.enabled {
		return ""
	}
	return st.mode
}

// RecordRequestEnabled 返回是否记录请求参数（默认 true）。
func RecordRequestEnabled() bool {
	st := active.Load()
	if st == nil || !st.enabled {
		return false
	}
	if st.cfg.RecordRequest == nil {
		return true
	}
	return *st.cfg.RecordRequest
}

// RecordDBArgsEnabled 返回是否记录 SQL 参数。
func RecordDBArgsEnabled() bool {
	st := active.Load()
	return st != nil && st.enabled && st.cfg.RecordDBArgs
}

// SpanOption 是 Start 的可选参数。
type SpanOption func(*spanConfig)

type spanConfig struct {
	kind  SpanKind
	attrs []any
}

// WithKind 指定 Span 类型。
func WithKind(kind SpanKind) SpanOption {
	return func(c *spanConfig) { c.kind = kind }
}

// WithAttrs 设置初始属性，参数为偶数个 key/value。
func WithAttrs(kv ...any) SpanOption {
	return func(c *spanConfig) { c.attrs = append(c.attrs, kv...) }
}

// WithAttr 设置单个初始属性。
func WithAttr(key string, value any) SpanOption {
	return func(c *spanConfig) { c.attrs = append(c.attrs, key, value) }
}

type spanKey struct{}
type instrumentedKey struct{}
type remoteParent struct {
	traceID string
	spanID  string
}
type remoteKey struct{}

// MarkInstrumented 标记 context 已经由框架手工埋点，GORM 回调等自动埋点会跳过，避免重复 Span。
func MarkInstrumented(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, instrumentedKey{}, true)
}

// IsInstrumented 判断 context 是否已被框架手工埋点标记。
func IsInstrumented(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	marked, _ := ctx.Value(instrumentedKey{}).(bool)
	return marked
}

// Span 封装一次操作的时间与上下文，所有方法都是 nil 安全的。
type Span struct {
	ctx   context.Context
	local *localData
	otel  oteltrace.Span
	once  sync.Once
}

// Start 创建一个子 Span，返回携带新 Span 的 context。
func Start(ctx context.Context, name string, opts ...SpanOption) (context.Context, *Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := spanConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	st := active.Load()
	if st == nil || !st.enabled {
		return ctx, &Span{ctx: ctx}
	}
	if st.mode == ModeOTel {
		if st.tracer == nil {
			return ctx, &Span{ctx: ctx}
		}
		startOpts := []oteltrace.SpanStartOption{oteltrace.WithSpanKind(toOtelKind(cfg.kind))}
		if attrs := kvToOtelAttrs(cfg.attrs, st.cfg.MaxAttrLen); len(attrs) > 0 {
			startOpts = append(startOpts, oteltrace.WithAttributes(attrs...))
		}
		ctx, otelSpan := st.tracer.Start(ctx, name, startOpts...)
		span := &Span{otel: otelSpan}
		span.ctx = context.WithValue(ctx, spanKey{}, span)
		return span.ctx, span
	}

	traceID, parentID := "", ""
	if parent := SpanFromContext(ctx); parent != nil {
		traceID = parent.TraceID()
		parentID = parent.SpanID()
	}
	if traceID == "" {
		if rp, ok := ctx.Value(remoteKey{}).(remoteParent); ok {
			traceID = rp.traceID
			parentID = rp.spanID
		}
	}
	if traceID == "" {
		traceID = newTraceID()
	}
	data := &localData{
		traceID:  traceID,
		spanID:   newSpanID(),
		parentID: parentID,
		name:     name,
		kind:     cfg.kind,
		start:    time.Now(),
		attrs:    normalizeKV(cfg.attrs),
	}
	span := &Span{local: data}
	span.ctx = context.WithValue(ctx, spanKey{}, span)
	return span.ctx, span
}

// SpanFromContext 返回 context 中当前的 Span，不存在时返回 nil。
func SpanFromContext(ctx context.Context) *Span {
	if ctx == nil {
		return nil
	}
	span, _ := ctx.Value(spanKey{}).(*Span)
	return span
}

// TraceID 返回 context 中当前的 trace_id，没有时返回空串。
func TraceID(ctx context.Context) string {
	if span := SpanFromContext(ctx); span != nil {
		return span.TraceID()
	}
	if ctx != nil {
		if rp, ok := ctx.Value(remoteKey{}).(remoteParent); ok {
			return rp.traceID
		}
	}
	return ""
}

// SpanID 返回 context 中当前 Span 的 span_id，没有时返回空串。
func SpanID(ctx context.Context) string {
	if span := SpanFromContext(ctx); span != nil {
		return span.SpanID()
	}
	return ""
}

// Context 返回 Span 所在的 context。
func (s *Span) Context() context.Context {
	if s == nil || s.ctx == nil {
		return context.Background()
	}
	return s.ctx
}

// TraceID 返回 Span 的 trace_id。
func (s *Span) TraceID() string {
	if s == nil {
		return ""
	}
	if s.local != nil {
		return s.local.traceID
	}
	if s.otel != nil {
		if sc := s.otel.SpanContext(); sc.IsValid() {
			return sc.TraceID().String()
		}
	}
	return ""
}

// SpanID 返回 Span 的 span_id。
func (s *Span) SpanID() string {
	if s == nil {
		return ""
	}
	if s.local != nil {
		return s.local.spanID
	}
	if s.otel != nil {
		if sc := s.otel.SpanContext(); sc.IsValid() {
			return sc.SpanID().String()
		}
	}
	return ""
}

// SetAttr 设置单个属性；字符串值会按 MaxAttrLen 截断。
func (s *Span) SetAttr(key string, value any) {
	if s == nil || key == "" {
		return
	}
	if s.local != nil {
		s.local.attrs = append(s.local.attrs, key, s.localValue(value))
		return
	}
	if s.otel != nil {
		s.otel.SetAttributes(otelAttr(key, value, maxAttrLen()))
	}
}

// SetAttrs 设置多个属性，参数为偶数个 key/value。
func (s *Span) SetAttrs(kv ...any) {
	if s == nil || len(kv) == 0 {
		return
	}
	for i := 0; i+1 < len(kv); i += 2 {
		key, ok := kv[i].(string)
		if !ok {
			continue
		}
		s.SetAttr(key, kv[i+1])
	}
}

// AddEvent 在 Span 上添加事件。
func (s *Span) AddEvent(name string, kv ...any) {
	if s == nil || name == "" {
		return
	}
	if s.local != nil {
		s.local.events = append(s.local.events, formatEvent(name, kv))
		return
	}
	if s.otel != nil {
		s.otel.AddEvent(name, oteltrace.WithAttributes(kvToOtelAttrs(kv, maxAttrLen())...))
	}
}

// RecordError 记录错误信息，不改变 Span 状态。
func (s *Span) RecordError(err error) {
	if s == nil || err == nil {
		return
	}
	if s.local != nil {
		s.local.errs = append(s.local.errs, err)
		return
	}
	if s.otel != nil {
		s.otel.RecordError(err)
	}
}

// SetStatus 设置 Span 状态。
func (s *Span) SetStatus(code StatusCode, msg string) {
	if s == nil {
		return
	}
	if s.local != nil {
		s.local.status = code
		s.local.statusMsg = msg
		return
	}
	if s.otel != nil {
		s.otel.SetStatus(otelStatusCode(code), msg)
	}
}

// MarkError 记录错误并把 Span 状态标记为 Error。
func (s *Span) MarkError(err error) {
	if s == nil || err == nil {
		return
	}
	s.RecordError(err)
	s.SetStatus(StatusError, err.Error())
}

// End 结束 Span 并输出/导出数据；重复调用安全。
func (s *Span) End() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.local != nil {
			s.local.emit()
		}
		if s.otel != nil {
			s.otel.End()
		}
	})
}

// localValue 对写入本地 Span 的属性做脱敏/截断。
func (s *Span) localValue(value any) any {
	st := active.Load()
	maxLen := defaultMaxAttrLen
	var redact map[string]bool
	if st != nil {
		maxLen = st.cfg.MaxAttrLen
		redact = st.redact
	}
	switch v := value.(type) {
	case string:
		return truncate(v, maxLen)
	case []byte:
		return truncate(string(v), maxLen)
	case error:
		return truncate(v.Error(), maxLen)
	case time.Duration:
		return v.String()
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, nil:
		return v
	default:
		if redact != nil {
			return truncate(SanitizeJSON(v), maxLen)
		}
		return truncate(fmt.Sprint(v), maxLen)
	}
}

func normalizeKV(kv []any) []any {
	if len(kv) == 0 {
		return nil
	}
	out := make([]any, 0, len(kv))
	for i := 0; i+1 < len(kv); i += 2 {
		key, ok := kv[i].(string)
		if !ok || key == "" {
			continue
		}
		out = append(out, key, kv[i+1])
	}
	return out
}

func formatEvent(name string, kv []any) string {
	if len(kv) == 0 {
		return name
	}
	parts := make([]string, 0, len(kv)/2+1)
	parts = append(parts, name)
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, fmt.Sprintf("%v=%v", kv[i], kv[i+1]))
	}
	return strings.Join(parts, " ")
}

// ExtractHTTP 从请求头提取 W3C Trace Context（traceparent），供 HTTP 入口调用。
func ExtractHTTP(ctx context.Context, header http.Header) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	st := active.Load()
	if st == nil || !st.enabled || header == nil {
		return ctx
	}
	if st.mode == ModeOTel {
		return otel.GetTextMapPropagator().Extract(ctx, headerCarrier(header))
	}
	if tp := strings.TrimSpace(header.Get("traceparent")); tp != "" {
		if traceID, spanID, ok := parseTraceparent(tp); ok {
			ctx = context.WithValue(ctx, remoteKey{}, remoteParent{traceID: traceID, spanID: spanID})
		}
	}
	return ctx
}

// InjectHTTP 把当前链路信息写入响应头（traceparent 与 X-Trace-ID）。
func InjectHTTP(ctx context.Context, header http.Header) {
	if header == nil {
		return
	}
	st := active.Load()
	if st == nil || !st.enabled {
		return
	}
	if st.mode == ModeOTel {
		otel.GetTextMapPropagator().Inject(ctx, headerCarrier(header))
		if id := TraceID(ctx); id != "" {
			header.Set("X-Trace-ID", id)
		}
		return
	}
	span := SpanFromContext(ctx)
	if span == nil || span.local == nil {
		return
	}
	header.Set("traceparent", fmt.Sprintf("00-%s-%s-01", span.local.traceID, span.local.spanID))
	header.Set("X-Trace-ID", span.local.traceID)
}

// headerCarrier 用 http.Header 实现 propagation.TextMapCarrier。
type headerCarrier http.Header

func (c headerCarrier) Get(key string) string { return http.Header(c).Get(key) }
func (c headerCarrier) Set(key, value string) { http.Header(c).Set(key, value) }
func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for key := range c {
		keys = append(keys, key)
	}
	return keys
}

func parseTraceparent(value string) (traceID, spanID string, ok bool) {
	parts := strings.Split(value, "-")
	if len(parts) != 4 || parts[0] != "00" {
		return "", "", false
	}
	if len(parts[1]) != 32 || len(parts[2]) != 16 || len(parts[3]) != 2 {
		return "", "", false
	}
	if !isHex(parts[1]) || !isHex(parts[2]) || !isHex(parts[3]) {
		return "", "", false
	}
	if strings.Trim(parts[1], "0") == "" || strings.Trim(parts[2], "0") == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func newTraceID() string { return randomHex(16) }

func newSpanID() string { return randomHex(8) }

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%0*x", n*2, time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// --- 脱敏与截断 ---

var defaultRedactKeys = []string{
	"password", "passwd", "pwd", "secret", "token",
	"access_token", "refresh_token", "authorization", "cookie", "set-cookie",
}

func buildRedact(extra []string) map[string]bool {
	keys := make(map[string]bool, len(defaultRedactKeys)+len(extra))
	for _, key := range defaultRedactKeys {
		if k := normalizeKey(key); k != "" {
			keys[k] = true
		}
	}
	for _, key := range extra {
		if k := normalizeKey(key); k != "" {
			keys[k] = true
		}
	}
	return keys
}

func normalizeKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	replacer := strings.NewReplacer("_", "", "-", "", " ", "")
	return replacer.Replace(key)
}

func shouldRedact(key string, redact map[string]bool) bool {
	if len(redact) == 0 {
		return false
	}
	normalized := normalizeKey(key)
	for word := range redact {
		if normalized == word || strings.Contains(normalized, word) {
			return true
		}
	}
	return false
}

func activeRedact() map[string]bool {
	if st := active.Load(); st != nil {
		return st.redact
	}
	return buildRedact(nil)
}

func maxAttrLen() int {
	if st := active.Load(); st != nil && st.cfg.MaxAttrLen > 0 {
		return st.cfg.MaxAttrLen
	}
	return defaultMaxAttrLen
}

// SanitizeString 按当前配置的 MaxAttrLen 截断字符串。
func SanitizeString(s string) string {
	return truncate(s, maxAttrLen())
}

// SanitizeJSON 把值序列化为 JSON，按字段名脱敏后截断；失败时退化为普通字符串。
func SanitizeJSON(v any) string {
	if v == nil {
		return ""
	}
	data, err := json.Marshal(v)
	if err != nil {
		return SanitizeString(fmt.Sprint(v))
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return SanitizeString(string(data))
	}
	if redact := activeRedact(); len(redact) > 0 {
		parsed = redactValue(parsed, redact)
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return SanitizeString(string(data))
	}
	return SanitizeString(string(out))
}

// SanitizeQuery 解析查询串并按字段名脱敏后重新编码。
func SanitizeQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return SanitizeString(rawQuery)
	}
	redact := activeRedact()
	for key := range values {
		if shouldRedact(key, redact) {
			values[key] = []string{"[REDACTED]"}
		}
	}
	return SanitizeString(values.Encode())
}

func redactValue(value any, redact map[string]bool) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if shouldRedact(key, redact) {
				out[key] = "[REDACTED]"
				continue
			}
			out[key] = redactValue(item, redact)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = redactValue(item, redact)
		}
		return out
	default:
		return value
	}
}

func truncate(s string, max int) string {
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…(truncated)"
}

func toOtelKind(kind SpanKind) oteltrace.SpanKind {
	switch kind {
	case KindServer:
		return oteltrace.SpanKindServer
	case KindClient:
		return oteltrace.SpanKindClient
	default:
		return oteltrace.SpanKindInternal
	}
}

func otelStatusCode(code StatusCode) codes.Code {
	switch code {
	case StatusOK:
		return codes.Ok
	case StatusError:
		return codes.Error
	default:
		return codes.Unset
	}
}

func kvToOtelAttrs(kv []any, maxLen int) []attribute.KeyValue {
	if len(kv) == 0 {
		return nil
	}
	out := make([]attribute.KeyValue, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		key, ok := kv[i].(string)
		if !ok || key == "" {
			continue
		}
		out = append(out, otelAttr(key, kv[i+1], maxLen))
	}
	return out
}

func otelAttr(key string, value any, maxLen int) attribute.KeyValue {
	switch v := value.(type) {
	case string:
		return attribute.String(key, truncate(v, maxLen))
	case []byte:
		return attribute.String(key, truncate(string(v), maxLen))
	case bool:
		return attribute.Bool(key, v)
	case int:
		return attribute.Int(key, v)
	case int8:
		return attribute.Int(key, int(v))
	case int16:
		return attribute.Int(key, int(v))
	case int32:
		return attribute.Int(key, int(v))
	case int64:
		return attribute.Int64(key, v)
	case uint:
		return attribute.Int64(key, int64(v))
	case uint8:
		return attribute.Int64(key, int64(v))
	case uint16:
		return attribute.Int64(key, int64(v))
	case uint32:
		return attribute.Int64(key, int64(v))
	case uint64:
		return attribute.Int64(key, int64(v))
	case float32:
		return attribute.Float64(key, float64(v))
	case float64:
		return attribute.Float64(key, v)
	case time.Duration:
		return attribute.Int64(key, v.Milliseconds())
	case error:
		return attribute.String(key, truncate(v.Error(), maxLen))
	default:
		return attribute.String(key, truncate(fmt.Sprint(value), maxLen))
	}
}
