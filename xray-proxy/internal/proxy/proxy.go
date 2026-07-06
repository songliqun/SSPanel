package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"xray-proxy/internal/xray"

	"google.golang.org/grpc"
)

// ============================================================
// 认证
// ============================================================

type Authenticator interface {
	Authenticate(key string) error
}

type SimpleAuth struct {
	apiKey string
}

func NewSimpleAuth(apiKey string) *SimpleAuth {
	return &SimpleAuth{apiKey: apiKey}
}

func (a *SimpleAuth) Authenticate(key string) error {
	if key != a.apiKey {
		return fmt.Errorf("invalid api key")
	}
	return nil
}

// ============================================================
// 代理服务器（gRPC 中转 + HTTP 管理，统一端口）
// ============================================================

type Server struct {
	mu             sync.Mutex
	listenAddr     string
	listener       net.Listener
	upstreamAddr   string
	auth           Authenticator
	apiKey         string
	isRunning      bool
	connCount      int
	connMu         sync.Mutex
	maxConnections int
	xrayMgr        *xray.Manager
	startTime      time.Time
	trafficServer  *grpc.Server
	tlsConfig      *tls.Config
	tlsCertPEM     []byte
}

type ServerConfig struct {
	ListenAddr     string
	UpstreamAddr   string
	APIKey         string
	MaxConnections int
	XrayMgr        *xray.Manager
	TrafficServer  *grpc.Server
	TLSCertPEM     []byte // TLS 公钥证书 PEM（用于 gRPC 加密）
	TLSKeyPEM      []byte // TLS 私钥 PEM（用于 gRPC 加密）
}

func New(cfg ServerConfig) *Server {
	s := &Server{
		listenAddr:     cfg.ListenAddr,
		upstreamAddr:   cfg.UpstreamAddr,
		auth:           NewSimpleAuth(cfg.APIKey),
		apiKey:         cfg.APIKey,
		maxConnections: cfg.MaxConnections,
		xrayMgr:        cfg.XrayMgr,
		startTime:      time.Now(),
		trafficServer:  cfg.TrafficServer,
		tlsCertPEM:     cfg.TLSCertPEM,
	}

	// 从 PEM 数据创建 TLS 配置
	if len(cfg.TLSCertPEM) > 0 && len(cfg.TLSKeyPEM) > 0 {
		cert, err := tls.X509KeyPair(cfg.TLSCertPEM, cfg.TLSKeyPEM)
		if err != nil {
			log.Printf("[Warn] 加载 TLS 密钥对失败: %v", err)
		} else {
			s.tlsConfig = &tls.Config{
				Certificates: []tls.Certificate{cert},
				MinVersion:   tls.VersionTLS12,
			}
		}
	}

	return s
}

func (s *Server) Start() error {
	l, err := net.Listen("tcp", s.listenAddr)
	if err != nil {
		return fmt.Errorf("启动代理监听失败: %w", err)
	}
	s.listener = l
	s.isRunning = true
	if s.maxConnections == 0 {
		s.maxConnections = 100
	}
	log.Printf("[Info] 代理已启动，监听 %s，上游 %s", s.listenAddr, s.upstreamAddr)
	go s.acceptLoop()
	return nil
}

func (s *Server) Stop() error {
	if !s.isRunning {
		return nil
	}
	s.isRunning = false
	if s.listener != nil {
		return s.listener.Close()
	}
	return nil
}

func (s *Server) IsRunning() bool           { return s.isRunning }
func (s *Server) ActiveConnections() int    { s.connMu.Lock(); defer s.connMu.Unlock(); return s.connCount }
func (s *Server) ListenAddr() string        { return s.listenAddr }
func (s *Server) Uptime() time.Duration     { return time.Since(s.startTime) }

// ============================================================
// 连接分派：HTTP 管理 vs gRPC 代理
// ============================================================

func (s *Server) acceptLoop() {
	for s.isRunning {
		conn, err := s.listener.Accept()
		if err != nil {
			if !s.isRunning {
				break
			}
			log.Printf("[Error] 接受连接失败: %v", err)
			continue
		}
		s.connMu.Lock()
		s.connCount++
		n := s.connCount
		s.connMu.Unlock()
		if n > s.maxConnections {
			log.Printf("[Warn] 连接数 %d 超限 %d，拒绝 %s", n, s.maxConnections, conn.RemoteAddr())
			conn.Close()
			s.decConn()
			continue
		}
		go s.routeConnection(conn)
	}
	log.Println("[Info] 代理已停止")
}

