package gt

// Version 是脚手架版本，写入生成项目的 .gt-manifest.json，
// upgrade / update 用它判断是否需要更新。
const Version = "1.1.0"

// SourceDir 由构建脚本通过 -ldflags "-X ...SourceDir=<路径>" 注入，
// 记录 gt 命令的源码仓库位置，供 upgrade 使用。手动 go install 时为空，
// upgrade 会退回到当前目录与 module cache 查找。
var SourceDir string

// Commit 由构建脚本注入当前 git commit，用于启动时检查是否有新版本。
var Commit string

// CommitTime 由构建脚本注入当前 commit 的提交时间（RFC3339），
// 用于规避 GitHub API 缓存延迟造成的误报：本地提交比 API 返回的更新时不提示。
var CommitTime string

// checkURL 是版本检查接口，返回最新 commit 信息。
const checkURL = "https://api.github.com/repos/pdxrlj/gt_template/commits/master"
