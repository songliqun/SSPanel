package services

import (
	"context"
	cryptotls "crypto/tls"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	stdnet "net"

	command "github.com/xtls/xray-core/app/proxyman/command"
	proxyman "github.com/xtls/xray-core/app/proxyman"
	statsService "github.com/xtls/xray-core/app/stats/command"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
	hysteriaAccount "github.com/xtls/xray-core/proxy/hysteria/account"
	"github.com/xtls/xray-core/proxy/shadowsocks"
	shadowsocks2022 "github.com/xtls/xray-core/proxy/shadowsocks_2022"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/proxy/trojan"
	"github.com/xtls/xray-core/proxy/vmess"
	"github.com/xtls/xray-core/transport/internet"
	xrayGrpc "github.com/xtls/xray-core/transport/internet/grpc"
	"github.com/xtls/xray-core/transport/internet/httpupgrade"
	"github.com/xtls/xray-core/transport/internet/reality"
	"github.com/xtls/xray-core/transport/internet/splithttp"
	"github.com/xtls/xray-core/transport/internet/tcp"
	"github.com/xtls/xray-core/transport/internet/tls"
	xrayWs "github.com/xtls/xray-core/transport/internet/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// XrayAPIClient Xray API 客户端 (使用 xray-core 官方 gRPC 库)
type XrayAPIClient struct {
	addr    string
	timeout int
	apiKey  string
	tlsCert string // TLS 公钥证书 PEM（可选，为空时自动获取）
	pooled  bool   // true = 来自连接池，Close() 不关闭底层连接

	conn     *grpc.ClientConn
	hsClient *command.HandlerServiceClient
	ssClient *statsService.StatsServiceClient
}

// XrayAPIConfig Xray API 配置
type XrayAPIConfig struct {
	Host    string
	Port    int
	Timeout int
	APIKey  string
	TLSCert string // xray-proxy TLS 公钥证书 PEM（可选，为空时自动获取）
}

// UserTraffic 用户流量信息
type UserTraffic struct {
	UserUUID string // Xray Email 标识符（实际存储用户 UUID）
	Down     int64
	Up       int64
}

// StatItem 流量统计项
type StatItem struct {
	Name  string
	Value int64
}

// ConnectionTestResult 连接测试结果
type ConnectionTestResult struct {
	Success      bool                `json:"success"`
	LatencyMs    float64             `json:"latencyMs"`
	Timestamp    int64               `json:"timestamp"`
	Inbounds     []*InboundDetail    `json:"inbounds,omitempty"`
	NodeInbounds []*InboundDetail    `json:"nodeInbounds,omitempty"`
	TotalUsers   int                 `json:"totalUsers"`
	Users        []UserTrafficInfo   `json:"users,omitempty"`
	Error        string              `json:"error,omitempty"`
}

// ClientInfo 入站中的用户信息
type ClientInfo struct {
	UserUUID string `json:"userUuid"` // Xray Email 标识符（实际存储用户 UUID）
	ID       string `json:"id"`
	Flow     string `json:"flow"`
	Up       int64  `json:"up,omitempty"`
	Down     int64  `json:"down,omitempty"`
}

// UserTrafficInfo 用户流量信息 (用于连接测试返回)
type UserTrafficInfo struct {
	UserUUID string `json:"userUuid"` // Xray Email 标识符（实际存储用户 UUID）
	Up       int64  `json:"up"`
	Down     int64  `json:"down"`
	Total    int64  `json:"total"`
}

// InboundDetail 入站详细信息 — 结构与 Xray 配置 JSON 一致
type InboundDetail struct {
	Tag      string           `json:"tag"`
	Listen   string           `json:"listen,omitempty"`
	Port     int              `json:"port"`
	Protocol string           `json:"protocol"`
	Settings *InboundSettings `json:"settings,omitempty"`
	Stream   *DetailStream    `json:"streamSettings,omitempty"`
	Sniffing *SniffingConfig  `json:"sniffing,omitempty"`
}

// InboundSettings 协议特定设置 (settings)
type InboundSettings struct {
	Clients    []ClientInfo `json:"clients,omitempty"`
	Users      []ClientInfo `json:"users,omitempty"`
	Decryption string       `json:"decryption,omitempty"`
	Method     string       `json:"method,omitempty"`
}

// DetailStream 流设置 (streamSettings)
type DetailStream struct {
	Network  string                 `json:"network,omitempty"`
	Security string                 `json:"security,omitempty"`

	// 传输层特定设置
	TCPS             map[string]interface{} `json:"tcpSettings,omitempty"`
	WSSettings       map[string]interface{} `json:"wsSettings,omitempty"`
	KCPSettings      map[string]interface{} `json:"kcpSettings,omitempty"`
	GRPCSettings     map[string]interface{} `json:"grpcSettings,omitempty"`
	HTTPUpSettings   map[string]interface{} `json:"httpupgradeSettings,omitempty"`
	SplitSettings    map[string]interface{} `json:"splithttpSettings,omitempty"`
	HysteriaSettings map[string]interface{} `json:"hysteriaSettings,omitempty"`

	// 安全层特定设置
	TLSSettings     map[string]interface{} `json:"tlsSettings,omitempty"`
	RealitySettings map[string]interface{} `json:"realitySettings,omitempty"`
}

// SniffingConfig 域解析嗅探设置
type SniffingConfig struct {
	Enabled      bool     `json:"enabled"`
	RouteOnly    bool     `json:"routeOnly,omitempty"`
	DestOverride []string `json:"destOverride,omitempty"`
	MetadataOnly bool     `json:"metadataOnly,omitempty"`
}

// NodeInboundInfo 节点入站信息 (用于构建 Xray 入站配置)
type NodeInboundInfo struct {
	Tag            string
	Name           string
	Protocol       string
	Address        string
	Listen         string
	Port           int
	Transport      string
	Path           string
	Host           string
	SNI            string
	StreamSecurity string
	Fingerprint    string
	ALPN           string
	AllowInsecure  bool
	RealityDest    string
	RealityXver    uint32
	RealityShortID string
	RealitySpiderX string
	RealityPrivateKey  string
	RealityPublicKey   string
	RealityServerNames string
			TLSCert            string
		TLSKey             string
	ServiceName    string
	HeaderType     string
	GrpcMultiMode  bool
	HTTPUpHost     string
	HTTPUpPath     string
	WsHeartbeatPeriod uint32
	KcpMtu         uint32
	KcpTti         uint32
	KcpUplinkCapacity   uint32
	KcpDownlinkCapacity uint32
	HysteriaUdpIdleTimeout int64
	HysteriaVersion        int
	SplitHTTPMode    string
	SplitHTTPHeaders string
	Method           string
	NodeID           uint   // 节点 ID，用于派生 SS2022 服务端主密钥 server_key
	UserLevel        uint32
	SniffingEnabled      bool
	SniffingDestOverride string
	SniffingRouteOnly    bool
	Users            []NodeUserInfo // 入站创建时包含的用户（SS2022 需要在创建时就带用户）
}

// deriveSS2022ServerKey 由节点 ID 确定性派生 SS2022 服务端主密钥（server_key）
// SS2022 多用户模式要求服务端持有稳定的 server_key 用于会话加密；
// 本项目不持久化该密钥，故从节点 ID 派生，保证入站与订阅配置一致。
func deriveSS2022ServerKey(nodeID uint) string {
	b := sha256.Sum256([]byte(fmt.Sprintf("ss2022-server-%d", nodeID)))
	return base64.StdEncoding.EncodeToString(b[:32])
}

// NodeUserInfo 节点用户信息 (用于添加/修改用户)
type NodeUserInfo struct {
	UserUUID  string // Xray Email 标识符（实际存储用户 UUID）
	ID        string // 协议账号凭证（VMess/VLESS 的 UUID，SS 的密码等）
	Flow      string
	Protocol  string
	Method    string // Shadowsocks 加密方式
	UserLevel uint32
}

// NewXrayAPIClient 创建Xray API客户端
func NewXrayAPIClient(cfg XrayAPIConfig) (*XrayAPIClient, error) {
	if cfg.Port == 0 {
		cfg.Port = 10086
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30
	}

	return &XrayAPIClient{
		addr:    fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		timeout: cfg.Timeout,
		apiKey:  cfg.APIKey,
		tlsCert: cfg.TLSCert,
	}, nil
}


// tlsAuthDialFunc TLS + 认证拨号函数（非池化客户端使用）
// 流程：TCP → TLS 握手(首字节=0x16) → xray-proxy 识别为TLS → TLS握手 → 发送 "OK <key>\x00" → 返回加密连接
func tlsAuthDialFunc(apiKey string, certPEM string) func(ctx context.Context, addr string) (stdnet.Conn, error) {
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

		tlsConn := cryptotls.Client(conn, tlsConfig)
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

func (c *XrayAPIClient) init() error {
	if c.conn != nil {
		return nil
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()), // TLS 已在拨号函数内完成
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(1024 * 1024 * 1024)),
	}

	certPEM := c.tlsCert
	if certPEM == "" {
		var err error
		certPEM, err = fetchTLSCert(c.addr)
		if err != nil {
			return fmt.Errorf("获取 TLS 证书失败: %w", err)
		}
	}

	opts = append(opts, grpc.WithContextDialer(tlsAuthDialFunc(c.apiKey, certPEM)))

	conn, err := grpc.NewClient(c.addr, opts...)
	if err != nil {
		return fmt.Errorf("failed to create gRPC client: %w", err)
	}

	hsClient := command.NewHandlerServiceClient(conn)
	ssClient := statsService.NewStatsServiceClient(conn)

	c.conn = conn
	c.hsClient = &hsClient
	c.ssClient = &ssClient
	return nil
}

