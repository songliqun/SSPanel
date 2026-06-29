package embed

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"xray-proxy/data"
)

// Extract 将嵌入的 xray 二进制文件和配置文件解压到目标目录
// apiPort 用于替换配置文件中的 {{port}} 占位符
func Extract(targetDir string, apiPort int) (binaryPath, configPath string, err error) {
	// 创建目标目录
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return "", "", fmt.Errorf("创建目录 %s 失败: %w", targetDir, err)
	}

	// 根据平台确定二进制文件名
	xrayName := "xray"
	if runtime.GOOS == "windows" {
		xrayName = "xray.exe"
	}

	// 提取 xray 二进制文件
	xrayBytes, err := data.XrayData.ReadFile(xrayName)
	if err != nil {
		return "", "", fmt.Errorf("读取嵌入的 xray 二进制失败: %w", err)
	}

	binaryPath = filepath.Join(targetDir, xrayName)
	if err := os.WriteFile(binaryPath, xrayBytes, 0755); err != nil {
		return "", "", fmt.Errorf("写入 xray 二进制文件失败: %w", err)
	}
	log.Printf("[Info] 提取 xray 二进制: %s (%d bytes)", binaryPath, len(xrayBytes))

	// 提取配置文件并替换占位符
	configBytes, err := data.ConfigData.ReadFile("config.json")
	if err != nil {
		return "", "", fmt.Errorf("读取嵌入的配置文件失败: %w", err)
	}

	configContent := strings.ReplaceAll(string(configBytes), "{{port}}", strconv.Itoa(apiPort))

	configPath = filepath.Join(targetDir, "config.json")
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		return "", "", fmt.Errorf("写入配置文件失败: %w", err)
	}
	log.Printf("[Info] 提取 xray 配置: %s (apiPort: %d)", configPath, apiPort)

	return binaryPath, configPath, nil
}

// ExtractTemp 解压到临时目录（程序退出时自动清理）
func ExtractTemp(apiPort int) (binaryPath, configPath string, cleanup func(), err error) {
	// 创建临时目录
	tmpDir, err := os.MkdirTemp("", "xray-proxy-*")
	if err != nil {
		return "", "", nil, fmt.Errorf("创建临时目录失败: %w", err)
	}

	// 设置清理函数
	cleanup = func() {
		_ = os.RemoveAll(tmpDir)
	}

	// 解压
	binaryPath, configPath, err = Extract(tmpDir, apiPort)
	if err != nil {
		cleanup()
		return "", "", nil, err
	}

	log.Printf("[Info] xray 已解压到临时目录: %s", tmpDir)
	return binaryPath, configPath, cleanup, nil
}
