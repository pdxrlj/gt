package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pdxrlj/gt"
)

func devProject(args []string) {
	flags := flag.NewFlagSet("dev", flag.ContinueOnError)
	path := flags.String("p", "", "项目目录（默认当前目录）")
	watch := flags.Bool("watch", false, "源码变化时自动重启服务")
	mainPkg := flags.String("main", "", "入口包，如 ./cmd/app（默认自动识别）")
	// -- 之后的参数原样透传给 go run . 启动的程序。
	passThrough := splitAtDoubleDash(args)
	if err := flags.Parse(passThrough.flags); err != nil {
		os.Exit(2)
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "gt dev: 不接受位置参数，请用 -p 指定项目目录")
		os.Exit(2)
	}

	if err := gt.Dev(gt.DevOptions{
		Path:  *path,
		Main:  *mainPkg,
		Watch: *watch,
		Args:  passThrough.args,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "gt dev:", err)
		os.Exit(1)
	}
}

// splitAtDoubleDash 把 -- 之前交给 flag 解析，之后原样保留。
func splitAtDoubleDash(args []string) struct {
	flags []string
	args  []string
} {
	out := struct {
		flags []string
		args  []string
	}{}
	for i, arg := range args {
		if arg == "--" {
			out.args = args[i+1:]
			return out
		}
		out.flags = append(out.flags, arg)
	}
	return out
}
