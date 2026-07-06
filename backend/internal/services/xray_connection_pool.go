package services

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"sync"
	"time"

	stdnet "net"

	command "github.com/xtls/xray-core/app/proxyman/command"
	statsService "github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)


// ConnectionPool 管理所有与 Xray/xray-proxy 的长连接
type ConnectionPool struct {
	mu       sync.RWMutex
	clients  map[string]*pooledClient // key = "host:port"
	stopChan chan struct{}
	wg       sync.WaitGroup
}

type pooledClient struct {
	server   ServerConfig
	addr     string
	conn     *grpc.ClientConn
	hsClient command.HandlerServiceClient
	ssClient statsService.StatsServiceClient
	lastUsed time.Time
	healthy  bool
}

type ServerConfig struct {
	Host     string
	Port     int
	APIKey   string
	TLSCert  string // xray-proxy TLS 公钥证书 PEM（可选，为空时使用非加密连接）
	Timeout  int
}

// 全局连接池实例
var globalPool *ConnectionPool

// InitConnectionPool 初始化全局连接池
func InitConnectionPool() {
	globalPool = &ConnectionPool{
		clients:  make(map[string]*pooledClient),
		stopChan: make(chan struct{}),
	}

	// 启动健康检查后台 goroutine
	globalPool.wg.Add(1)
	go globalPool.healthCheckLoop()

	log.Println("[ConnectionPool] 连接池已初始化")
}

// StopConnectionPool 停止连接池，关闭所有连接
func StopConnectionPool() {
	if globalPool == nil {
		return
	}
	close(globalPool.stopChan)
	globalPool.wg.Wait()

	globalPool.mu.Lock()
	defer globalPool.mu.Unlock()

	for key, pc := range globalPool.clients {
		pc.conn.Close()
		log.Printf("[ConnectionPool] 已关闭连接: %s", key)
	}
	globalPool.clients = make(map[string]*pooledClient)
	log.Println("[ConnectionPool] 连接池已停止")
}

// GetClientKey 生成服务器连接键
func GetClientKey(host string, port int) string {
	return fmt.Sprintf("%s:%d", host, port)
}

// GetClient 获取或创建指定服务器的长连接客户端
// 返回的客户端不需要调用 Close()
func GetClient(cfg ServerConfig) (*XrayAPIClient, error) {
	if globalPool == nil {
		return nil, fmt.Errorf("connection pool not initialized")
	}

	key := GetClientKey(cfg.Host, cfg.Port)

	globalPool.mu.Lock()
	pc, exists := globalPool.clients[key]
	if !exists {
		var err error
		pc, err = globalPool.newPooledClient(key, cfg)
		if err != nil {
			globalPool.mu.Unlock()
			return nil, fmt.Errorf("failed to create connection: %w", err)
		}
		globalPool.clients[key] = pc
		log.Printf("[ConnectionPool] 新连接建立: %s", key)
	}
	pc.lastUsed = time.Now()
	globalPool.mu.Unlock()

	if !pc.healthy {
		return nil, fmt.Errorf("connection to %s is currently unhealthy", key)
	}

	// 从持久连接创建 API 客户端（不拥有连接，不调用 Close）
	return globalPool.buildClient(pc.conn, pc.server.Timeout), nil
}

// ResetClient 重建指定服务器的连接（连接状态异常时调用）
func ResetClient(host string, port int) {
	if globalPool == nil {
		return
	}
	key := GetClientKey(host, port)

	globalPool.mu.Lock()
	defer globalPool.mu.Unlock()

	if pc, exists := globalPool.clients[key]; exists {
		_ = globalPool.resetClient(key, pc)
		log.Printf("[ConnectionPool] 连接已重置: %s", key)
	}
}

// resetClient 内部方法：关闭并重建连接（调用方必须持有 mu 锁）
func (p *ConnectionPool) resetClient(key string, pc *pooledClient) error {
	pc.conn.Close()

	var err error
	newPc, err := p.newPooledClient(key, pc.server)
	if err != nil {
		pc.healthy = false
		return err
	}

	*pc = *newPc
	return nil
}

// RemoveClient 移除指定服务器的连接（服务器被删除或禁用时调用）
func RemoveClient(host string, port int) {
	if globalPool == nil {
		return
	}
	key := GetClientKey(host, port)

	globalPool.mu.Lock()
	defer globalPool.mu.Unlock()

	if pc, exists := globalPool.clients[key]; exists {
		pc.conn.Close()
		delete(globalPool.clients, key)
		log.Printf("[ConnectionPool] 连接已移除: %s", key)
	}
}

