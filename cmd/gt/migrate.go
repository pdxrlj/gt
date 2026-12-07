package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pdxrlj/gt"
)

func migrateProject(args []string) {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	path := flags.String("p", "", "项目目录（默认当前目录）")
	noBackup := flags.Bool("no-backup", false, "不备份原文件")
	dryRun := flags.Bool("dry-run", false, "只报告迁移计划，不写入")
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "gt migrate: 不接受位置参数，请用 -p 指定项目目录")
		os.Exit(2)
	}

	result, err := gt.Migrate(gt.MigrateOptions{
		Path:   *path,
		Backup: !*noBackup,
		DryRun: *dryRun,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gt migrate:", err)
		os.Exit(1)
	}
	if *dryRun {
		fmt.Printf("[试运行] 项目 %s (%s)\n", result.Project, result.Module)
	} else {
		fmt.Printf("项目 %s 已迁移到新目录结构\n", result.Project)
	}
	for _, m := range result.Moved {
		fmt.Printf("  移动   %s\n", m)
	}
	for _, f := range result.Written {
		fmt.Printf("  生成   %s\n", f)
	}
	if result.BackupDir != "" {
		fmt.Printf("备份目录: %s\n", result.BackupDir)
	}
}