func (c *XrayAPIClient) TestConnection() error {
	result, err := c.TestConnectionDetail()
	if err != nil {
		return err
	}
	_ = result
	return nil
}

func (c *XrayAPIClient) TestConnectionDetail() (*ConnectionTestResult, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	hsClient := *c.hsClient

	start := time.Now()
	resp, err := hsClient.ListInbounds(ctx, &command.ListInboundsRequest{})
	elapsed := time.Since(start)

	if err != nil {
		return nil, fmt.Errorf("ListInbounds failed: %w", err)
	}

	var details []*InboundDetail
	if resp != nil {
		for _, handler := range resp.GetInbounds() {
			detail := parseInboundHandler(handler)
			if detail != nil {
				details = append(details, detail)
			}
		}
	}
	if details == nil {
		details = []*InboundDetail{}
	}

	var nodeInbounds []*InboundDetail
	totalUsers := 0
	for _, ib := range details {
		if ib.Settings != nil {
			totalUsers += len(ib.Settings.Clients)
			totalUsers += len(ib.Settings.Users)
		}
		if !isSystemInbound(ib.Tag) {
			nodeInbounds = append(nodeInbounds, ib)
		}
	}
	if nodeInbounds == nil {
		nodeInbounds = []*InboundDetail{}
	}

	allTraffic, err := c.GetAllUserTraffic(false)
	trafficMap := make(map[string]*UserTraffic)
	for _, t := range allTraffic {
		trafficMap[t.UserUUID] = t
	}

	for _, ib := range details {
		if ib.Settings == nil {
			continue
		}
		for _, clientList := range [][]ClientInfo{ib.Settings.Clients, ib.Settings.Users} {
			for i := range clientList {
				userUUID := clientList[i].UserUUID
				if userUUID == "" {
					userUUID = clientList[i].ID
				}
				if t, ok := trafficMap[userUUID]; ok {
					clientList[i].Up = t.Up
					clientList[i].Down = t.Down
				}
			}
		}

		// 去重：防止同一入站内出现重复用户（尤其是带前置节点的节点）
		ib.Settings.Clients = deduplicateClients(ib.Settings.Clients)
		ib.Settings.Users = deduplicateClients(ib.Settings.Users)
	}

	var users []UserTrafficInfo
	for userUUID, t := range trafficMap {
		users = append(users, UserTrafficInfo{
			UserUUID: userUUID,
			Up:       t.Up,
			Down:     t.Down,
			Total:    t.Up + t.Down,
		})
	}
	if users == nil {
		users = []UserTrafficInfo{}
	}

	return &ConnectionTestResult{
		Success:      true,
		LatencyMs:    float64(elapsed.Microseconds()) / 1000.0,
		Timestamp:    time.Now().Unix(),
		Inbounds:     details,
		NodeInbounds: nodeInbounds,
		TotalUsers:   totalUsers,
		Users:        users,
	}, nil
}

