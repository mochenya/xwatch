// Package version 提供构建时注入的版本信息。
package version

import "runtime/debug"

var (
	// Version 是发布构建注入的完整版本标签，本地开发构建默认为 dev。
	Version = "dev"
	// Commit 是发布构建注入的提交哈希，本地开发构建默认为 none。
	Commit = "none"
	// Date 是发布构建注入的提交时间，本地开发构建默认为 unknown。
	Date = "unknown"
)

// Info 描述一次构建的版本、提交与构建时间。
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// Current 返回当前构建的版本信息。
// 发布构建优先使用链接阶段注入的值，未注入的字段回退到 Go 模块构建信息，便于源码安装时识别版本。
func Current() Info {
	info := Info{Version: Version, Commit: Commit, Date: Date}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return info
	}
	if info.Version == "dev" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		info.Version = bi.Main.Version
	}
	for _, setting := range bi.Settings {
		switch setting.Key {
		case "vcs.revision":
			if info.Commit == "none" && setting.Value != "" {
				info.Commit = setting.Value
				if len(info.Commit) > 7 {
					info.Commit = info.Commit[:7]
				}
			}
		case "vcs.time":
			// 提交时间已经由 Go 工具链格式化为 RFC3339，这里直接作为构建时间展示。
			if info.Date == "unknown" && setting.Value != "" {
				info.Date = setting.Value
			}
		}
	}
	return info
}
