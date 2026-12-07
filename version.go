package gt

// Version 是脚手架版本，写入生成项目的 .gt-manifest.json，
// upgrade / update 用它判断是否需要更新。
const Version = "1.1.0"

// SourceDir 由构建脚本通过 -ldflags "-X ...SourceDir=<路径>" 注入，
// 记录 gt 命令的源码仓库位置，供 upgrade 使用。手动 go install 时为空，
// upgrade 会退回到当前目录与 module cache 查找。
var SourceDir string
