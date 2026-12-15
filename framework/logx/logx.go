// Package logx 在 log/slog 之上提供统一的事件日志规范。
//
// 约定：
//   - 所有业务日志必须携带 module（模块名）与 event（事件名）。
//   - 错误统一写入 err 字段，禁止把错误拼进 msg。
//   - 请求链路中的 request_id、method、path 等字段通过 With 写入 context，
//     后续日志会自动继承，无需每层重复传递。
//   - 每条日志自动携带 caller 字段（业务代码的 文件:行），定位问题不需要再猜。
//   - Entry 是不可变值语义：每个链式方法都返回新的 Entry，可以安全地把中间结果
//     存下来复用，不会互相污染。
package logx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Event 事件名。业务可定义自己的 Event 常量，例如 Event("order.created")。
type Event string

const (
	EventInit           Event = "init"
	EventServerStart    Event = "server.start"
	EventServerStop     Event = "server.stop"
	EventRouteTable     Event = "route.table"
	EventRequestStart   Event = "request.start"
	EventRequestDone    Event = "request.done"
	EventRequestAbort   Event = "request.abort"
	EventBindFailed     Event = "request.bind_failed"
	EventValidateFailed Event = "request.validate_failed"
	EventHandlerError   Event = "request.handler_error"
	EventPanic          Event = "request.panic"
	EventDBConnect      Event = "database.connect"
	EventDBSQL          Event = "database.sql"
	EventDBTransaction  Event = "database.transaction"
	EventTraceSpan      Event = "trace.span"
)

// 统一字段名，避免各模块自行拼写导致检索困难。
const (
	KeyModule     = "module"
	KeyEvent      = "event"
	KeyErr        = "err"
	KeyRequestID  = "request_id"
	KeyMethod     = "method"
	KeyPath       = "path"
	KeyRoute      = "route"
	KeyCode       = "code"        // 业务状态码
	KeyHTTPStatus = "http_status" // 实际写出的 HTTP 状态码
	KeyCostMS     = "cost_ms"
	KeyAddr       = "addr"
	KeyCaller     = "caller" // 自动记录的调用位置，形如 handler/handler.go:42
	KeyTraceID    = "trace_id"
	KeySpanID     = "span_id"
)

// Config 初始化配置。Level 支持 debug/info/warn/error，Format 支持 text/json。
type Config struct {
	// App 是应用名，以 app 字段全局携带；module 字段留给具体调用方标注组件。
	App       string
	Level     string
	Format    string
	AddSource bool
	Output    io.Writer
	// DisableCaller 关闭自动记录的 caller 字段（默认开启）。
	DisableCaller bool
	// TimeFormat 时间格式，默认 "2006-01-02 15:04:05"；需要毫秒可用 "2006-01-02 15:04:05.000"。
	TimeFormat string
	// Color 控制 ANSI 着色：auto（默认，仅终端）、always、never。
	// 文本模式下 INFO 青色、WARN 黄色、ERROR 红色、DEBUG 灰色；JSON 模式不受影响。
	Color string
}

// pkgPath 是 logx 自身的包路径，用于在栈回溯时跳过框架内部栈帧。
// 通过反射获取，生成项目替换 module 路径后依然正确。
var pkgPath = reflect.TypeOf(Entry{}).PkgPath()

var callerEnabled atomic.Bool

func init() { callerEnabled.Store(true) }

// SetCallerEnabled 全局开关 caller 字段，默认开启。
// Init 会按 Config.DisableCaller 自动设置一次。
func SetCallerEnabled(enabled bool) { callerEnabled.Store(enabled) }

// CallerEnabled 返回当前是否记录 caller 字段。
func CallerEnabled() bool { return callerEnabled.Load() }

// New 按配置构造 logger，不修改全局默认 logger，便于测试与多实例场景。
func New(cfg Config) *slog.Logger {
	output := cfg.Output
	if output == nil {
		output = os.Stdout
	}
	level := slog.LevelInfo
	if cfg.Level != "" {
		parsed := slog.LevelInfo
		if err := parsed.UnmarshalText([]byte(strings.ToLower(cfg.Level))); err == nil {
			level = parsed
		}
	}
	opts := &slog.HandlerOptions{Level: level, AddSource: cfg.AddSource}
	timeFormat := cfg.TimeFormat
	if timeFormat == "" {
		timeFormat = DefaultTimeFormat
	}

	var handler slog.Handler
	if strings.EqualFold(cfg.Format, "json") {
		// JSON 输出保持机器可读：格式化时间，但不注入 ANSI 控制码。
		opts.ReplaceAttr = func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
				return slog.String(slog.TimeKey, a.Value.Time().Format(timeFormat))
			}
			return a
		}
		handler = slog.NewJSONHandler(output, opts)
	} else {
		handler = slog.NewTextHandler(newPrettyWriter(output, timeFormat, cfg.Color), opts)
	}

	logger := slog.New(handler)
	if cfg.App != "" {
		logger = logger.With(slog.String("app", cfg.App))
	}
	return logger
}