// routeConnection 根据连接首字节判断连接类型并路由到对应处理函数
// - 0x16 (TLS ClientHello) → TLS 加密通道（gRPC API + 流量流式）
// - HTTP 方法开头 → HTTP 管理接口
func (s *Server) routeConnection(raw net.Conn) {
	defer func() {
		raw.Close()
		s.decConn()
	}()

	// 设置短暂超时，快速判断连接类型
	_ = raw.SetReadDeadline(time.Now().Add(3 * time.Second))
	firstByte := make([]byte, 1)
	n, err := raw.Read(firstByte)
	raw.SetReadDeadline(time.Time{})

	if err != nil || n == 0 {
		log.Printf("[Warn] 读取连接类型标记失败 %s: %v", raw.RemoteAddr(), err)
		return
	}

	// TLS ClientHello 首字节为 0x16 (ContentType Handshake)
	if firstByte[0] == 0x16 {
		s.handleTLSConnection(&preReadConn{Conn: raw, Buffer: bytes.NewBuffer(firstByte[:n])})
		return
	}

	// HTTP 管理接口：再读取一些字节判断是否为 HTTP 方法
	extra := make([]byte, 7) // GET/POST/HEAD/PUT = 3-4 chars + space
	m, _ := raw.Read(extra)
	buf := append(firstByte[:n], extra[:m]...)

	if isHTTPMethod(buf) {
		wrapped := &preReadConn{Conn: raw, Buffer: bytes.NewBuffer(buf)}
		s.handleHTTP(wrapped, bufio.NewReader(wrapped))
		return
	}

	log.Printf("[Warn] 未知连接类型 %s (首字节: 0x%02x)", raw.RemoteAddr(), firstByte[0])
}

// preReadConn 将已读取的字节与 net.Conn 结合，使后续 Read 优先返回预读数据
type preReadConn struct {
	net.Conn
	*bytes.Buffer
	readDone bool
}

func (c *preReadConn) Read(p []byte) (int, error) {
	if !c.readDone && c.Buffer != nil && c.Buffer.Len() > 0 {
		n, _ := c.Buffer.Read(p)
		if c.Buffer.Len() == 0 {
			c.readDone = true
		}
		return n, nil
	}
	c.readDone = true
	return c.Conn.Read(p)
}

// Write 显式委托给底层 net.Conn，消除与 bytes.Buffer.Write 的歧义
func (c *preReadConn) Write(p []byte) (int, error) {
	return c.Conn.Write(p)
}

// authAndDispatch 先做认证（解决客户端-服务端等待死锁），再分发到 gRPC 中继
//
// 认证流程改为：客户端主动发送 "OK <key>\x00"，服务端直接读取验证，
// 不再发送挑战。这消除了 dispatch Peek 超时与客户端等待挑战之间的死锁。
func (s *Server) authAndDispatch(raw net.Conn) {
	defer func() {
		raw.Close()
		s.decConn()
	}()

	reader := bufio.NewReaderSize(raw, 4096)

	// 3 秒内读取认证响应
	_ = raw.SetReadDeadline(time.Now().Add(3 * time.Second))
	response, err := reader.ReadBytes(0)
	raw.SetReadDeadline(time.Time{})

	if err != nil {
		log.Printf("[Warn] 读取认证响应失败 %s: %v", raw.RemoteAddr(), err)
		return
	}

	response = bytes.TrimSpace(response)
	response = bytes.TrimRight(response, string(byte(0)))
	parts := bytes.SplitN(response, []byte(" "), 2)
	if len(parts) < 2 || (!bytes.Equal(parts[0], []byte("OK")) && !isTrafficPrefix(parts[0])) {
		log.Printf("[Warn] 认证响应格式错误 %s: %s", raw.RemoteAddr(), response)
		return
	}
	if err := s.auth.Authenticate(string(parts[1])); err != nil {
		log.Printf("[Warn] 认证失败 %s: %v", raw.RemoteAddr(), err)
		return
	}

	log.Printf("[Info] gRPC 连接已认证: %s", raw.RemoteAddr())

	// 使用 bufioReaderConn 包装，确保预读的 gRPC 数据不会丢失
	wrapped := &bufioReaderConn{Conn: raw, Reader: reader}

	// 根据认证前缀区分：TRAFFIC → 流量流式服务，OK → 中继到 Xray
	if isTrafficPrefix(parts[0]) {
		log.Printf("[Info] 流量流式服务连接: %s", raw.RemoteAddr())
		s.handleTrafficStream(wrapped)
		return
	}

	s.relay(wrapped)
}