// newPooledClient 创建新的池化客户端
func (p *ConnectionPool) newPooledClient(key string, cfg ServerConfig) (*pooledClient, error) {
	if cfg.Port == 0 {
		cfg.Port = 10086
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30
	}

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)

	// 确保有 TLS 证书（没有则自动获取）
	certPEM := cfg.TLSCert
	if certPEM == "" {
		var err error
		certPEM, err = fetchTLSCert(addr)
		if err != nil {
			return nil, fmt.Errorf("获取 TLS 证书失败: %w", err)
		}
		log.Printf("[ConnectionPool] %s: TLS 证书已自动获取", addr)
		cfg.TLSCert = certPEM // 更新配置，后续重连不再重复获取
	}

	opts := []grpc.DialOption{
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(1024 * 1024 * 1024)),
		grpc.WithTransportCredentials(insecure.NewCredentials()), // TLS 已在拨号函数内完成
		grpc.WithContextDialer(poolTLSDialFunc(cfg.APIKey, certPEM)),
	}

	conn, err := grpc.Dial(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to dial %s: %w", addr, err)
	}

	hsClient := command.NewHandlerServiceClient(conn)
	ssClient := statsService.NewStatsServiceClient(conn)

	return &pooledClient{
		server:   cfg,
		addr:     addr,
		conn:     conn,
		hsClient: hsClient,
		ssClient: ssClient,
		lastUsed: time.Now(),
		healthy:  true,
	}, nil
}

// buildClient 从已有 gRPC 连接构建 API 客户端（客户端不拥有连接）
func (p *ConnectionPool) buildClient(conn *grpc.ClientConn, timeout int) *XrayAPIClient {
	hsClient := command.NewHandlerServiceClient(conn)
	ssClient := statsService.NewStatsServiceClient(conn)

	if timeout == 0 {
		timeout = 30
	}

	return &XrayAPIClient{
		conn:     conn,
		timeout:  timeout,
		hsClient: &hsClient,
		ssClient: &ssClient,
		pooled:   true, // 标记为池化连接，Close() 不关闭底层连接
	}
}

// reconnect 重新建立连接
func (p *ConnectionPool) reconnect(key string, pc *pooledClient) error {
	pc.conn.Close()

	var err error
	newPc, err := p.newPooledClient(key, pc.server)
	if err != nil {
		pc.healthy = false
		return err
	}

	*pc = *newPc
	log.Printf("[ConnectionPool] 连接已重建: %s", key)
	return nil
}

// healthCheckLoop 后台健康检查循环
func (p *ConnectionPool) healthCheckLoop() {
	defer p.wg.Done()

	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-p.stopChan:
			return
		case <-ticker.C:
			p.checkHealth()
		}
	}
}

// checkHealth 对所有连接执行健康检查
func (p *ConnectionPool) checkHealth() {
	// 先拷贝快照，避免长时间持有锁
	p.mu.RLock()
	snapshot := make(map[string]string, len(p.clients))
	for key := range p.clients {
		snapshot[key] = ""
	}
	p.mu.RUnlock()

	if len(snapshot) == 0 {
		return
	}

	for key := range snapshot {
		p.mu.Lock()
		pc, ok := p.clients[key]
		if !ok {
			p.mu.Unlock()
			continue
		}

		if !pc.healthy {
			// 尝试重建不健康的连接
			if err := p.reconnect(key, pc); err != nil {
				log.Printf("[ConnectionPool] 重建连接失败 %s: %v", key, err)
			}
			p.mu.Unlock()
			continue
		}

		// 使用 ListInbounds 快速探测连接是否可用（gRPC health check 不被 xray-proxy 支持）
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := pc.hsClient.ListInbounds(ctx, &command.ListInboundsRequest{})
		cancel()

		if err != nil {
			log.Printf("[ConnectionPool] 连接不健康 %s: %v，尝试重建", key, err)
			pc.healthy = false
			_ = p.reconnect(key, pc)
		}
		p.mu.Unlock()
	}
}

// GetServerConfig 从 models.Server 构建 ServerConfig
func GetServerConfig(host string, port int, apiKey string) ServerConfig {
	return ServerConfig{
		Host:    host,
		Port:    port,
		APIKey:  apiKey,
		Timeout: 30,
	}
}

// GetServerConfigTLS 从 models.Server 构建带 TLS 的 ServerConfig
func GetServerConfigTLS(host string, port int, apiKey string, tlsCert string) ServerConfig {
	return ServerConfig{
		Host:    host,
		Port:    port,
		APIKey:  apiKey,
		TLSCert: tlsCert,
		Timeout: 30,
	}
}

// poolTLSDialFunc 连接池专用的 TLS + 认证拨号函数
// 流程：TCP → TLS 握手 → 发送认证标识 → 返回加密连接
func poolTLSDialFunc(apiKey string, certPEM string) func(ctx context.Context, addr string) (stdnet.Conn, error) {
	return func(ctx context.Context, addr string) (stdnet.Conn, error) {
		deadline, _ := ctx.Deadline()
		timeout := 10 * time.Second
		if !deadline.IsZero() {
			timeout = time.Until(deadline)
			if timeout <= 0 {
				timeout = 10 * time.Second
			}
		}

		conn, err := stdnet.DialTimeout("tcp", addr, timeout)
		if err != nil {
			return nil, fmt.Errorf("TCP连接失败: %w", err)
		}

		tlsConfig, err := makeTLSClientConfig(certPEM)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("构建TLS配置失败: %w", err)
		}

		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			conn.Close()
			return nil, fmt.Errorf("TLS握手失败: %w", err)
		}

		authBytes := []byte(fmt.Sprintf("OK %s\x00", apiKey))
		if _, err := tlsConn.Write(authBytes); err != nil {
			tlsConn.Close()
			return nil, fmt.Errorf("发送认证信息失败: %w", err)
		}

		return tlsConn, nil
	}
}
