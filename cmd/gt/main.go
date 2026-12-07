package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/pdxrlj/gt_template"
)

func main() {
	// 版本检查写入 stderr：即使有提示也不会污染 new/version 的正常输出。
	if notice := gt.CheckUpdate(); notice != nil {
		fmt.Fprintln(os.Stderr, notice.FormatNotice())
		fmt.Fprintln(os.Stderr)
	}

	if len(os.Args) < 2 {
		printBanner(os.Stdout)
		usage(os.Stdout)
		return
	}

	switch os.Args[1] {
	case "new":
		newProject(os.Args[2:])
	case "dev":
		devProject(os.Args[2:])
	case "migrate":
		migrateProject(os.Args[2:])
	case "update":
		updateProject(os.Args[2:])
	case "upgrade":
		upgradeTool(os.Args[2:])
	case "version":
		versionInfo(os.Args[2:])
	case "help", "-h", "--help":
		printBanner(os.Stdout)
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "gt: 未知命令 %q\n\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(2)
	}
}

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
	fmt.Fprintf(w, "  提交:     %s\n", valueOr(gt.EffectiveCommit(), "未知"))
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
}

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

// reorderFlags 让 flag 选项写在项目名前后都能生效（Go flag 默认遇到首个非 flag 参数即停止）。
func reorderFlags(args []string, boolFlags map[string]bool) []string {
	var flagArgs, positionals []string
	if boolFlags == nil {
		boolFlags = make(map[string]bool)
	}
	// 布尔开关即使写成 -flag value 形式也不应吞掉后面的位置参数。
	for name := range boolFlags {
		boolFlags[name] = true
	}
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
	fmt.Fprintln(w, "  gt dev [-p 项目目录] [-main 入口包] [-watch] [-- 程序参数]")
	fmt.Fprintln(w, "  gt migrate [-p 项目目录] [-dry-run] [-no-backup]")
	fmt.Fprintln(w, "  gt update [-p 项目目录] [-templates] [-dry-run] [-force] [-no-backup]")
	fmt.Fprintln(w, "  gt upgrade [-from 源码目录]")
	fmt.Fprintln(w, "  gt version [-plain] [-verbose]")
	fmt.Fprintln(w, "  gt help")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "update 默认只更新 framework/ 内未被你修改的文件，并先备份；")
	fmt.Fprintln(w, "模板生成后的业务代码默认不动，需要时用 -templates。")
	fmt.Fprintln(w, "upgrade 从源码重新构建并安装 gt 命令本身。")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "示例:")
	fmt.Fprintln(w, "  gt new demo")
	fmt.Fprintln(w, "  gt new demo -o D:/code -module github.com/me/demo")
	fmt.Fprintln(w, "  cd my-project && gt dev")
	fmt.Fprintln(w, "  gt dev -p D:/code/my-project -watch")
	fmt.Fprintln(w, "  cd my-project && gt update")
	fmt.Fprintln(w, "  gt update -p D:/code/my-project -dry-run")
	fmt.Fprintln(w, "  gt upgrade -from D:/code/gt_template")
}