// isTrafficPrefix 判断认证标识是否为流量流式服务
func isTrafficPrefix(token []byte) bool {
	return bytes.Equal(token, []byte("TRAFFIC"))
}

// handleTLSConnection 处理 TLS 加密连接
// 客户端先发送 TLS ClientHello，服务端用 tls.Server 解包后继续原有认证流程
func (s *Server) handleTLSConnection(raw net.Conn) {
	if s.tlsConfig == nil {
		log.Printf("[Warn] TLS 未配置，拒绝加密连接: %s", raw.RemoteAddr())
		return
	}

	tlsConn := tls.Server(raw, s.tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		log.Printf("[Warn] TLS 握手失败 %s: %v", raw.RemoteAddr(), err)
		return
	}
	defer tlsConn.Close()

	log.Printf("[Info] TLS 连接已建立: %s (cipher=%s, version=%d)", raw.RemoteAddr(), tlsCipherName(tlsConn.ConnectionState().CipherSuite), tlsConn.ConnectionState().Version)

	s.authAndDispatch(tlsConn)
}

// tlsCipherName 返回 TLS 加密套件名称
func tlsCipherName(id uint16) string {
	name := tls.CipherSuiteName(id)
	if name != "" {
		return name
	}
	return fmt.Sprintf("unknown(%d)", id)
}

// dispatch 保留旧接口以兼容测试代码（仅内部 HTTP 管理请求使用）
func (s *Server) dispatch(raw net.Conn) {
	defer func() {
		raw.Close()
		s.decConn()
	}()

	br := bufio.NewReaderSize(raw, 4096)

	// 超时 peek 判断协议
	raw.SetReadDeadline(time.Now().Add(2 * time.Second))
	peek, err := br.Peek(4)
	raw.SetReadDeadline(time.Time{})

	if err != nil {
		return // 超时或断开
	}

	if len(peek) >= 4 && isHTTPMethod(peek) {
		s.handleHTTP(raw, br)
		return
	}

	// gRPC 代理 — 使用 bufioReaderConn 包装，确保 Peek 预读的字节不会丢失
	log.Printf("[Info] gRPC 连接: %s", raw.RemoteAddr())
	wrapped := &bufioReaderConn{Conn: raw, Reader: br}
	s.handleGRPC(wrapped)
}

// bufioReaderConn 包装 net.Conn + bufio.Reader，使 Read 优先从 Reader 读取
// 这解决了 dispatch 中 Peek 预读数据丢失的问题
type bufioReaderConn struct {
	net.Conn
	Reader *bufio.Reader
}

func (c *bufioReaderConn) Read(p []byte) (int, error) {
	return c.Reader.Read(p)
}

func isHTTPMethod(p []byte) bool {
	if len(p) < 4 {
		return false
	}
	s := strings.ToUpper(string(p[:4]))
	return s == "GET " || s == "POST " || s == "PUT " || s == "HEAD "
}

// ============================================================
// HTTP 管理处理（手动解析，不依赖 http.Server）
// ============================================================

func (s *Server) handleHTTP(conn net.Conn, br *bufio.Reader) {
	// 解析请求行
	reqLine, err := readLine(br)
	if err != nil {
		return
	}

	parts := strings.SplitN(reqLine, " ", 3)
	if len(parts) != 3 {
		httpWriteError(conn, 400, "bad request")
		return
	}

	method := parts[0]
	pathStr := parts[1]

	// 解析 headers
	headers := make(map[string]string)
	for {
		line, err := readLine(br)
		if err != nil || line == "" {
			break
		}
		kv := strings.SplitN(line, ":", 2)
		if len(kv) == 2 {
			headers[strings.ToLower(kv[0])] = strings.TrimSpace(kv[1])
		}
	}

	// 解析 URL
	u, _ := url.Parse(pathStr)
	path := u.Path
	query := u.Query()

	// 路由匹配
	handler := s.matchRoute(method, path)
	if handler == nil {
		httpWriteJSON(conn, 404, map[string]string{"error": "not found"})
		return
	}

	// 执行 handler
	handler(conn, headers, query, method)
}