// SetDefault 把 logger 设为全局默认；nil 时保持现状。
func SetDefault(logger *slog.Logger) {
	if logger == nil {
		return
	}
	slog.SetDefault(logger)
}

// Init 是 New + SetDefault 的便捷写法：构造 logger 并设为全局默认。
func Init(cfg Config) *slog.Logger {
	SetCallerEnabled(!cfg.DisableCaller)
	logger := New(cfg)
	SetDefault(logger)
	return logger
}

type attrsKey struct{}

type attrs struct {
	kv []any
}

// With 把一组字段写入 context，后续日志自动携带。重复调用会追加而非覆盖。
func With(ctx context.Context, kv ...any) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(kv) == 0 {
		return ctx
	}
	prev, _ := ctx.Value(attrsKey{}).(*attrs)
	var prevKV []any
	if prev != nil {
		prevKV = prev.kv
	}
	next := &attrs{kv: make([]any, 0, len(prevKV)+len(kv))}
	next.kv = append(next.kv, prevKV...)
	next.kv = append(next.kv, kv...)
	return context.WithValue(ctx, attrsKey{}, next)
}

// Value 从 context 中读取由 With 写入的字段，后写入的优先。
func Value(ctx context.Context, key string) any {
	if ctx == nil {
		return nil
	}
	a, _ := ctx.Value(attrsKey{}).(*attrs)
	if a == nil {
		return nil
	}
	for i := len(a.kv) - 2; i >= 0; i -= 2 {
		if k, ok := a.kv[i].(string); ok && k == key {
			return a.kv[i+1]
		}
	}
	return nil
}

func contextArgs(ctx context.Context) []any {
	if ctx == nil {
		return nil
	}
	a, _ := ctx.Value(attrsKey{}).(*attrs)
	if a == nil {
		return nil
	}
	return a.kv
}

// NewRequestID 生成一次请求使用的 ID，不依赖外部服务。
func NewRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("%x", time.Now().UnixNano())
}

// EnsureRequestID 确保 context 中存在 request_id，并返回更新后的 context。
func EnsureRequestID(ctx context.Context) (context.Context, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if id, ok := Value(ctx, KeyRequestID).(string); ok && id != "" {
		return ctx, id
	}
	id := NewRequestID()
	return With(ctx, KeyRequestID, id), id
}

// Log 是底层统一入口：module/event 必填，err 单独成字段，args 为偶数个 key/value。
// 调用位置会自动写入 caller 字段，无需业务方手工传。
func Log(ctx context.Context, level slog.Level, module string, event Event, msg string, err error, args ...any) {
	if ctx == nil {
		ctx = context.Background()
	}
	// 级别过滤前置：被丢弃的日志不必付 caller 栈回溯与参数拼接的代价。
	// slog.Handler.Enabled 本身只是级别比较，开销远低于 runtime.Callers。
	logger := slog.Default()
	if !logger.Enabled(ctx, level) {
		return
	}
	kv := make([]any, 0, len(contextArgs(ctx))+len(args)+6)
	kv = append(kv, contextArgs(ctx)...)
	kv = append(kv, KeyModule, module, KeyEvent, string(event))
	if caller := callerLocation(); caller != "" && !hasKey(args, KeyCaller) {
		kv = append(kv, KeyCaller, caller)
	}
	if err != nil {
		kv = append(kv, KeyErr, err)
	}
	kv = append(kv, args...)
	logger.Log(ctx, level, msg, kv...)
}

// hasKey 判断 args 中是否已经显式出现过某个 key，显式传入时不自动覆盖。
func hasKey(args []any, key string) bool {
	for i := 0; i+1 < len(args); i += 2 {
		if k, ok := args[i].(string); ok && k == key {
			return true
		}
	}
	return false
}

// callerLocation 返回第一条非 logx 栈帧的 文件:行，自动跳过框架内部的调用链，
// 因此无论走包级函数、At、Ctx 还是 Logger，定位到的都是业务代码的书写位置。
func callerLocation() string {
	if !callerEnabled.Load() {
		return ""
	}
	var pcs [32]uintptr
	// skip=2：跳过 runtime.Callers 与 callerLocation 自身。
	n := runtime.Callers(2, pcs[:])
	if n == 0 {
		return ""
	}
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if frame.Function != "" && !isInternalFrame(frame) {
			return shortCaller(frame.File, frame.Line)
		}
		if !more {
			return ""
		}
	}
}

// isInternalFrame 判断栈帧是否属于 logx 自身。
// 同包下的 _test.go 不算框架内部，否则 logx 自己的测试会定位到 testing 包。
func isInternalFrame(frame runtime.Frame) bool {
	if !strings.HasPrefix(frame.Function, pkgPath+".") {
		return false
	}
	return !strings.HasSuffix(frame.File, "_test.go")
}

// shortCaller 只保留最后两级目录，避免 Windows 绝对路径把日志撑得过长。
func shortCaller(file string, line int) string {
	file = filepath.ToSlash(file)
	if parts := strings.Split(file, "/"); len(parts) > 2 {
		file = strings.Join(parts[len(parts)-2:], "/")
	}
	return file + ":" + strconv.Itoa(line)
}

