package frontend

import (
	"embed"
	"io/fs"
)

//go:embed dist/*
var distFS embed.FS

// Dist 提供访问嵌入的前端资源（已经剔除了dist目录前缀）
var Dist fs.FS

func init() {
	// 创建剔除嵌套 dist 目录的 fs.FS
	var err error
	Dist, err = fs.Sub(distFS, "dist")
	if err != nil {
		panic("failed to sub dist fs: " + err.Error())
	}
}

// GetEmbeddedFS 返回原始的embed.FS，用于需要ReadFile方法的场景（路径包含dist/前缀）
func GetEmbeddedFS() *embed.FS {
	return &distFS
}

// ReadFile 从嵌入的文件系统中读取文件（使用剔除dist前缀的路径）
func ReadFile(path string) ([]byte, error) {
	return distFS.ReadFile("dist/" + path)
}
