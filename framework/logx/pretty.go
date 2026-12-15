package logx

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultTimeFormat 是默认的时间格式：年月日 时分秒.毫秒。
const DefaultTimeFormat = "2006-01-02 15:04:05.000"

const (
	colorReset = "\x1b[0m"
	colorDim   = "\x1b[2m"
	colorGray  = "\x1b[90m"
	colorWhite = "\x1b[97m"
	colorCyan  = "\x1b[36m"
	colorRed   = "\x1b[31m"
	// 级别色块：黑字彩底，比单纯改字色更醒目。
	badgeDebug = "\x1b[90mDEBUG\x1b[0m"
	badgeInfo  = "\x1b[30;46m INFO \x1b[0m"
	badgeWarn  = "\x1b[30;43m WARN \x1b[0m"
	badgeError = "\x1b[97;41m ERROR \x1b[0m"
)

// prettyWriter 把 slog 的 text 输出重新排版成两行：
//
//	2026-12-07 17:29:23.123   INFO   项目启动
//	  └─ app=raffle_admin  module=main  event=init  caller=main.go:29
//
// 主信息与字段分离，字段多时也不会糊成一片。按行缓冲保证并发写入不交错。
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

// isTerminal 判断输出目标是否为终端：
//   - 非 *os.File（bytes.Buffer、管道包装等）一律按非终端处理；
//   - 字符设备（控制台）为终端；
//   - 重定向到普通文件时绝不着色，即使当前 shell 设置了 WT_SESSION 等变量；
//   - 其余情况（如 mintty/ConEmu 以管道方式包装终端）再参考终端环境变量。
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeCharDevice != 0 {
		return true
	}
	if info.Mode().IsRegular() {
		return false
	}
	return os.Getenv("WT_SESSION") != "" || os.Getenv("ANSICON") != "" || os.Getenv("ConEmuANSI") == "ON"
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

// logLine 是从 slog text 输出解析出的结构化字段。
type logLine struct {
	time   string
	level  string
	msg    string
	fields []logField
}

// logField 的 value 已去掉 slog 为含空格字符串加的引号。
type logField struct {
	key   string
	value string
}

func (p *prettyWriter) formatLine(line []byte) []byte {
	parsed, ok := parseLogLine(string(line))
	if !ok {
		return line
	}
	if t, err := time.Parse(time.RFC3339Nano, strings.Trim(parsed.time, `"`)); err == nil {
		parsed.time = t.Format(p.timeFormat)
	}
	msg := strings.Trim(parsed.msg, `"`)

	var out strings.Builder
	if p.color {
		out.WriteString(colorGray)
		out.WriteString(parsed.time)
		out.WriteString(colorReset)
		out.WriteString("  ")
		out.WriteString(levelBadge(parsed.level))
		out.WriteString("  ")
		out.WriteString(colorWhite)
		out.WriteString(msg)
		out.WriteString(colorReset)
	} else {
		fmt.Fprintf(&out, "%s  %-7s  %s", parsed.time, parsed.level, msg)
	}
	out.WriteByte('\n')

	if len(parsed.fields) > 0 {
		out.WriteString("  └─ ")
		for i, f := range parsed.fields {
			if i > 0 {
				out.WriteString("  ")
			}
			if p.color {
				out.WriteString(colorCyan)
				out.WriteString(f.key)
				out.WriteString(colorReset)
				out.WriteString("=")
				if f.key == "err" {
					out.WriteString(colorRed)
				} else {
					out.WriteString(colorDim)
				}
				out.WriteString(f.value)
				out.WriteString(colorReset)
			} else {
				out.WriteString(f.key)
				out.WriteString("=")
				out.WriteString(f.value)
			}
		}
		out.WriteByte('\n')
	}
	return []byte(out.String())
}

// parseLogLine 解析 slog text 的 key=value 序列，正确处理引号内的空格与转义。
func parseLogLine(s string) (logLine, bool) {
	tokens := splitTokens(strings.TrimSpace(s))
	var out logLine
	for _, token := range tokens {
		key, value, ok := strings.Cut(token, "=")
		if !ok {
			continue
		}
		switch key {
		case "time":
			out.time = value
		case "level":
			out.level = value
		case "msg":
			out.msg = value
		default:
			// slog 对含空格/特殊字符的值会用 strconv.Quote 加引号并转义，
			// 这里反转义后展示，避免日志里出现 \" 这类噪音。
			if unquoted, err := strconv.Unquote(value); err == nil {
				value = unquoted
			}
			out.fields = append(out.fields, logField{key: key, value: value})
		}
	}
	return out, out.time != "" && out.level != ""
}

// splitTokens 按空格切分，但保留引号内的内容为一个整体。
func splitTokens(s string) []string {
	var out []string
	var buf strings.Builder
	inQuote, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			buf.WriteRune(r)
			escaped = false
		case r == '\\' && inQuote:
			buf.WriteRune(r)
			escaped = true
		case r == '"':
			inQuote = !inQuote
			buf.WriteRune(r)
		case r == ' ' && !inQuote:
			if buf.Len() > 0 {
				out = append(out, buf.String())
				buf.Reset()
			}
		default:
			buf.WriteRune(r)
		}
	}
	if buf.Len() > 0 {
		out = append(out, buf.String())
	}
	return out
}

func levelBadge(level string) string {
	switch level {
	case "DEBUG":
		return badgeDebug
	case "WARN":
		return badgeWarn
	case "ERROR":
		return badgeError
	default:
		return badgeInfo
	}
}