func (c *XrayAPIClient) ListInbounds() ([]string, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	client := *c.hsClient
	resp, err := client.ListInbounds(ctx, &command.ListInboundsRequest{})
	if err != nil {
		return nil, fmt.Errorf("ListInbounds failed: %w", err)
	}

	var tags []string
	if resp != nil {
		for _, inbound := range resp.GetInbounds() {
			tags = append(tags, inbound.GetTag())
		}
	}
	return tags, nil
}

func (c *XrayAPIClient) ListInboundsDetail() ([]*InboundDetail, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	client := *c.hsClient
	resp, err := client.ListInbounds(ctx, &command.ListInboundsRequest{})
	if err != nil {
		return nil, fmt.Errorf("ListInboundsDetail failed: %w", err)
	}

	var details []*InboundDetail
	if resp != nil {
		for _, handler := range resp.GetInbounds() {
			detail := parseInboundHandler(handler)
			if detail != nil {
				details = append(details, detail)
			}
		}
	}

	if details == nil {
		details = []*InboundDetail{}
	}
	return details, nil
}

func (c *XrayAPIClient) GetUserTraffic(uuid string, reset bool) (*UserTraffic, error) {
	allTraffic, err := c.GetAllUserTraffic(reset)
	if err != nil {
		return nil, err
	}

	for _, t := range allTraffic {
		if t.UserUUID == uuid {
			return t, nil
		}
	}
	return nil, fmt.Errorf("user %s not found", uuid)
}

func (c *XrayAPIClient) GetAllUserTraffic(reset bool) ([]*UserTraffic, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	client := *c.ssClient
	resp, err := client.QueryStats(ctx, &statsService.QueryStatsRequest{Reset_: reset})
	if err != nil {
		return nil, fmt.Errorf("QueryStats failed: %w", err)
	}

	trafficMap := make(map[string]*UserTraffic)
	var users []*UserTraffic

	for _, stat := range resp.GetStat() {
		name := stat.GetName()
		value := stat.GetValue()

		if len(name) > 0 {
			parts := splitStatName(name)
			if len(parts) >= 4 && parts[0] == "user" && parts[2] == "traffic" {
				userUUID := parts[1] // Xray stats 中的 user identifier，实际存储用户 UUID
				if _, ok := trafficMap[userUUID]; !ok {
					trafficMap[userUUID] = &UserTraffic{UserUUID: userUUID}
				}
				if parts[3] == "uplink" {
					trafficMap[userUUID].Up = value
				} else if parts[3] == "downlink" {
					trafficMap[userUUID].Down = value
				}
			}
		}
	}

	for _, u := range trafficMap {
		users = append(users, u)
	}

	if users == nil {
		users = []*UserTraffic{}
	}
	return users, nil
}

func (c *XrayAPIClient) ResetAllTraffic() error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	client := *c.ssClient
	_, err := client.QueryStats(ctx, &statsService.QueryStatsRequest{Reset_: true})
	if err != nil {
		return fmt.Errorf("ResetAllTraffic failed: %w", err)
	}
	return nil
}

func (c *XrayAPIClient) GetStats(pattern string, reset bool) ([]*StatItem, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	client := *c.ssClient
	resp, err := client.QueryStats(ctx, &statsService.QueryStatsRequest{
		Reset_: reset,
	})
	if err != nil {
		return nil, fmt.Errorf("GetStats failed: %w", err)
	}

	var stats []*StatItem
	for _, stat := range resp.GetStat() {
		stats = append(stats, &StatItem{
			Name:  stat.GetName(),
			Value: stat.GetValue(),
		})
	}

	if stats == nil {
		stats = []*StatItem{}
	}
	return stats, nil
}

func (c *XrayAPIClient) AddInbound(node NodeInboundInfo) error {
	if err := c.init(); err != nil {
		return err
	}

	if err := validateNodeConfig(node); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	inboundJSON, err := buildInboundJSON(node)
	if err != nil {
		return fmt.Errorf("failed to build inbound JSON for %s: %w", node.Tag, err)
	}

	confInbound := new(conf.InboundDetourConfig)
	if err := json.Unmarshal(inboundJSON, confInbound); err != nil {
		return fmt.Errorf("failed to unmarshal inbound JSON for %s: %w", node.Tag, err)
	}

	protoInbound, err := confInbound.Build()
	if err != nil {
		return fmt.Errorf("failed to build inbound config for %s: %w", node.Tag, err)
	}

	client := *c.hsClient
	_, err = client.AddInbound(ctx, &command.AddInboundRequest{
		Inbound: protoInbound,
	})
	if err != nil {
		return fmt.Errorf("AddInbound failed for %s: %w", node.Tag, err)
	}
	return nil
}

func (c *XrayAPIClient) RemoveInbound(tag string) error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	client := *c.hsClient
	_, err := client.RemoveInbound(ctx, &command.RemoveInboundRequest{Tag: tag})
	if err != nil {
		return fmt.Errorf("RemoveInbound failed for %s: %w", tag, err)
	}
	return nil
}

func (c *XrayAPIClient) AlterInboundAddUser(inboundTag string, info NodeUserInfo) error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	account := buildUserAccount(info.Protocol, info.Method, info.ID, info.Flow)

	user := &protocol.User{
		Level:   info.UserLevel,
		Email:   info.UserUUID, // Xray 协议层 Email 字段，实际存储用户 UUID
		Account: account,
	}

	operation := &command.AddUserOperation{
		User: user,
	}

	client := *c.hsClient
	_, err := client.AlterInbound(ctx, &command.AlterInboundRequest{
		Tag:       inboundTag,
		Operation: serial.ToTypedMessage(operation),
	})
	if err != nil {
		return fmt.Errorf("AlterInbound AddUser failed for %s@%s: %w", info.UserUUID, inboundTag, err)
	}
	return nil
}

func (c *XrayAPIClient) AlterInboundRemoveUser(inboundTag string, userUUID string) error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	operation := &command.RemoveUserOperation{Email: userUUID} // Xray 协议层 Email，实际存储用户 UUID

	client := *c.hsClient
	_, err := client.AlterInbound(ctx, &command.AlterInboundRequest{
		Tag:       inboundTag,
		Operation: serial.ToTypedMessage(operation),
	})
	if err != nil {
		return fmt.Errorf("AlterInbound RemoveUser failed for %s@%s: %w", userUUID, inboundTag, err)
	}
	return nil
}

