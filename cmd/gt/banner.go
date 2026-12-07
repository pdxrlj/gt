package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pdxrlj/gt"
)

const ansiReset = "\033[0m"

// logoLines 是 ANSI Shadow 风格的 GT 字样，逐行套用青到蓝的 256 色渐变。
var logoLines = []string{
	" ██████╗ ███████╗ ",
	"██╔════╝ ╚══██╔══╝",
	"██║  ███╗   ██║   ",
	"██║   ██║   ██║   ",
	"╚██████╔╝   ██║   ",
	" ╚═════╝    ╚═╝   ",
}

var logoColors = []int{51, 45, 39, 33, 27, 21}

// printBanner 输出彩色 logo 与版本。非终端自动去掉 ANSI 码，
// 也可通过 GT_COLOR=always/never 强制开关。
func printBanner(w io.Writer) {
	color := useColor(w)
	fmt.Fprintln(w)
	for i, line := range logoLines {
		if color {
			fmt.Fprintf(w, "\033[38;5;%dm%s%s\n", logoColors[i], line, ansiReset)
		} else {
			fmt.Fprintln(w, line)
		}
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "  gt %s  ·  Go HTTP 项目脚手架\n", gt.Version)
	fmt.Fprintln(w)
}

func useColor(w io.Writer) bool {
	switch strings.ToLower(os.Getenv("GT_COLOR")) {
	case "always", "true", "1":
		return true
	case "never", "false", "0":
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
