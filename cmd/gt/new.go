package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pdxrlj/gt"
)

func newProject(args []string) {
	flags := flag.NewFlagSet("new", flag.ContinueOnError)
	output := flags.String("o", "", "输出目录（默认当前目录）")
	module := flags.String("module", "", "Go module 名（默认等于项目名）")
	tidy := flags.Bool("tidy", true, "生成后执行 go mod tidy")
	if err := flags.Parse(reorderFlags(args, nil)); err != nil {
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
	if !opts.Tidy {
		fmt.Println("提示: 已跳过 go mod tidy，首次构建前请进入项目目录执行 go mod tidy")
	}
}