// getCipherType 将 shadowsocks 加密方法字符串转换为 CipherType 枚举值
// 注意：本版本 xray-core 的 shadowsocks 仅支持 AEAD 系列（GCM / Poly1305 / XChaCha20 / none），
// 已不再支持 ctr / cfb 等旧式流密码；前端也仅提供上述 AEAD 选项。
func getCipherType(method string) shadowsocks.CipherType {
	switch strings.ToLower(method) {
	case "aes-128-gcm":
		return shadowsocks.CipherType_AES_128_GCM
	case "aes-256-gcm":
		return shadowsocks.CipherType_AES_256_GCM
	case "chacha20-poly1305", "chacha20-ietf-poly1305":
		return shadowsocks.CipherType_CHACHA20_POLY1305
	case "xchacha20-poly1305", "xchacha20-ietf-poly1305":
		return shadowsocks.CipherType_XCHACHA20_POLY1305
	default:
		return shadowsocks.CipherType_AES_256_GCM
	}
}

func buildUserAccount(protocol, method, accountId, flow string) *serial.TypedMessage {
	switch protocol {
	case "vmess":
		return serial.ToTypedMessage(&vmess.Account{
			Id: accountId,
		})
	case "vless":
		return serial.ToTypedMessage(&vless.Account{
			Id:         accountId,
			Flow:       flow,
			Encryption: "none",
		})
	case "shadowsocks":
		cipher := getCipherType(method)
		return serial.ToTypedMessage(&shadowsocks.Account{
			Password:   accountId,
			CipherType: cipher,
		})
	case "shadowsocks2022":
		return serial.ToTypedMessage(&shadowsocks2022.Account{
			Key: accountId,
		})
	case "hysteria":
		return serial.ToTypedMessage(&hysteriaAccount.Account{
			Auth: accountId,
		})
	case "trojan":
		return serial.ToTypedMessage(&trojan.Account{
			Password: accountId,
		})
	default:
		return serial.ToTypedMessage(&vless.Account{
			Id:         accountId,
			Flow:       flow,
			Encryption: "none",
		})
	}
}

func splitStatName(name string) []string {
	result := []string{}
	start := 0
	for i := 0; i+3 <= len(name); i++ {
		if name[i:i+3] == ">>>" {
			result = append(result, name[start:i])
			start = i + 3
		}
	}
	if start < len(name) {
		result = append(result, name[start:])
	}
	return result
}

func FormatTraffic(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	unitIndex := 0
	size := float64(bytes)

	for size >= 1024 && unitIndex < len(units)-1 {
		size /= 1024
		unitIndex++
	}

	return fmt.Sprintf("%.2f %s", size, units[unitIndex])
}

