package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/pdxrlj/gt"
)

func updateProject(args []string) {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	path := flags.String("p", "", "项目目录（默认当前目录）")
	templates := flags.Bool("templates", false, "同时更新模板文件（会跳过本地已修改的业务代码）")
	noBackup := flags.Bool("no-backup", false, "不备份被覆盖的文件")
	dryRun := flags.Bool("dry-run", false, "只报告改动，不写入")
	force := flags.Bool("force", false, "覆盖本地已修改的文件")
	if err := flags.Parse(reorderFlags(args, nil)); err != nil {
		os.Exit(2)
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "gt update: 不接受位置参数，请用 -p 指定项目目录")
		os.Exit(2)
	}

	result, err := gt.Update(gt.UpdateOptions{
		Path:      *path,
		Templates: *templates,
		Backup:    !*noBackup,
		DryRun:    *dryRun,
		Force:     *force,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "gt update:", err)
		os.Exit(1)
	}

	if *dryRun {
		fmt.Printf("[试运行] 项目 %s  %s -> %s\n", result.Project, result.FromVersion, result.ToVersion)
	} else {
		fmt.Printf("项目 %s 已更新: %s -> %s\n", result.Project, result.FromVersion, result.ToVersion)
	}
	printChanges("框架", result.Framework)
	printChanges("模板", result.Templates)
	if result.BackupDir != "" {
		fmt.Printf("备份目录: %s\n", result.BackupDir)
	}
	if result.SkippedByUser > 0 {
		fmt.Printf("跳过 %d 个本地已修改的文件（如需强制覆盖加 -force）\n", result.SkippedByUser)
	}
	if result.TidyNeeded {
		fmt.Println("提示: 数据库框架依赖已更新，请进入项目目录执行 go mod tidy 后再构建")
	}
}

func printChanges(label string, changes []gt.FileChange) {
	if len(changes) == 0 {
		return
	}
	gt.SortChanges(changes)
	visible := 0
	for _, c := range changes {
		if c.Action != "unchanged" {
			visible++
		}
	}
	if visible == 0 {
		return
	}
	fmt.Printf("%s文件:\n", label)
	for _, c := range changes {
		if c.Action == "unchanged" {
			continue // 无变化的不逐行显示，避免刷屏
		}
		detail := c.Reason
		if detail == "" {
			detail = c.Action
		}
		fmt.Printf("  %-10s %-40s %s\n", c.Action, c.Path, detail)
	}
}
