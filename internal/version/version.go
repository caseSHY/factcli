// Package version 提供整个项目唯一的版本号来源。
//
// 版本号格式固定为 0.0.x.a，发布后只允许修改第三段 x 位的数字
// （例如 0.0.3.a → 0.0.4.a）。构建时可通过
// -ldflags "-X main.version=..." 覆盖二进制内嵌版本；
// 默认值与发布 tag、Makefile、测试保持一致。
package version

// Version 是构建时版本源：权威事实来自仓库根 facts.json5 的 project.version，
// 由 facts sync 写入本常量；发布构建仍可用 -X main.version 覆盖。
const Version = "0.0.11.a"