func (s *Server) matchRoute(method, path string) func(conn net.Conn, headers map[string]string, query url.Values, method string) {
	routes := []routeEntry{
		{"GET", "/health", s.httpHealth},
		{"GET", "/status", s.httpStatus},
		{"GET", "/tls-cert", s.httpTLSCert},
		{"POST", "/xray/restart", s.httpXrayRestart},
		{"POST", "/xray/stop", s.httpXrayStop},
		{"POST", "/xray/start", s.httpXrayStart},
		{"GET", "/proxy/status", s.httpProxyStatus},
	}
	for _, r := range routes {
		if r.method == method && r.path == path {
			return r.handler
		}
	}
	return nil
}

type routeEntry struct {
	method  string
	path    string
	handler func(conn net.Conn, headers map[string]string, query url.Values, method string)
}

func (s *Server) checkAuth(headers map[string]string, query url.Values) bool {
	key := headers["x-api-key"]
	if key == "" {
		key = query.Get("api_key")
	}
	return key == s.apiKey
}

func (s *Server) httpHealth(conn net.Conn, _ map[string]string, _ url.Values, _ string) {
	httpWriteJSON(conn, 200, map[string]interface{}{"status": "ok", "version": "1.0.0"})
}

func (s *Server) httpStatus(conn net.Conn, _ map[string]string, _ url.Values, _ string) {
	httpWriteJSON(conn, 200, map[string]interface{}{
		"xray": map[string]interface{}{
			"running":  s.xrayMgr.IsRunning(),
			"api_port": s.xrayMgr.APIPort(),
		},
		"proxy": map[string]interface{}{
			"running":            s.isRunning,
			"active_connections": s.ActiveConnections(),
			"uptime":            s.Uptime().String(),
		},
		"version": "1.0.0",
	})
}

func (s *Server) httpXrayRestart(conn net.Conn, h map[string]string, q url.Values, _ string) {
	if !s.checkAuth(h, q) {
		httpWriteError(conn, 401, "unauthorized")
		return
	}
	if err := s.xrayMgr.Restart(); err != nil {
		httpWriteJSON(conn, 500, map[string]string{"error": err.Error()})
		return
	}
	httpWriteJSON(conn, 200, map[string]string{"message": "xray 重启信号已发送"})
}

func (s *Server) httpXrayStop(conn net.Conn, h map[string]string, q url.Values, _ string) {
	if !s.checkAuth(h, q) {
		httpWriteError(conn, 401, "unauthorized")
		return
	}
	if err := s.xrayMgr.Stop(); err != nil {
		httpWriteJSON(conn, 500, map[string]string{"error": err.Error()})
		return
	}
	httpWriteJSON(conn, 200, map[string]string{"message": "xray 已停止"})
}

func (s *Server) httpXrayStart(conn net.Conn, h map[string]string, q url.Values, _ string) {
	if !s.checkAuth(h, q) {
		httpWriteError(conn, 401, "unauthorized")
		return
	}
	if err := s.xrayMgr.Start(); err != nil {
		httpWriteJSON(conn, 500, map[string]string{"error": err.Error()})
		return
	}
	httpWriteJSON(conn, 200, map[string]string{"message": "xray 已启动"})
}

func (s *Server) httpProxyStatus(conn net.Conn, _ map[string]string, _ url.Values, _ string) {
	httpWriteJSON(conn, 200, map[string]interface{}{
		"running":            s.isRunning,
		"active_connections": s.ActiveConnections(),
	})
}

// httpTLSCert 返回 TLS 公钥证书（供 Panel 获取以建立加密连接）
func (s *Server) httpTLSCert(conn net.Conn, _ map[string]string, _ url.Values, _ string) {
	if len(s.tlsCertPEM) == 0 {
		httpWriteError(conn, 503, "TLS not configured")
		return
	}
	resp := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: application/x-x509-ca-cert\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		len(s.tlsCertPEM), s.tlsCertPEM)
	conn.Write([]byte(resp))
}

// httpWriteJSON 写入 JSON HTTP 响应
func httpWriteJSON(conn net.Conn, code int, data interface{}) {
	body, _ := json.Marshal(data)
	statusText := httpStatusText(code)
	resp := fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, statusText, len(body), string(body))
	conn.Write([]byte(resp))
}