// Entry 是链式日志构造器，值语义：每个方法都返回新的 Entry，可安全复用中间结果。
// 链的起点是 Ctx / At / For(...).Event(...)，终点是 Debug/Info/Warn/Error/Log。
type Entry struct {
	ctx    context.Context
	module string
	event  Event
	msg    string
	args   []any
	err    error
}

// Ctx 创建一条链式日志。ctx 中的 With 字段会自动继承。
func Ctx(ctx context.Context) *Entry {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Entry{ctx: ctx}
}

// At 是 Ctx(ctx).Module(module).Event(event).Msg(msg) 的合并入口。
func At(ctx context.Context, module string, event Event, msg string) *Entry {
	return &Entry{ctx: ctxOrBackground(ctx), module: module, event: event, msg: msg}
}

func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (e *Entry) clone() *Entry {
	if e == nil {
		return &Entry{ctx: context.Background()}
	}
	next := *e
	next.args = make([]any, 0, len(e.args)+4)
	next.args = append(next.args, e.args...)
	return &next
}

func (e *Entry) Module(module string) *Entry {
	next := e.clone()
	next.module = module
	return next
}

func (e *Entry) Event(event Event) *Entry {
	next := e.clone()
	next.event = event
	return next
}

func (e *Entry) Msg(msg string) *Entry {
	next := e.clone()
	next.msg = msg
	return next
}

// KV 追加一组 key/value；Fields 追加多组。
func (e *Entry) KV(key string, value any) *Entry {
	next := e.clone()
	next.args = append(next.args, key, value)
	return next
}

func (e *Entry) Fields(kv ...any) *Entry {
	next := e.clone()
	next.args = append(next.args, kv...)
	return next
}

func (e *Entry) Str(key, value string) *Entry { return e.KV(key, value) }

func (e *Entry) Int(key string, value int) *Entry { return e.KV(key, value) }

func (e *Entry) Int64(key string, value int64) *Entry { return e.KV(key, value) }

func (e *Entry) Float64(key string, value float64) *Entry { return e.KV(key, value) }

func (e *Entry) Bool(key string, value bool) *Entry { return e.KV(key, value) }

// Err 把错误写入统一的 err 字段，不会拼进 msg。
func (e *Entry) Err(err error) *Entry {
	next := e.clone()
	next.err = err
	return next
}

func (e *Entry) Debug() *Entry { return e.Log(slog.LevelDebug) }

func (e *Entry) Info() *Entry { return e.Log(slog.LevelInfo) }

func (e *Entry) Warn() *Entry { return e.Log(slog.LevelWarn) }

// Error 以 error 级别落盘；可在此直接传 err，也可先调用 Err。
func (e *Entry) Error(err ...error) *Entry {
	next := e
	if len(err) > 0 {
		next = e.Err(err[0])
	}
	return next.Log(slog.LevelError)
}

// Log 以指定级别落盘并返回自身，便于继续追加字段后再输出。
func (e *Entry) Log(level slog.Level) *Entry {
	if e == nil {
		return nil
	}
	Log(e.ctx, level, e.module, e.event, e.msg, e.err, e.args...)
	return e
}

// Logger 是绑定了 module 的日志入口，避免在每个调用点重复写 module。
type Logger struct {
	ctx    context.Context
	module string
}

// For 创建一个预设 module 的日志入口，ctx 中的字段会自动继承。
func For(ctx context.Context, module string) *Logger {
	return &Logger{ctx: ctxOrBackground(ctx), module: module}
}

// Event 开始一条链式日志。
func (l *Logger) Event(event Event, msg string) *Entry {
	if l == nil {
		return At(context.Background(), "", event, msg)
	}
	return At(l.ctx, l.module, event, msg)
}

func (l *Logger) Debug(event Event, msg string, args ...any) {
	l.Event(event, msg).Fields(args...).Debug()
}

func (l *Logger) Info(event Event, msg string, args ...any) {
	l.Event(event, msg).Fields(args...).Info()
}

func (l *Logger) Warn(event Event, msg string, args ...any) {
	l.Event(event, msg).Fields(args...).Warn()
}

func (l *Logger) Error(event Event, msg string, err error, args ...any) {
	l.Event(event, msg).Err(err).Fields(args...).Error()
}

func Debug(ctx context.Context, module string, event Event, msg string, args ...any) {
	At(ctx, module, event, msg).Fields(args...).Debug()
}

func Info(ctx context.Context, module string, event Event, msg string, args ...any) {
	At(ctx, module, event, msg).Fields(args...).Info()
}

func Warn(ctx context.Context, module string, event Event, msg string, args ...any) {
	At(ctx, module, event, msg).Fields(args...).Warn()
}

// Error 把 err 写入统一的 err 字段；err 为 nil 时不会写出该字段。
func Error(ctx context.Context, module string, event Event, msg string, err error, args ...any) {
	At(ctx, module, event, msg).Err(err).Fields(args...).Error()
}
