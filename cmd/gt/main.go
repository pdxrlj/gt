package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pdxrlj/gt"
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
	fmt.Fprintln(w, "  gt upgrade -from D:/code/gt")
}
