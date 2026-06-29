// Package data 包含嵌入的 xray 配置文件
package data

import "embed"

//go:embed config.json
var ConfigData embed.FS
