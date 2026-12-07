package gt

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DevOptions 描述一次 gt dev 的行为。
type DevOptions struct {
	Path  string   // 项目目录，默认当前目录
	Watch bool     // 源码变化时是否自动重启
	Args  []string // 透传给程序的参数
}

// Dev 在指定项目目录启动服务。
func Dev(opts DevOptions) error {
	root := opts.Path
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("读取当前目录失败: %w", err)
		}
		root = cwd
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return fmt.Errorf("%s 不是 Go 项目（缺少 go.mod）", root)
	}
	if _, err := os.Stat(filepath.Join(root, "main.go")); err != nil {
		return fmt.Errorf("%s 缺少 main.go，无法启动服务", root)
	}

	if !opts.Watch {
		cmd := startDev(root, opts.Args)
		return waitDev(cmd)
	}
	return watchDev(root, opts.Args)
}

// startDev 启动 go run .，标准输入输出直接继承终端。
func startDev(root string, args []string) *exec.Cmd {
	argv := append([]string{"run", "."}, args...)
	cmd := exec.Command("go", argv...)
	cmd.Dir = root
	cmd.Env = os.Environ()
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	_ = cmd.Start()
	return cmd
}

// waitDev 等待子进程，收到中断信号时结束进程组。
func waitDev(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return fmt.Errorf("启动失败")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	select {
	case <-sig:
		stopDev(cmd)
		<-done
		return nil
	case err := <-done:
		return err
	}
}

// watchDev 监控源码变化，变化后自动重启服务。
func watchDev(root string, args []string) error {
	snapshot, err := scanSources(root)
	if err != nil {
		return err
	}

	cmd := startDev(root, args)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-sig:
			stopDev(cmd)
			<-done
			return nil
		case err := <-done:
			// 服务自行退出（编译错误或程序结束）时不再空等文件变化。
			return err
		case <-ticker.C:
			current, err := scanSources(root)
			if err != nil {
				continue
			}
			if sourcesChanged(snapshot, current) {
				snapshot = current
				fmt.Fprintln(os.Stderr, "\n[gt dev] 检测到源码变化，重启服务...")
				stopDev(cmd)
				<-done
				cmd = startDev(root, args)
				done = make(chan error, 1)
				go func(c *exec.Cmd, ch chan error) { ch <- c.Wait() }(cmd, done)
			}
		}
	}
}

// stopDev 结束 go run 及其启动的服务进程。
func stopDev(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		// go run 会派生真正的服务进程，必须结束整棵进程树。
		_ = exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F").Run()
		return
	}
	_ = cmd.Process.Kill()
}

var devSkipDirs = map[string]bool{
	".git": true, ".gt-backup": true, "vendor": true, "bin": true, "tmp": true,
}

// scanSources 收集需要监听的源文件及其修改时间与大小。
func scanSources(root string) (map[string]int64, error) {
	out := make(map[string]int64)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || devSkipDirs[d.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, ".yaml") &&
			!strings.HasSuffix(name, ".yml") && name != ".env" && name != "go.mod" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		out[filepath.ToSlash(rel)] = info.ModTime().UnixNano() + info.Size()
		return nil
	})
	return out, err
}

func sourcesChanged(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return true
	}
	for k, v := range b {
		if a[k] != v {
			return true
		}
	}
	return false
}
