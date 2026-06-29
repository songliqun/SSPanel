package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// 默认值
const (
	DefaultListen      = "0.0.0.0:10086"
	DefaultXrayAPIPort = 10085
	DefaultAPIKey      = "xray-proxy-secret-key"
)

// Config 代理配置
type Config struct {
	// 统一监听地址（gRPC 代理 + HTTP 管理共用）
	Listen string

	// Xray 二进制文件路径（空表示使用嵌入）
	XrayBinary string

	// Xray 配置文件路径（空表示使用嵌入）
	XrayConfig string

	// Xray API gRPC 端口（xray 内部使用的 API 端口）
	XrayAPIPort int

	// 认证 API Key（gRPC 代理和 HTTP 管理共用）
	APIKey string
}

// LoadDefault 加载默认配置（仅使用环境变量）
func LoadDefault() (*Config, error) {
	return &Config{
		Listen:       getEnv("XRAY_PROXY_LISTEN", DefaultListen),
		XrayBinary:   getEnv("XRAY_BINARY", ""),
		XrayConfig:   getEnv("XRAY_CONFIG", ""),
		XrayAPIPort:  getEnvInt("XRAY_API_PORT", DefaultXrayAPIPort),
		APIKey:       getEnv("XRAY_API_KEY", DefaultAPIKey),
	}, nil
}

// LoadConfig 从 YAML 文件加载配置
func LoadConfig(path string) (*Config, error) {
	cfg, _ := LoadDefault()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	type yamlConfig struct {
		Listen      string `yaml:"listen"`
		XrayBinary  string `yaml:"xray_binary"`
		XrayConfig  string `yaml:"xray_config"`
		XrayAPIPort int    `yaml:"xray_api_port"`
		APIKey      string `yaml:"api_key"`
	}

	var yc yamlConfig
	if err := yaml.Unmarshal(data, &yc); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}

	if yc.Listen != "" {
		cfg.Listen = yc.Listen
	}
	if yc.XrayBinary != "" {
		cfg.XrayBinary = yc.XrayBinary
	}
	if yc.XrayConfig != "" {
		cfg.XrayConfig = yc.XrayConfig
	}
	if yc.XrayAPIPort != 0 {
		cfg.XrayAPIPort = yc.XrayAPIPort
	}
	if yc.APIKey != "" {
		cfg.APIKey = yc.APIKey
	}

	return cfg, nil
}

// XrayAPIAddr 返回 Xray API 的连接地址
func (c *Config) XrayAPIAddr() string {
	return fmt.Sprintf("127.0.0.1:%d", c.XrayAPIPort)
}

// 辅助函数
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if v, err := strconv.Atoi(value); err == nil {
			return v
		}
	}
	return defaultValue
}

func (c *Config) ParseListenAddr() (string, string) {
	parts := strings.Split(c.Listen, ":")
	if len(parts) < 2 {
		return c.Listen, ""
	}
	host := strings.Join(parts[:len(parts)-1], ":")
	port := parts[len(parts)-1]
	return host, port
}
