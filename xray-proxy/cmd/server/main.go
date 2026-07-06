package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"xray-proxy/data"
	"xray-proxy/internal/certgen"
	"xray-proxy/internal/config"
	"xray-proxy/internal/embed"
	"xray-proxy/internal/proxy"
	"xray-proxy/internal/traffic"
	"xray-proxy/internal/xray"
)

var (
	configFile  = flag.String("config", "", "配置文件路径（可选）")
	showVersion = flag.Bool("version", false, "显示版本信息")
	dataDir     = flag.String("data-dir", "", "数据目录（xray 解压位置，默认为程序旁边的 runtime 目录）")
)

func main() {
	flag.Parse()

	if *showVersion {
		fmt.Println("xray-proxy version 1.0.0")
		os.Exit(0)
	}

	// 加载配置
	cfg, err := loadConfig(*configFile)
	if err != nil {
		log.Fatalf("[Fatal] 加载配置失败: %v", err)
	}

	// 确定数据目录
	if *dataDir == "" {
		execPath, err := os.Executable()
		if err != nil {
			execPath = "."
		}
		execDir := filepath.Dir(execPath)
		*dataDir = filepath.Join(execDir, "runtime")
	}

	// 从嵌入文件系统解压 xray（如果已存在且完整则跳过）
	binaryPath, configPath, err := extractXray(*dataDir, cfg.XrayAPIPort)
	if err != nil {
		log.Fatalf("[Fatal] 提取 xray 失败: %v", err)
	}

	// 配置文件中的路径可以覆盖
	if cfg.XrayBinary != "" {
		binaryPath = cfg.XrayBinary
	}
	if cfg.XrayConfig != "" {
		configPath = cfg.XrayConfig
	}

	log.Printf("[Info] 配置: 监听=%s, 上游=%s", cfg.Listen, cfg.XrayAPIAddr())
	log.Printf("[Info] xray 二进制: %s", binaryPath)
	log.Printf("[Info] xray 配置: %s", configPath)

	// 创建流量监控器（由 xray-proxy 负责差值计算，gRPC 流式推送模式）
	trafficMonitor := traffic.NewMonitor(traffic.MonitorConfig{
		XrayAddr: cfg.XrayAPIAddr(),
		APIKey:   cfg.APIKey,
		Interval: 5 * time.Second,
	})

	// 创建 xray 管理器
	xrayMgr := xray.New(binaryPath, configPath, cfg.XrayAPIPort)
	xrayMgr.OnStatusChanged = func(running bool) {
		if running {
			log.Println("[Info] xray 状态: 运行中")
			trafficMonitor.OnXrayStatusChanged(true)
		} else {
			log.Println("[Warn] xray 状态: 已停止")
			trafficMonitor.OnXrayStatusChanged(false)
		}
	}

	// 启动 xray 进程
	log.Println("[Info] 正在启动 xray...")
	if err := xrayMgr.Start(); err != nil {
		log.Fatalf("[Fatal] 启动 xray 失败: %v", err)
	}

	// 等待 xray API 端口就绪
	log.Println("[Info] 等待 xray API gRPC 端口就绪...")
	if err := xrayMgr.WaitAPIReady(30 * time.Second); err != nil {
		log.Fatalf("[Fatal] xray API 端口就绪超时: %v", err)
	}

	// 创建流量流式 gRPC Server（供 Panel 侧连接）
	trafficGRPCServer := traffic.NewGRPCServer(trafficMonitor)

	// 启动流量监控（在代理之前，确保监控在 Xray 就绪后开始）
	trafficMonitor.Start()
	trafficMonitor.OnXrayStatusChanged(true)

	log.Println("[Info] xray 已就绪，启动代理...")

	// 生成或加载 TLS 证书（用于 gRPC 全链路加密）
	certPath := filepath.Join(*dataDir, "tls", "server.crt")
	keyPath := filepath.Join(*dataDir, "tls", "server.key")
	certPEM, keyPEM, err := certgen.Generate(certPath, keyPath)
	if err != nil {
		log.Fatalf("[Fatal] 生成 TLS 证书失败: %v", err)
	}

	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		log.Fatalf("[Fatal] 加载 TLS 密钥对失败: %v", err)
	}

	log.Printf("[Info] TLS 证书已就绪 (cert=%s, key=%s)", certPath, keyPath)

	// 创建并启动统一代理服务器（gRPC 中转 + HTTP 管理 + 流量流式服务）
	srv := proxy.New(proxy.ServerConfig{
		ListenAddr:     cfg.Listen,
		UpstreamAddr:   cfg.XrayAPIAddr(),
		APIKey:         cfg.APIKey,
		XrayMgr:        xrayMgr,
		TrafficServer:  trafficGRPCServer,
		TLSCertPEM:     certPEM,
		TLSKeyPEM:      keyPEM,
	})

	if err := srv.Start(); err != nil {
		log.Fatalf("[Fatal] 启动代理失败: %v", err)
	}

	log.Println("[Info] ========================================")
	log.Println("[Info] xray-proxy 已完全启动")
	log.Printf("[Info] 统一端口: %s (gRPC 代理 + HTTP 管理 + 流量流式服务)", cfg.Listen)
	log.Printf("[Info]   gRPC 代理:  需认证连接 (API Key: %s)", cfg.APIKey)
	log.Printf("[Info]   HTTP 管理:  http://<addr>:<port>/status (Header: X-API-Key)")
	log.Printf("[Info]   流量流式服务: 同端口 (gRPC StreamTraffic, Panel 侧连接此端口)")
	log.Printf("[Info]   xray API:  %s", cfg.XrayAPIAddr())
	log.Println("[Info] ========================================")

	// 等待中断信号
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigChan
	log.Printf("[Info] 收到信号 %s，正在关闭...", sig)

	// 优雅关闭
	trafficMonitor.Stop()
	srv.Stop()
	xrayMgr.Stop()
	xrayMgr.Wait()

	log.Println("[Info] xray-proxy 已关闭")
}

