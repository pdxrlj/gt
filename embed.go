// Package gt 提供可复用的 HTTP 框架与 gt new 项目脚手架。
package gt

import "embed"

//go:embed framework
var frameworkFS embed.FS

//go:embed templates/project
var projectFS embed.FS

//go:embed templates/migrate
var migrateFS embed.FS

// FrameworkFS 返回框架源码（生成项目时会复制到项目内并替换 module 路径）。
func FrameworkFS() embed.FS { return frameworkFS }

// ProjectFS 返回项目模板源码。
func ProjectFS() embed.FS { return projectFS }

// MigrateFS 返回 gt migrate 用的迁移模板源码。
func MigrateFS() embed.FS { return migrateFS }
