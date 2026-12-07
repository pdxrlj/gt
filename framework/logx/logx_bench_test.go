package logx

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

var benchCtx = context.Background()

func benchLogger(b *testing.B, cfg Config) *slog.Logger {
	lg := New(cfg)
	prev := slog.Default()
	slog.SetDefault(lg)
	b.Cleanup(func() { slog.SetDefault(prev) })
	return lg
}

func BenchmarkLogTextPretty(b *testing.B) {
	benchLogger(b, Config{Format: "text", Output: io.Discard, Color: "never"})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Info(benchCtx, "bench", "bench.event", "hello", "addr", ":8080")
	}
}

func BenchmarkLogJSON(b *testing.B) {
	benchLogger(b, Config{Format: "json", Output: io.Discard})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Info(benchCtx, "bench", "bench.event", "hello", "addr", ":8080")
	}
}

// 被级别过滤掉的日志应接近零开销：不能做 caller 栈回溯和参数拼接。
func BenchmarkLogDisabledLevel(b *testing.B) {
	benchLogger(b, Config{Format: "text", Level: "error", Output: io.Discard, Color: "never"})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Info(benchCtx, "bench", "bench.event", "hello", "addr", ":8080")
	}
}