// extractXray 从嵌入文件系统解压 xray 到指定目录
// 二进制文件已存在时跳过提取，但配置文件总是重新生成（因为端口可能变化）
func extractXray(targetDir string, apiPort int) (binaryPath, configPath string, err error) {
	// 根据平台确定二进制文件名
	xrayName := "xray"
	if runtime.GOOS == "windows" {
		xrayName = "xray.exe"
	}
	binaryPath = filepath.Join(targetDir, xrayName)
	configPath = filepath.Join(targetDir, "config.json")

	// 如果二进制文件已存在，跳过提取二进制
	if _, err := os.Stat(binaryPath); err == nil {
		log.Printf("[Info] xray 二进制已存在，跳过提取: %s", binaryPath)
		_ = os.Chmod(binaryPath, 0755)
	} else {
		log.Printf("[Info] 从嵌入文件系统提取 xray 到 %s ...", targetDir)
		binaryPath, configPath, err = embed.Extract(targetDir, apiPort)
		if err != nil {
			return "", "", err
		}
		return binaryPath, configPath, nil
	}

	// 配置文件总是重新生成（包含端口占位符替换）
	configBytes, readErr := data.ConfigData.ReadFile("config.json")
	if readErr != nil {
		return "", "", fmt.Errorf("读取嵌入的配置文件失败: %w", readErr)
	}
	configContent := strings.ReplaceAll(string(configBytes), "{{port}}", strconv.Itoa(apiPort))
	if writeErr := os.WriteFile(configPath, []byte(configContent), 0644); writeErr != nil {
		return "", "", fmt.Errorf("写入配置文件失败: %w", writeErr)
	}
	log.Printf("[Info] xray 配置已更新: %s (apiPort: %d)", configPath, apiPort)

	return binaryPath, configPath, nil
}

func loadConfig(path string) (*config.Config, error) {
	if path != "" {
		return config.LoadConfig(path)
	}
	defaultPaths := []string{"config.yaml", "./config.yaml"}
	for _, p := range defaultPaths {
		if _, err := os.Stat(p); err == nil {
			return config.LoadConfig(p)
		}
	}
	return config.LoadDefault()
}
