package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pdxrlj/gt_template"
)

const version = "1.0.0"

func main() {
	if len(os.Args) < 2 {
		usage(os.Stderr)
		os.Exit(2)
	}

	switch os.Args[1] {
	case "new":
		newProject(os.Args[2:])
	case "version":
		fmt.Println("gt", version)
	case "help", "-h", "--help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "gt: 未知命令 %q\n\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(2)
	}
}

func newProject(args []string) {
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	output := flags.String("o", "", "输出目录（默认当前目录）")
	module := flags.String("module", "", "Go module 名（默认等于项目名）")
	tidy := flags.Bool("tidy", true, "生成后执行 go mod tidy")
	if err := flags.Parse(reorderFlags(args)); err != nil {
		os.Exit(2)
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "gt new: 需要且仅需要 1 个项目名")
		fmt.Fprintln(os.Stderr, "用法: gt new [-o 目录] [-module 路径] [-tidy=false] <项目名>")
		os.Exit(2)
	}

	opts, err := gt.NewProject(flags.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "gt new:", err)
		os.Exit(1)
	}
	opts.Output = *output
	if *module != "" {
		opts.Module = *module
	}
	opts.Tidy = *tidy

	if err := gt.Generate(&opts); err != nil {
		fmt.Fprintln(os.Stderr, "gt new:", err)
		os.Exit(1)
	}
	fmt.Printf("项目 %s 已创建: %s\n", opts.Name, opts.Target)
}

// reorderFlags 让 flag 选项写在项目名前后都能生效（Go flag 默认遇到首个非 flag 参数即停止）。
func reorderFlags(args []string) []string {
	var flagArgs, positionals []string
	boolFlags := map[string]bool{"-tidy": true, "--tidy": true, "-h": true, "--help": true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positionals = append(positionals, arg)
			continue
		}
		flagArgs = append(flagArgs, arg)
		name, _, hasValue := strings.Cut(arg, "=")
		if hasValue || boolFlags[name] || i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
			continue
		}
		flagArgs = append(flagArgs, args[i+1])
		i++
	}
	return append(flagArgs, positionals...)
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "gt - Go HTTP 项目脚手架")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  gt new [-o 目录] [-module 路径] [-tidy=false] <项目名>")
	fmt.Fprintln(w, "  gt version")
	fmt.Fprintln(w, "  gt help")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "示例:")
	fmt.Fprintln(w, "  gt new demo")
	fmt.Fprintln(w, "  gt new demo -o D:/code -module github.com/me/demo")
}