// httpWriteError 写入错误 HTTP 响应
func httpWriteError(conn net.Conn, code int, msg string) {
	body := fmt.Sprintf(`{"error":%q}`, msg)
	statusText := httpStatusText(code)
	resp := fmt.Sprintf("HTTP/1.1 %d %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, statusText, len(body), body)
	conn.Write([]byte(resp))
}

func httpStatusText(code int) string {
	texts := map[int]string{
		200: "OK", 400: "Bad Request", 401: "Unauthorized",
		404: "Not Found", 405: "Method Not Allowed", 500: "Internal Server Error",
	}
	if t, ok := texts[code]; ok {
		return t
	}
	return strconv.Itoa(code)
}

func readLine(br *bufio.Reader) (string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return strings.TrimRight(line, "\r\n"), err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// ============================================================
// gRPC 代理
// ============================================================

func (s *Server) handleGRPC(conn net.Conn) {
	ra := conn.RemoteAddr().String()
	if err := s.authHandshake(conn); err != nil {
		log.Printf("[Warn] gRPC 认证失败 %s: %v", ra, err)
		return
	}
	log.Printf("[Info] gRPC 连接已认证: %s", ra)
	s.relay(conn)
}

func (s *Server) authHandshake(conn net.Conn) error {
	challenge := []byte("XRAY_AUTH\x00")
	if _, err := conn.Write(challenge); err != nil {
		return fmt.Errorf("发送认证挑战失败: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	defer conn.SetReadDeadline(time.Time{})

	// 复用 dispatch 阶段预读的 bufio.Reader（通过 bufioReaderConn 传入），避免新建 Reader 导致数据丢失
	var reader *bufio.Reader
	if brConn, ok := conn.(*bufioReaderConn); ok && brConn.Reader != nil {
		reader = brConn.Reader
	} else {
		reader = bufio.NewReaderSize(conn, 4096)
	}

	response, err := reader.ReadBytes(0)
	if err != nil {
		return fmt.Errorf("读取认证响应失败: %w", err)
	}
	response = bytes.TrimSpace(response)
	response = bytes.TrimRight(response, string(byte(0)))
	parts := bytes.SplitN(response, []byte(" "), 2)
	if len(parts) < 2 || !bytes.Equal(parts[0], []byte("OK")) {
		return fmt.Errorf("无效的认证响应格式: %s", response)
	}
	if err := s.auth.Authenticate(string(parts[1])); err != nil {
		return fmt.Errorf("认证失败: %w", err)
	}
	return nil
}

func (s *Server) relay(clientConn net.Conn) {
	upstream, err := net.DialTimeout("tcp", s.upstreamAddr, 10*time.Second)
	if err != nil {
		log.Printf("[Error] 连接上游 %s 失败: %v", s.upstreamAddr, err)
		return
	}
	log.Printf("[Info] 中转已建立: %s ↔ %s", clientConn.RemoteAddr(), s.upstreamAddr)
	// 使用 channel 通知第一个结束的方向，任一方向结束后立即关闭两端
	// 这防止了"半开连接"（一端异常关闭但未发 FIN）导致 io.Copy 永久阻塞
	// 进而导致 wg.Wait() 永远不返回、连接计数泄漏
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(upstream, clientConn)
		select {
		case done <- struct{}{}:
		default:
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(clientConn, upstream)
		select {
		case done <- struct{}{}:
		default:
		}
	}()

	// 等待第一个方向结束
	<-done
	// 任一方向结束后，立即关闭两端连接，强制中断另一方向的 io.Copy
	// （无论是 Read 阻塞还是 Write 阻塞，Close 都会使其返回错误）
	upstream.Close()
	clientConn.Close()

	// 等待第二个方向结束（此时因连接已关闭，会很快返回）
	wg.Wait()
}

func (s *Server) decConn() {
	s.connMu.Lock()
	s.connCount--
	s.connMu.Unlock()
}

// ============================================================
// 流量流式服务处理（通过认证标识区分）
// ============================================================

// singleConnListener 将单个 net.Conn 包装为 net.Listener
// 用于替代 gRPC v1.81+ 中已移除的 ServeConn 方法
//
// 关键设计：Accept() 在返回第一个连接后阻塞等待，而不是立即返回 net.ErrClosed。
// 因为 grpc.Server.Serve() 看到 net.ErrClosed 后会调用 server.Stop()，
// 关闭所有已接受的连接（包括正在处理的第一个连接），导致客户端收到 EOF。
type singleConnListener struct {
	conn net.Conn
	addr net.Addr
	done chan struct{}
	once sync.Once
}

func (l *singleConnListener) Accept() (net.Conn, error) {
	// 第一次调用返回连接，之后阻塞直到 Close() 被调用
	if l.conn != nil {
		c := l.conn
		l.conn = nil
		return c, nil
	}
	<-l.done
	return nil, net.ErrClosed
}

func (l *singleConnListener) Close() error {
	// 只解除 Accept() 的阻塞，不关闭底层连接（由 authAndDispatch 的 defer 负责）
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *singleConnListener) Addr() net.Addr {
	return l.addr
}

// handleTrafficStream 处理流量流式 gRPC 连接
// 使用单连接 Listener 模式（Serve 阻塞直到连接关闭，确保 gRPC 握手有足够时间完成）
func (s *Server) handleTrafficStream(conn net.Conn) {
	if s.trafficServer == nil {
		log.Printf("[Warn] 流量服务未启动，拒绝连接: %s", conn.RemoteAddr())
		conn.Close()
		return
	}
	// 单连接模式：为每个连接创建独立 listener，Serve 在该连接关闭后自动返回
	// ⚠️ 必须同步调用 Serve（不能在 goroutine 中），否则 authAndDispatch 返回后
	// 会触发 defer raw.Close()，在 gRPC 握手完成前就关闭连接，导致 EOF 错误
	// ⚠️ 必须在 Accept() 之前保存地址，否则 singleConnListener.Addr() 可能返回 nil
	lis := &singleConnListener{conn: conn, addr: conn.LocalAddr()}
	startTime := time.Now()
	log.Printf("[Info] 流量流式服务开始 gRPC 握手: %s", conn.RemoteAddr())
	_ = s.trafficServer.Serve(lis)
	log.Printf("[Info] 流量流式服务 gRPC 握手完成/连接关闭: %s (耗时 %v)", conn.RemoteAddr(), time.Since(startTime))
}
// ============================================================
// 客户端辅助
// ============================================================

// NewAuthDialFunc 创建认证拨号函数（无挑战模式，直接发送 "OK <key>"）
func NewAuthDialFunc(apiKey string) func(ctx context.Context, addr string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		deadline, _ := ctx.Deadline()
		timeout := 10 * time.Second
		if !deadline.IsZero() {
			timeout = time.Until(deadline)
			if timeout <= 0 {
				timeout = 10 * time.Second
			}
		}
		conn, err := net.DialTimeout("tcp", addr, timeout)
		if err != nil {
			return nil, fmt.Errorf("连接失败: %w", err)
		}
		// 直接发送认证响应（无挑战模式），不等待服务端挑战
		response := fmt.Sprintf("OK %s", apiKey)
		if _, err := conn.Write([]byte(response)); err != nil {
			conn.Close()
			return nil, fmt.Errorf("发送认证响应失败: %w", err)
		}
		return conn, nil
	}
}

func AuthHandshakeClient(conn net.Conn, apiKey string) error {
	challenge := make([]byte, 10)
	n, err := io.ReadFull(conn, challenge)
	if err != nil {
		return fmt.Errorf("读取认证挑战失败 (%d bytes): %w", n, err)
	}
	if !bytes.Equal(challenge, []byte("XRAY_AUTH\x00")) {
		return fmt.Errorf("非 xray-proxy 服务端，收到: %q", challenge)
	}
	response := fmt.Sprintf("OK %s\x00", apiKey)
	if _, err := conn.Write([]byte(response)); err != nil {
		return fmt.Errorf("发送认证响应失败: %w", err)
	}
	return nil
}

// DialWithAuth 直连认证拨号（无挑战模式，直接发送 "OK <key>"）
func DialWithAuth(addr, apiKey string, timeout time.Duration) (net.Conn, error) {
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	// 直接发送认证响应（无挑战模式）
	response := fmt.Sprintf("OK %s", apiKey)
	if _, err := conn.Write([]byte(response)); err != nil {
		conn.Close()
		return nil, fmt.Errorf("发送认证响应失败: %w", err)
	}
	return conn, nil
}
