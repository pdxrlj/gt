package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pdxrlj/gt"
)

func upgradeTool(args []string) {
	flags := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	from := flags.String("from", "", "gt 源码目录（默认自动查找）")
	if err := flags.Parse(reorderFlags(args, nil)); err != nil {
		os.Exit(2)
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "gt upgrade: 不接受位置参数，请用 -from 指定源码目录")
		os.Exit(2)
	}

	result, err := gt.Upgrade(gt.UpgradeOptions{From: *from})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gt upgrade:", err)
		os.Exit(1)
	}
	fmt.Printf("gt 已升级到 v%s\n", result.Version)
	fmt.Printf("  源码: %s\n", result.Source)
	fmt.Printf("  命令: %s\n", result.Binary)
}
