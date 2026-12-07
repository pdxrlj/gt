package main

import "strings"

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
