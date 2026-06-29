//go:build windows

package data

import "embed"

//go:embed xray.exe
var XrayData embed.FS