func (c *XrayAPIClient) Close() error {
	// 池化连接不关闭底层连接
	if c.pooled || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func parseInboundHandler(handler *core.InboundHandlerConfig) *InboundDetail {
	if handler == nil {
		return nil
	}

	detail := &InboundDetail{
		Tag: handler.GetTag(),
	}

	if receiver := handler.GetReceiverSettings(); receiver != nil {
		parseReceiverSettings(receiver, detail)
	}

	if proxySettings := handler.GetProxySettings(); proxySettings != nil {
		parseProxySettings(proxySettings, detail)
	}

	return detail
}

func parseReceiverSettings(typedMsg *serial.TypedMessage, detail *InboundDetail) {
	protoMsg, err := typedMsg.GetInstance()
	if err != nil {
		return
	}

	rcv, ok := protoMsg.(*proxyman.ReceiverConfig)
	if !ok || rcv == nil {
		return
	}

	if portList := rcv.GetPortList(); portList != nil && len(portList.GetRange()) > 0 {
		detail.Port = int(portList.GetRange()[0].GetFrom())
	}

	if listen := rcv.GetListen(); listen != nil {
		detail.Listen = listen.String()
	}

	if stream := rcv.GetStreamSettings(); stream != nil {
		parseStreamSettings(stream, detail)
	}

	if sniffing := rcv.GetSniffingSettings(); sniffing != nil {
		destOverride := sniffing.GetDestinationOverride()
		detail.Sniffing = &SniffingConfig{
			Enabled:      sniffing.GetEnabled(),
			RouteOnly:    sniffing.GetRouteOnly(),
			DestOverride: destOverride,
		}
		if len(destOverride) == 0 {
			detail.Sniffing.DestOverride = []string{"http", "tls"}
		}
	}
}

func parseStreamSettings(stream *internet.StreamConfig, detail *InboundDetail) {
	detail.Stream = &DetailStream{}

	transportName := stream.GetProtocolName()
	if transportName != "" {
		detail.Stream.Network = strings.ToLower(transportName)
	}

	if transportSettings := stream.GetTransportSettings(); transportSettings != nil {
		for _, cfg := range transportSettings {
			parseTransportConfig(cfg, detail.Stream)
		}
	}

	secType := stream.GetSecurityType()
	if secType != "" {
		if strings.Contains(secType, "reality") {
			detail.Stream.Security = "reality"
		} else if strings.Contains(secType, "tls") {
			detail.Stream.Security = "tls"
		} else {
			detail.Stream.Security = secType
		}
	}

	if secSettings := stream.GetSecuritySettings(); secSettings != nil {
		for _, cfg := range secSettings {
			protoMsg, err := cfg.GetInstance()
			if err != nil {
				continue
			}
			switch v := protoMsg.(type) {
			case *tls.Config:
				tlsSettings := map[string]interface{}{}
				if v.ServerName != "" {
					tlsSettings["serverName"] = v.ServerName
				}
				if v.EnableSessionResumption {
					tlsSettings["sessionResumption"] = true
				}
				if len(v.PinnedPeerCertSha256) > 0 {
					hashes := make([]string, len(v.PinnedPeerCertSha256))
					for i, h := range v.PinnedPeerCertSha256 {
						hashes[i] = hex.EncodeToString(h)
					}
					tlsSettings["pinnedPeerCertSha256"] = strings.Join(hashes, ",")
				}
				if len(v.NextProtocol) > 0 {
					tlsSettings["alpn"] = v.NextProtocol
				}
				if v.Fingerprint != "" {
					tlsSettings["fingerprint"] = v.Fingerprint
				}
				detail.Stream.TLSSettings = tlsSettings
			case *reality.Config:
				realitySettings := map[string]interface{}{}
				if dest := v.GetDest(); dest != "" {
					realitySettings["dest"] = dest
				}
				if len(v.ServerNames) > 0 {
					realitySettings["serverNames"] = v.ServerNames
				} else if v.ServerName != "" {
					realitySettings["serverNames"] = []string{v.ServerName}
				}
				if pk := v.GetPrivateKey(); len(pk) > 0 {
					realitySettings["privateKey"] = base64.RawURLEncoding.EncodeToString(pk)
				}
				if pk := v.GetPublicKey(); len(pk) > 0 {
					realitySettings["publicKey"] = base64.RawURLEncoding.EncodeToString(pk)
				}
				if len(v.ShortIds) > 0 {
					sids := make([]string, len(v.ShortIds))
					for i, sid := range v.ShortIds {
						sids[i] = hex.EncodeToString(sid)
					}
					realitySettings["shortIds"] = sids
				} else if sid := v.GetShortId(); len(sid) > 0 {
					realitySettings["shortIds"] = []string{string(sid)}
				}
				if v.SpiderX != "" {
					realitySettings["spiderX"] = v.SpiderX
				}
				if len(v.SpiderY) > 0 {
					realitySettings["spiderY"] = v.SpiderY
				}
				if v.Xver > 0 {
					realitySettings["xver"] = v.Xver
				}
				if v.Show {
					realitySettings["show"] = true
				}
				if v.Fingerprint != "" {
					realitySettings["fingerprint"] = v.Fingerprint
				}
				if v.Type != "" {
					realitySettings["type"] = v.Type
				}
				if mcv := v.GetMinClientVer(); len(mcv) > 0 {
					realitySettings["minClientVer"] = string(mcv)
				}
				if mcv := v.GetMaxClientVer(); len(mcv) > 0 {
					realitySettings["maxClientVer"] = string(mcv)
				}
				if v.MaxTimeDiff > 0 {
					realitySettings["maxTimeDiff"] = v.MaxTimeDiff
				}
				if v.MasterKeyLog != "" {
					realitySettings["masterKeyLog"] = v.MasterKeyLog
				}
				detail.Stream.RealitySettings = realitySettings
			}
		}
	}
}

func parseTransportConfig(cfg *internet.TransportConfig, stream *DetailStream) {
	if cfg == nil {
		return
	}

	typeName := cfg.GetProtocolName()
	protoMsg, err := cfg.GetSettings().GetInstance()
	if err != nil {
		return
	}

	switch {
	case strings.Contains(typeName, "grpc"):
		if grpcCfg, ok := protoMsg.(*xrayGrpc.Config); ok {
			settings := map[string]interface{}{}
			if grpcCfg.ServiceName != "" {
				settings["serviceName"] = grpcCfg.ServiceName
			}
			if grpcCfg.MultiMode {
				settings["multiMode"] = true
			}
			if grpcCfg.IdleTimeout > 0 {
				settings["idle_timeout"] = grpcCfg.IdleTimeout
			}
			if grpcCfg.HealthCheckTimeout > 0 {
				settings["health_check_timeout"] = grpcCfg.HealthCheckTimeout
			}
			if grpcCfg.PermitWithoutStream {
				settings["permit_without_stream"] = true
			}
			if grpcCfg.InitialWindowsSize > 0 {
				settings["initial_windows_size"] = grpcCfg.InitialWindowsSize
			}
			if grpcCfg.UserAgent != "" {
				settings["user_agent"] = grpcCfg.UserAgent
			}
			if grpcCfg.Authority != "" {
				settings["authority"] = grpcCfg.Authority
			}
			stream.GRPCSettings = settings
		}

	case strings.Contains(typeName, "ws"), strings.Contains(typeName, "websocket"):
		if wsCfg, ok := protoMsg.(*xrayWs.Config); ok {
			settings := map[string]interface{}{}
			if wsCfg.Host != "" {
				settings["host"] = wsCfg.Host
			}
			if wsCfg.Path != "" {
				settings["path"] = wsCfg.Path
			}
			if wsCfg.HeartbeatPeriod > 0 {
				settings["heartbeat_period"] = wsCfg.HeartbeatPeriod
			}
			if wsCfg.AcceptProxyProtocol {
				settings["accept_proxy_protocol"] = true
			}
			if wsCfg.Ed > 0 {
				settings["ed"] = wsCfg.Ed
			}
			stream.WSSettings = settings
		}

	case strings.Contains(typeName, "tcp"):
		if tcpCfg, ok := protoMsg.(*tcp.Config); ok {
			settings := map[string]interface{}{}
			if tcpCfg.HeaderSettings != nil {
				headerType := tcpCfg.HeaderSettings.GetType()
				headerMsg, _ := tcpCfg.HeaderSettings.GetInstance()
				settings["header"] = describeTcpHeader(headerMsg, headerType)
			}
			if tcpCfg.AcceptProxyProtocol {
				settings["accept_proxy_protocol"] = true
			}
			stream.TCPS = settings
		}

	case strings.Contains(typeName, "httpupgrade"):
		if huCfg, ok := protoMsg.(*httpupgrade.Config); ok {
			settings := map[string]interface{}{}
			if huCfg.Host != "" {
				settings["host"] = huCfg.Host
			}
			if huCfg.Path != "" {
				settings["path"] = huCfg.Path
			}
			stream.HTTPUpSettings = settings
		}

	case strings.Contains(typeName, "splithttp"):
		if shCfg, ok := protoMsg.(*splithttp.Config); ok {
			settings := map[string]interface{}{}
			if shCfg.Host != "" {
				settings["host"] = shCfg.Host
			}
			if shCfg.Path != "" {
				settings["path"] = shCfg.Path
			}
			if shCfg.Mode != "" {
				settings["mode"] = shCfg.Mode
			}
			if shCfg.XPaddingBytes != nil {
				settings["xPaddingBytes"] = shCfg.XPaddingBytes
			}
			if shCfg.XPaddingObfsMode {
				settings["xPaddingObfsMode"] = true
			}
			if shCfg.XPaddingHeader != "" {
				settings["xPaddingHeader"] = shCfg.XPaddingHeader
			}
			if shCfg.XPaddingPlacement != "" {
				settings["xPaddingPlacement"] = shCfg.XPaddingPlacement
			}
			if shCfg.Xmux != nil {
				xmuxMap := map[string]interface{}{}
				if shCfg.Xmux.MaxConcurrency != nil {
					xmuxMap["maxConcurrency"] = shCfg.Xmux.MaxConcurrency
				}
				if shCfg.Xmux.MaxConnections != nil {
					xmuxMap["maxConnections"] = shCfg.Xmux.MaxConnections
				}
				if shCfg.Xmux.CMaxReuseTimes != nil {
					xmuxMap["cMaxReuseTimes"] = shCfg.Xmux.CMaxReuseTimes
				}
				if shCfg.Xmux.HMaxRequestTimes != nil {
					xmuxMap["hMaxRequestTimes"] = shCfg.Xmux.HMaxRequestTimes
				}
				if shCfg.Xmux.HMaxReusableSecs != nil {
					xmuxMap["hMaxReusableSecs"] = shCfg.Xmux.HMaxReusableSecs
				}
				if shCfg.Xmux.HKeepAlivePeriod > 0 {
					xmuxMap["hKeepAlivePeriod"] = shCfg.Xmux.HKeepAlivePeriod
				}
				if len(xmuxMap) > 0 {
					settings["xmux"] = xmuxMap
				}
			}
			if shCfg.UplinkChunkSize != nil {
				settings["uplinkChunkSize"] = shCfg.UplinkChunkSize
			}
			if shCfg.UplinkHTTPMethod != "" {
				settings["uplinkHTTPMethod"] = shCfg.UplinkHTTPMethod
			}
			if shCfg.UplinkDataPlacement != "" {
				settings["uplinkDataPlacement"] = shCfg.UplinkDataPlacement
			}
			if shCfg.UplinkDataKey != "" {
				settings["uplinkDataKey"] = shCfg.UplinkDataKey
			}
			if shCfg.ServerMaxHeaderBytes > 0 {
				settings["serverMaxHeaderBytes"] = shCfg.ServerMaxHeaderBytes
			}
			if len(shCfg.Headers) > 0 {
				settings["headers"] = shCfg.Headers
			}
			if shCfg.ScMaxEachPostBytes != nil {
				settings["scMaxEachPostBytes"] = shCfg.ScMaxEachPostBytes
			}
			if shCfg.ScMinPostsIntervalMs != nil {
				settings["scMinPostsIntervalMs"] = shCfg.ScMinPostsIntervalMs
			}
			if shCfg.ScMaxBufferedPosts > 0 {
				settings["scMaxBufferedPosts"] = shCfg.ScMaxBufferedPosts
			}
			if shCfg.ScStreamUpServerSecs != nil {
				settings["scStreamUpServerSecs"] = shCfg.ScStreamUpServerSecs
			}
			if shCfg.DownloadSettings != nil {
				settings["downloadSettings"] = shCfg.DownloadSettings
			}
			if shCfg.SessionPlacement != "" {
				settings["sessionPlacement"] = shCfg.SessionPlacement
			}
			if shCfg.SessionKey != "" {
				settings["sessionKey"] = shCfg.SessionKey
			}
			if shCfg.SeqPlacement != "" {
				settings["seqPlacement"] = shCfg.SeqPlacement
			}
			if shCfg.SeqKey != "" {
				settings["seqKey"] = shCfg.SeqKey
			}
			if shCfg.NoGRPCHeader {
				settings["noGRPCHeader"] = true
			}
			if shCfg.NoSSEHeader {
				settings["noSSEHeader"] = true
			}
			stream.SplitSettings = settings
		}

	case strings.Contains(typeName, "mkcp"), strings.Contains(typeName, "kcp"):
		stream.KCPSettings = map[string]interface{}{}

	case strings.Contains(typeName, "hysteria"):
		stream.HysteriaSettings = map[string]interface{}{}
	}
}

func describeTcpHeader(msg interface{}, typeURL string) map[string]interface{} {
	header := map[string]interface{}{}
	if strings.Contains(typeURL, "http") {
		header["type"] = "http"
	} else if strings.Contains(typeURL, "noop") {
		header["type"] = "none"
	} else {
		header["type"] = typeURL
	}
	return header
}

func parseProxySettings(typedMsg *serial.TypedMessage, detail *InboundDetail) {
	protoMsg, err := typedMsg.GetInstance()
	if err != nil {
		return
	}

	typeName := typedMsg.GetType()
	log.Printf("[parseProxySettings] inbound %s: typeName=%s", detail.Tag, typeName)
	if strings.Contains(typeName, "vless") {
		detail.Protocol = "vless"
	} else if strings.Contains(typeName, "vmess") {
		detail.Protocol = "vmess"
	} else if strings.Contains(typeName, "shadowsocks_2022") || strings.Contains(typeName, "shadowsocks2022") {
		detail.Protocol = "shadowsocks2022"
	} else if strings.Contains(typeName, "shadowsocks") {
		detail.Protocol = "shadowsocks"
	} else if strings.Contains(typeName, "hysteria") {
		detail.Protocol = "hysteria"
	} else if strings.Contains(typeName, "trojan") {
		detail.Protocol = "trojan"
	} else if strings.Contains(typeName, "dokodemo") {
		detail.Protocol = "dokodemo"
	} else if strings.Contains(typeName, "http") {
		detail.Protocol = "http"
	}

	type userProvider interface {
		GetUsers() []*protocol.User
	}
	type clientProvider interface {
		GetClients() []*protocol.User
	}

	detail.Settings = &InboundSettings{}

	switch v := protoMsg.(type) {
	case userProvider:
		users := v.GetUsers()
		if detail.Protocol == "shadowsocks2022" {
			detail.Settings.Users = extractClientInfo(users)
			detail.Settings.Clients = nil
		} else if detail.Protocol == "shadowsocks" {
			detail.Settings.Users = extractClientInfo(users)
			detail.Settings.Clients = nil
		} else {
			detail.Settings.Clients = extractClientInfo(users)
		}
	case clientProvider:
		clients := v.GetClients()
		detail.Settings.Clients = extractClientInfo(clients)
	default:
		log.Printf("[parseProxySettings] inbound %s: unknown proxy type %T", detail.Tag, protoMsg)
	}

	type decryptionProvider interface {
		GetDecryption() string
	}
	if dp, ok := protoMsg.(decryptionProvider); ok {
		detail.Settings.Decryption = dp.GetDecryption()
	}
}

func extractClientInfo(users []*protocol.User) []ClientInfo {
	if users == nil {
		return []ClientInfo{}
	}

	var clients []ClientInfo
	for _, u := range users {
		xrayEmail := u.GetEmail() // Xray 协议层 Email，实际存储用户 UUID
		client := ClientInfo{
			UserUUID: xrayEmail,
			ID:       xrayEmail,
		}

		if account := u.GetAccount(); account != nil {
		protoMsg, err := account.GetInstance()
		if err != nil {
			log.Printf("[extractClientInfo] %s: failed to get account instance: %v", xrayEmail, err)
				clients = append(clients, client)
				continue
			}

			switch v := protoMsg.(type) {
			case *vless.Account:
				client.ID = v.GetId()
				client.Flow = v.GetFlow()
			case *vmess.Account:
				client.ID = v.GetId()
			case *shadowsocks.Account:
				client.ID = v.GetPassword()
			case *shadowsocks2022.Account:
				client.ID = v.GetKey()
			case *hysteriaAccount.Account:
				client.ID = v.GetAuth()
			case *trojan.Account:
				client.ID = v.GetPassword()
			default:
				type idProvider interface{ GetId() string }
				type passwordProvider interface{ GetPassword() string }
				type flowProvider interface{ GetFlow() string }
				if ip, ok := protoMsg.(idProvider); ok {
					client.ID = ip.GetId()
				}
				if pp, ok := protoMsg.(passwordProvider); ok {
					if client.ID == "" {
						client.ID = pp.GetPassword()
					}
				}
				if fp, ok := protoMsg.(flowProvider); ok {
					client.Flow = fp.GetFlow()
				}
				log.Printf("[extractClientInfo] %s: unknown account type %T", xrayEmail, protoMsg)
			}
		} else {
			log.Printf("[extractClientInfo] %s: no account found in user object", xrayEmail)
		}

		if client.ID == "" {
			client.ID = xrayEmail
		}

		clients = append(clients, client)
	}

	return clients
}

// ==================== buildInboundJSON 及相关函数 ====================

// normalizeProtocolName 将数据库协议名转换为 xray-core infra/conf 识别的名称
func normalizeProtocolName(protocol string) string {
	if protocol == "shadowsocks2022" {
		return "shadowsocks" // Xray infra/conf 使用 "shadowsocks"，SS2022 由 method（如 2022-blake3-aes-256-gcm）区分
	}
	return protocol
}

func buildInboundJSON(node NodeInboundInfo) ([]byte, error) {
	inbound := map[string]interface{}{
		"port":     node.Port,
		"protocol": normalizeProtocolName(node.Protocol),
		"tag":      node.Tag,
	}
	if node.Listen != "" {
		inbound["listen"] = node.Listen
	}

	settings := buildProxySettingsJSON(node)
	inbound["settings"] = settings

	// Hysteria 基于 QUIC，必须在 streamSettings 中指定 network=hysteria
	if node.Protocol == "hysteria" || node.Transport != "" || node.StreamSecurity != "" {
		stream := buildStreamSettingsJSON(node)
		if stream != nil {
			inbound["streamSettings"] = stream
		}
	}

	sniffingConfig := map[string]interface{}{
		"enabled": node.SniffingEnabled,
	}
	if node.SniffingRouteOnly {
		sniffingConfig["routeOnly"] = true
	}
	if node.SniffingDestOverride != "" {
		sniffingConfig["destOverride"] = splitAndTrim(node.SniffingDestOverride)
	} else {
		sniffingConfig["destOverride"] = []string{"http", "tls"}
	}
	inbound["sniffing"] = sniffingConfig

	return json.Marshal(inbound)
}

func buildProxySettingsJSON(node NodeInboundInfo) map[string]interface{} {
	switch node.Protocol {
	case "vless":
		return map[string]interface{}{
			"clients":    []interface{}{},
			"decryption": "none",
		}
	case "vmess":
		return map[string]interface{}{
			"clients": []interface{}{},
		}
	case "shadowsocks":
		settings := map[string]interface{}{
			"users": []interface{}{},
		}
		if node.Method != "" {
			settings["method"] = node.Method
		} else {
			settings["method"] = "aes-256-gcm"
		}
		return settings
	case "shadowsocks2022":
		// Shadowsocks 2022 多用户模式：顶层 password 即服务端主密钥 server_key（Xray 配置字段 config.Key）
		method := node.Method
		if method == "" {
			method = "2022-blake3-aes-256-gcm"
		}
		ss2022Settings := map[string]interface{}{
			"method":   method,
			"password": deriveSS2022ServerKey(node.NodeID), // 服务端主密钥 server_key（由节点 ID 确定性派生）
		}
		// SS2022 需要在创建入站时就包含用户（MultiUserServerConfig），否则不支持 AlterInbound 动态添加
		if len(node.Users) > 0 {
			var users []interface{}
			for _, u := range node.Users {
				// Xray 对用户 password 执行 base64.StdEncoding.DecodeString，必须传入合法 base64
				// 使用 SHA-256(UUID) 派生确定性密钥，保证同一用户密钥稳定可复现
				userKeyBytes := sha256.Sum256([]byte(u.UserUUID))
				users = append(users, map[string]interface{}{
					"email":    u.UserUUID,
					"password": base64.StdEncoding.EncodeToString(userKeyBytes[:]),
				})
			}
			ss2022Settings["users"] = users
		} else {
			ss2022Settings["users"] = []interface{}{}
		}
		return ss2022Settings
	case "hysteria":
		// 该 xray-core 版本的 Hysteria 入站仅需 users/version（proxy 层）；
		// obfs/tls 不在 proxy 配置中（传输层 QUIC 自带 TLS，且本版本无 obfs 字段）
		hv := node.HysteriaVersion
		if hv <= 0 {
			hv = 2
		}
		return map[string]interface{}{
			"users":   []interface{}{},
			"version": hv,
		}
	case "trojan":
		return map[string]interface{}{
			"users": []interface{}{},
		}
	default:
		return map[string]interface{}{
			"clients": []interface{}{},
		}
	}
}

func buildStreamSettingsJSON(node NodeInboundInfo) map[string]interface{} {
	network := node.Transport
	if network == "mkcp" {
		network = "kcp"
	}
	// Hysteria 基于 QUIC，传输层网络必须是 "hysteria"（不能走 tcp/ws 等）
	if node.Protocol == "hysteria" {
		network = "hysteria"
	}
	stream := map[string]interface{}{
		"network": network,
	}

	switch network {
	case "tcp":
		tcpSettings := map[string]interface{}{}
		needsTcpSettings := false
		if node.HeaderType != "" {
			tcpSettings["header"] = map[string]interface{}{
				"type": node.HeaderType,
			}
			if node.HeaderType == "http" && node.Host != "" {
				tcpSettings["header"].(map[string]interface{})["request"] = map[string]interface{}{
					"headers": map[string]interface{}{
						"Host": []string{node.Host},
					},
				}
			}
			needsTcpSettings = true
		}
		if needsTcpSettings {
			stream["tcpSettings"] = tcpSettings
		}

	case "ws":
		wsSettings := map[string]interface{}{
			"path": node.Path,
		}
		if node.Host != "" {
			wsSettings["headers"] = map[string]interface{}{
				"Host": node.Host,
			}
		}
		if node.WsHeartbeatPeriod > 0 {
			wsSettings["heartbeat_period"] = node.WsHeartbeatPeriod
		}
		stream["wsSettings"] = wsSettings

	case "mkcp", "kcp":
		kcpSettings := map[string]interface{}{
			"mtu":              node.KcpMtu,
			"tti":              node.KcpTti,
			"uplinkCapacity":   node.KcpUplinkCapacity,
			"downlinkCapacity": node.KcpDownlinkCapacity,
		}
		stream["kcpSettings"] = kcpSettings

	case "grpc":
		grpcSettings := map[string]interface{}{
			"serviceName": node.ServiceName,
		}
		if node.GrpcMultiMode {
			grpcSettings["multiMode"] = true
		}
		stream["grpcSettings"] = grpcSettings

	case "httpupgrade":
		httpUpHost := node.HTTPUpHost
		if httpUpHost == "" {
			httpUpHost = node.Host
		}
		httpUpPath := node.HTTPUpPath
		if httpUpPath == "" {
			httpUpPath = node.Path
		}
		stream["httpupgradeSettings"] = map[string]interface{}{
			"host": httpUpHost,
			"path": httpUpPath,
		}

	case "splithttp":
		splitSettings := map[string]interface{}{
			"host": node.Host,
			"path": node.Path,
		}
		if node.SplitHTTPMode != "" {
			splitSettings["mode"] = node.SplitHTTPMode
		}
		if node.SplitHTTPHeaders != "" {
			headers := make(map[string]string)
			for _, pair := range splitAndTrim(node.SplitHTTPHeaders) {
				kv := strings.SplitN(pair, ":", 2)
				if len(kv) == 2 {
					headers[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
				}
			}
			if len(headers) > 0 {
				splitSettings["headers"] = headers
			}
		}
		stream["splithttpSettings"] = splitSettings

	case "hysteria":
		hysteriaSettings := map[string]interface{}{}
		hv := node.HysteriaVersion
		if hv <= 0 {
			hv = 2
		}
		hysteriaSettings["version"] = hv
		if node.HysteriaUdpIdleTimeout > 0 {
			hysteriaSettings["udpIdleTimeout"] = node.HysteriaUdpIdleTimeout
		}
		stream["hysteriaSettings"] = hysteriaSettings
	}

	// Hysteria 基于 QUIC，内置 TLS 且必须有证书（未配置时由 nodeToInboundInfo 自动生成自签证书）
	if node.Protocol == "hysteria" {
		stream["security"] = "tls"
		tlsSettings := map[string]interface{}{}
		if node.SNI != "" {
			tlsSettings["serverName"] = node.SNI
		}
		if node.TLSCert != "" && node.TLSKey != "" {
			tlsSettings["certificates"] = []map[string]interface{}{
				{
					"certificate": []string{node.TLSCert},
					"key":         []string{node.TLSKey},
				},
			}
		}
		stream["tlsSettings"] = tlsSettings
	}

	// Hysteria 的 TLS 由上方 protocol 分支（node.Protocol == "hysteria"）统一处理，
	// 此处仅处理非 Hysteria 的 TLS 协议，避免重复创建 tlsSettings 覆盖掉 Hysteria 的正确配置
	if node.StreamSecurity == "tls" && node.Protocol != "hysteria" {
		stream["security"] = "tls"
		tlsSettings := map[string]interface{}{}
		if node.SNI != "" {
			tlsSettings["serverName"] = node.SNI
		}
		if node.ALPN != "" {
			alpnList := strings.Split(node.ALPN, ",")
			for i := range alpnList {
				alpnList[i] = strings.TrimSpace(alpnList[i])
			}
			tlsSettings["alpn"] = alpnList
		}
		if node.Fingerprint != "" {
			tlsSettings["fingerprint"] = node.Fingerprint
		}
					if node.TLSCert != "" && node.TLSKey != "" {
				tlsSettings["certificates"] = []map[string]interface{}{
					{
						"certificate": []string{node.TLSCert},
						"key":         []string{node.TLSKey},
					},
				}
			}
			stream["tlsSettings"] = tlsSettings
	} else if node.StreamSecurity == "reality" && strings.ToLower(node.Protocol) == "vless" {
		stream["security"] = "reality"
		realitySettings := map[string]interface{}{}
		dest := node.RealityDest
		if dest == "" {
			dest = node.SNI
		}
		if dest != "" {
			realitySettings["dest"] = dest
		}

		if node.RealityServerNames != "" {
			realitySettings["serverNames"] = splitAndTrim(node.RealityServerNames)
		} else if dest != "" {
			realitySettings["serverNames"] = []string{stripPort(dest)}
		}

		if node.RealityXver > 0 {
			realitySettings["xver"] = node.RealityXver
		}

		if node.RealityShortID != "" {
			shortIds := filterHexStrings(node.RealityShortID)
			if len(shortIds) > 0 {
				realitySettings["shortIds"] = shortIds
			}
		}

		if node.RealityPrivateKey != "" {
			realitySettings["privateKey"] = node.RealityPrivateKey
		}

		if node.RealitySpiderX != "" {
			realitySettings["spiderX"] = node.RealitySpiderX
		}
		if node.Fingerprint != "" {
			realitySettings["fingerprint"] = node.Fingerprint
		}
		stream["realitySettings"] = realitySettings
	}

	return stream
}

func stripPort(s string) string {
	idx := strings.LastIndex(s, ":")
	if idx == -1 {
		return s
	}
	return s[:idx]
}

func splitAndTrim(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func filterHexStrings(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" && isValidHex(trimmed) {
			result = append(result, trimmed)
		}
	}
	return result
}

func isValidHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// validateNodeConfig 校验节点配置的有效性
func validateNodeConfig(node NodeInboundInfo) error {
	return nil
}
