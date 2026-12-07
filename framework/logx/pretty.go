package logx

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// DefaultTimeFormat 是默认的时间格式：年月日 时分秒。
// 需要毫秒时用 "2006-01-02 15:04:05.000"。
const DefaultTimeFormat = "2006-01-02 15:04:05"

const (
	colorReset = "\x1b[0m"
	colorDebug = "\x1b[90m" // 灰
	colorInfo  = "\x1b[36m" // 青
	colorWarn  = "\x1b[33m" // 黄
	colorError = "\x1b[31m" // 红
)

var (
	// slog TextHandler 的固定前缀：time=<RFC3339> level=<LEVEL>
	prefixRe   = regexp.MustCompile(`^(time=\S+)\s+level=(DEBUG|INFO|WARN|ERROR)(\s+)`)
	levelColor = map[string]string{
		"DEBUG": colorDebug,
		"INFO":  colorInfo,
		"WARN":  colorWarn,
		"ERROR": colorError,
	}
)

// prettyWriter 在 slog 的文本输出上做两处美化，不改变字段结构：
//   - 时间由 RFC3339 改为可读的 "2006-01-02 15:04:05"
//   - 级别补齐到 5 字符并按级别着色，INFO 用青色做轻度高亮
//
// 按行缓冲，保证一条日志的替换是原子的，不会和其它 goroutine 的输出交错。
type prettyWriter struct {
	out        io.Writer
	timeFormat string
	color      bool
	mu         sync.Mutex
	buf        []byte
}

// newPrettyWriter 构造美化输出。color 支持 auto/always/never，
// auto 时仅当目标是终端才着色，避免重定向到文件时写入 ANSI 控制码。
func newPrettyWriter(out io.Writer, timeFormat, color string) io.Writer {
	if timeFormat == "" {
		timeFormat = DefaultTimeFormat
	}
	w := &prettyWriter{out: out, timeFormat: timeFormat}
	switch strings.ToLower(color) {
	case "always", "true", "1":
		w.color = true
	case "never", "false", "0":
		w.color = false
	default:
		w.color = isTerminal(out)
	}
	return w
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func (p *prettyWriter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	n := len(b)
	p.buf = append(p.buf, b...)
	for {
		i := bytes.IndexByte(p.buf, '\n')
		if i < 0 {
			break
		}
		line := p.buf[:i+1]
		p.buf = p.buf[len(line):]
		if _, err := p.out.Write(p.formatLine(line)); err != nil {
			return 0, err
		}
	}
	return n, nil
}

func (p *prettyWriter) formatLine(line []byte) []byte {
	m := prefixRe.FindSubmatch(line)
	if m == nil {
		return line
	}

	// m[1] = "time=<RFC3339>"，m[2] = 级别，m[3] = 级别后的空白。
	timePart := string(m[1][len("time="):])
	if t, err := time.Parse(time.RFC3339Nano, strings.Trim(timePart, `"`)); err == nil {
		timePart = t.Format(p.timeFormat)
	}

	level := string(m[2])
	shown := fmt.Sprintf("%-5s", level)
	if p.color {
		shown = levelColor[level] + shown + colorReset
	}

	out := make([]byte, 0, len(line)+len(shown)+len(p.timeFormat))
	out = append(out, "time="...)
	out = append(out, timePart...)
	out = append(out, " level="...)
	out = append(out, shown...)
	out = append(out, m[3]...)
	out = append(out, line[len(m[0]):]...)
	return out
}
