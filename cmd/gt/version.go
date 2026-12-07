package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/pdxrlj/gt"
)

// versionInfo 处理 gt version 的参数：
//
//	-plain    只输出版本号，给脚本用
//	-verbose  在 banner 后输出 commit、提交时间、源码目录、命令路径与 Go 版本
func versionInfo(args []string) {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	plain := fs.Bool("plain", false, "只输出版本号")
	verbose := fs.Bool("verbose", false, "输出提交与构建信息")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if *plain {
		fmt.Println(gt.Version)
		return
	}
	printBanner(os.Stdout)
	if *verbose {
		exe, _ := os.Executable()
		writeVersionDetail(os.Stdout, exe)
	}
}

// writeVersionDetail 输出版本细节，抽成独立函数便于测试。
func writeVersionDetail(w io.Writer, exePath string) {
	commit := gt.EffectiveCommit()
	if commit == "" {
		// go install pkg@tag 构建没有 VCS 信息，但模块版本可用
		if v := gt.EffectiveVersion(); v != "" {
			commit = "未知（模块版本 " + v + "）"
		}
	}
	fmt.Fprintf(w, "  提交:     %s\n", valueOr(commit, "未知"))
	fmt.Fprintf(w, "  提交时间: %s\n", formatCommitTime(gt.EffectiveCommitTime()))
	fmt.Fprintf(w, "  源码:     %s\n", valueOr(gt.SourceDir, "未注入（go install @version 无此信息）"))
	fmt.Fprintf(w, "  命令:     %s\n", valueOr(exePath, "未知"))
	fmt.Fprintf(w, "  Go:       %s %s/%s\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

// formatCommitTime 把 RFC3339 时间转成 "2026-12-07 18:58:03.000"，
// 与日志时间格式保持一致；按本地时区显示，无法解析时原样返回。
func formatCommitTime(s string) string {
	if s == "" {
		return "未知"
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format("2006-01-02 15:04:05.000")
}

func valueOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
