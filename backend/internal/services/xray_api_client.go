package services

import (
	"context"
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
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
	hysteriaAccount "github.com/xtls/xray-core/proxy/hysteria/account"
	"github.com/xtls/xray-core/proxy/shadowsocks"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
	"github.com/xtls/xray-core/proxy/trojan"
	"github.com/xtls/xray-core/proxy/vless"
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

	conn     *grpc.ClientConn
	hsClient *command.HandlerServiceClient
	ssClient *statsService.StatsServiceClient
}

// XrayAPIConfig Xray API 配置
type XrayAPIConfig struct {
	Host    string // Xray API 主机地址
	Port    int    // Xray gRPC API 端口 (直接连接默认 10085，xray-proxy 默认 10086)
	Timeout int    // 请求超时时间(秒)
	APIKey  string // API Key (用于 xray-proxy 认证，留空表示直连)
}

// UserTraffic 用户流量信息
type UserTraffic struct {
	Email string
	Down  int64
	Up    int64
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
	ID     string `json:"id"`
	Email  string `json:"email"`
	Flow   string `json:"flow"`
	Up     int64  `json:"up,omitempty"`
	Down   int64  `json:"down,omitempty"`
}

// UserTrafficInfo 用户流量信息 (用于连接测试返回)
type UserTrafficInfo struct {
	Email string `json:"email"`
	Up    int64  `json:"up"`
	Down  int64  `json:"down"`
	Total int64  `json:"total"`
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
	Users      []ClientInfo `json:"users,omitempty"` // shadowsocks
	Decryption string       `json:"decryption,omitempty"` // VLESS
	Method     string       `json:"method,omitempty"` // Shadowsocks cipher
}

// DetailStream 流设置 (streamSettings)
type DetailStream struct {
	Network string `json:"network,omitempty"`
	Security string `json:"security,omitempty"`

	// 传输层特定设置
	TCPS     map[string]interface{} `json:"tcpSettings,omitempty"`
	WSSettings map[string]interface{} `json:"wsSettings,omitempty"`
	HTTP2Settings map[string]interface{} `json:"httpSettings,omitempty"`
	GRPCSettings map[string]interface{} `json:"grpcSettings,omitempty"`
	QUICSettings map[string]interface{} `json:"quicSettings,omitempty"`
	HTTPUpSettings map[string]interface{} `json:"httpupgradeSettings,omitempty"`
	SplitSettings  map[string]interface{} `json:"splithttpSettings,omitempty"`
	XHTTPSettings  map[string]interface{} `json:"xhttpSettings,omitempty"`

	// 安全层特定设置
	TLSSettings     map[string]interface{} `json:"tlsSettings,omitempty"`
	RealitySettings map[string]interface{} `json:"realitySettings,omitempty"`
}

// SniffingConfig 域解析嗅探设置
type SniffingConfig struct {
	Enabled        bool     `json:"enabled"`
	RouteOnly      bool     `json:"routeOnly,omitempty"`
	DestOverride   []string `json:"destOverride,omitempty"`
	MetadataOnly   bool     `json:"metadataOnly,omitempty"`
}

// NodeInboundInfo 节点入站信息 (用于构建 Xray 入站配置)
type NodeInboundInfo struct {
	Tag                       string
	Name                      string
	Protocol                  string // vmess, vless, trojan, shadowsocks
	Address                   string
	Listen                    string // 绑定地址 (Xray listen 字段)
	Port                      int
	Transport                 string // tcp, ws, h2, grpc, quic, httpupgrade, splithttp, xhttp
	Path                      string
	Host                      string
	TLS                       bool
	SNI                       string
	StreamSecurity            string // tls, reality, none
	Fingerprint               string
	ALPN                      string
	AllowInsecure             bool
	RealityDest               string
	RealityXver               uint32
	RealityShortID            string
	RealitySpiderX            string
	RealityPrivateKey         string
	RealityServerNames        string // 逗号分隔
	ServiceName               string
	HeaderType                string
	QuicSecurity              string
	QuicKey                   string
	QuicType                  string
	GrpcMultiMode             bool
	GrpcIdleTimeout           int
	GrpcHealthCheck           bool
	GrpcPermitWithoutStream   bool
	HTTPUpHost                string
	HTTPUpPath                string
	XHTTPMode                 string
	XHTTPPRName               string
	XHTTPExtra                string
	Method                    string // Shadowsocks cipher
	UserLevel                 uint32
	TrojanFlood               bool
	// Sniffing
	SniffingEnabled           bool
	SniffingDestOverride      string // 逗号分隔
	SniffingRouteOnly         bool
}

// NodeUserInfo 节点用户信息 (用于添加/修改用户)
type NodeUserInfo struct {
	Email     string
	Flow      string
	Protocol  string
	UserLevel uint32
}

// NewXrayAPIClient 创建Xray API客户端
func NewXrayAPIClient(cfg XrayAPIConfig) (*XrayAPIClient, error) {
	if cfg.Port == 0 {
		cfg.Port = 10086 // 默认通过 xray-proxy
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 30
	}

	return &XrayAPIClient{
		addr:    fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
		timeout: cfg.Timeout,
		apiKey:  cfg.APIKey,
	}, nil
}

// authDialFunc 返回一个带有认证逻辑的拨号函数 (用于 xray-proxy)
//
// 认证流程：客户端直接发送 "OK <key>\x00"，服务端直接读取验证。
// 不再等待服务端挑战，消除了握手阶段的等待死锁。
func authDialFunc(apiKey string) func(ctx context.Context, addr string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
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
			return nil, fmt.Errorf("连接失败: %w", err)
		}
		// 直接发送认证响应（不再等待服务端挑战）
		response := fmt.Sprintf("OK %s\x00", apiKey)
		if _, err := conn.Write([]byte(response)); err != nil {
			conn.Close()
			return nil, fmt.Errorf("发送认证响应失败: %w", err)
		}
		return conn, nil
	}
}

// init 初始化 gRPC 连接
func (c *XrayAPIClient) init() error {
	if c.conn != nil {
		return nil
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(1024*1024*1024)),
	}

	if c.apiKey != "" {
		// 通过 xray-proxy 连接，使用认证拨号器
		opts = append(opts, grpc.WithContextDialer(authDialFunc(c.apiKey)))
	}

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

// TestConnection 测试连接（仅验证连通性）
func (c *XrayAPIClient) TestConnection() error {
	result, err := c.TestConnectionDetail()
	if err != nil {
		return err
	}
	_ = result // 兼容旧接口，忽略详细结果
	return nil
}

// TestConnectionDetail 测试连接并返回详细结果（含延迟、用户流量）
func (c *XrayAPIClient) TestConnectionDetail() (*ConnectionTestResult, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	hsClient := *c.hsClient

	// 测量延迟
	start := time.Now()
	resp, err := hsClient.ListInbounds(ctx, &command.ListInboundsRequest{})
	elapsed := time.Since(start)

	if err != nil {
		return nil, fmt.Errorf("ListInbounds failed: %w", err)
	}

	// 解析入站详情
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

	// 过滤出节点入站（排除系统入站）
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

	// 查询所有用户流量统计
	allTraffic, err := c.GetAllUserTraffic(false)
	trafficMap := make(map[string]*UserTraffic)
	for _, t := range allTraffic {
		trafficMap[t.Email] = t
	}

	// 将流量数据关联到每个入站的 Client 列表中
	for _, ib := range details {
		if ib.Settings == nil {
			continue
		}
		for _, clientList := range [][]ClientInfo{ib.Settings.Clients, ib.Settings.Users} {
			for i := range clientList {
				email := clientList[i].Email
				if email == "" {
					email = clientList[i].ID
				}
				if t, ok := trafficMap[email]; ok {
					clientList[i].Up = t.Up
					clientList[i].Down = t.Down
				}
			}
		}
	}

	// 构建用户流量列表
	var users []UserTrafficInfo
	for email, t := range trafficMap {
		users = append(users, UserTrafficInfo{
			Email: email,
			Up:    t.Up,
			Down:  t.Down,
			Total: t.Up + t.Down,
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

// ==================== HandlerService 实现 ====================

// ListInbounds 列出所有入站配置（仅 tag）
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

// ListInboundsDetail 列出所有入站详细信息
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

// ==================== StatsService 实现 ====================

// GetUserTraffic 获取单个用户流量
func (c *XrayAPIClient) GetUserTraffic(email string, reset bool) (*UserTraffic, error) {
	allTraffic, err := c.GetAllUserTraffic(reset)
	if err != nil {
		return nil, err
	}

	for _, t := range allTraffic {
		if t.Email == email {
			return t, nil
		}
	}
	return nil, fmt.Errorf("user %s not found", email)
}

// GetAllUserTraffic 获取所有用户流量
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

		// Pattern: user>>>email>>>traffic>>>(downlink|uplink)
		if len(name) > 0 {
			parts := splitStatName(name)
			if len(parts) >= 4 && parts[0] == "user" && parts[2] == "traffic" {
				email := parts[1]
				if _, ok := trafficMap[email]; !ok {
					trafficMap[email] = &UserTraffic{Email: email}
				}
				if parts[3] == "uplink" {
					trafficMap[email].Up = value
				} else if parts[3] == "downlink" {
					trafficMap[email].Down = value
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

// ResetAllTraffic 重置所有用户流量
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

// GetStats 获取统计信息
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

// ==================== AddInbound / RemoveInbound 操作 ====================

// AddInbound 向 Xray 添加入站 (参考 3x-ui: JSON -> conf.Build() -> protobuf)
func (c *XrayAPIClient) AddInbound(node NodeInboundInfo) error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	// 构建入站 JSON 配置
	inboundJSON, err := buildInboundJSON(node)
	if err != nil {
		return fmt.Errorf("failed to build inbound JSON for %s: %w", node.Tag, err)
	}

	// 使用 xray-core 官方 conf 库解析 JSON 并构建 protobuf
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

// RemoveInbound 从 Xray 移除入站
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

// ==================== AlterInbound 操作 ====================

// AlterInboundAddUser 向指定入站添加用户 (参考 3x-ui 的 AddUser 实现)
func (c *XrayAPIClient) AlterInboundAddUser(inboundTag string, info NodeUserInfo) error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	account := buildUserAccount(info.Protocol, info.Email, info.Flow)

	user := &protocol.User{
		Level:   info.UserLevel,
		Email:   info.Email,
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
		return fmt.Errorf("AlterInbound AddUser failed for %s@%s: %w", info.Email, inboundTag, err)
	}
	return nil
}

// AlterInboundRemoveUser 从指定入站移除用户
func (c *XrayAPIClient) AlterInboundRemoveUser(inboundTag string, email string) error {
	if err := c.init(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.timeout)*time.Second)
	defer cancel()

	operation := &command.RemoveUserOperation{Email: email}

	client := *c.hsClient
	_, err := client.AlterInbound(ctx, &command.AlterInboundRequest{
		Tag:       inboundTag,
		Operation: serial.ToTypedMessage(operation),
	})
	if err != nil {
		return fmt.Errorf("AlterInbound RemoveUser failed for %s@%s: %w", email, inboundTag, err)
	}
	return nil
}

// ==================== 辅助方法 ====================

// buildUserAccount 根据协议构建用户 Account（参考 3x-ui 的实现）
func buildUserAccount(protocol, email, flow string) *serial.TypedMessage {
	switch protocol {
	case "vmess":
		return serial.ToTypedMessage(&vmess.Account{
			Id: email,
		})
	case "vless":
		return serial.ToTypedMessage(&vless.Account{
			Id:         email,
			Flow:       flow,
			Encryption: "none",
		})
	case "trojan":
		return serial.ToTypedMessage(&trojan.Account{
			Password: email,
		})
	case "shadowsocks":
		return serial.ToTypedMessage(&shadowsocks.Account{
			Password:   email,
			CipherType: shadowsocks.CipherType_AES_256_GCM,
		})
	default:
		return serial.ToTypedMessage(&vless.Account{
			Id:         email,
			Flow:       flow,
			Encryption: "none",
		})
	}
}

// splitStatName 拆分统计名称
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

// FormatTraffic 格式化流量显示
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

// Close 关闭连接
func (c *XrayAPIClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

// ==================== 入站解析 (core.InboundHandlerConfig → InboundDetail) ====================

// parseInboundHandler 从 core.InboundHandlerConfig 解析入站详细信息
func parseInboundHandler(handler *core.InboundHandlerConfig) *InboundDetail {
	if handler == nil {
		return nil
	}

	detail := &InboundDetail{
		Tag: handler.GetTag(),
	}

	// 解析 ReceiverSettings → ReceiverConfig
	if receiver := handler.GetReceiverSettings(); receiver != nil {
		parseReceiverSettings(receiver, detail)
	}

	// 解析 ProxySettings
	if proxySettings := handler.GetProxySettings(); proxySettings != nil {
		parseProxySettings(proxySettings, detail)
	}

	return detail
}

// parseReceiverSettings 从 TypedMessage 反序列化并解析 ReceiverConfig
func parseReceiverSettings(typedMsg *serial.TypedMessage, detail *InboundDetail) {
	protoMsg, err := typedMsg.GetInstance()
	if err != nil {
		return
	}

	rcv, ok := protoMsg.(*proxyman.ReceiverConfig)
	if !ok || rcv == nil {
		return
	}

	// 端口
	if portList := rcv.GetPortList(); portList != nil && len(portList.GetRange()) > 0 {
		detail.Port = int(portList.GetRange()[0].GetFrom())
	}

	// 监听地址
	if listen := rcv.GetListen(); listen != nil {
		detail.Listen = listen.String()
	}

	// StreamSettings
	if stream := rcv.GetStreamSettings(); stream != nil {
		parseStreamSettings(stream, detail)
	}

	// Sniffing — 直接从 protobuf 解析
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

// parseStreamSettings 解析 StreamConfig，填入嵌套结构
func parseStreamSettings(stream *internet.StreamConfig, detail *InboundDetail) {
	detail.Stream = &DetailStream{}

	// 传输协议
	transportName := stream.GetProtocolName()
	if transportName != "" {
		detail.Stream.Network = strings.ToLower(transportName)
	}

	// 传输层特定配置
	if transportSettings := stream.GetTransportSettings(); transportSettings != nil {
		for _, cfg := range transportSettings {
			parseTransportConfig(cfg, detail.Stream)
		}
	}

	// 安全类型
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

	// 安全配置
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
				if v.AllowInsecure {
					tlsSettings["allowInsecure"] = true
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
				// serverNames — 优先用数组形式，其次用单字符串 fallback
				if len(v.ServerNames) > 0 {
					realitySettings["serverNames"] = v.ServerNames
				} else if v.ServerName != "" {
					realitySettings["serverNames"] = []string{v.ServerName}
				}
				// privateKey (服务端必需) — x25519 密钥用 base64url 编码
				if pk := v.GetPrivateKey(); len(pk) > 0 {
					realitySettings["privateKey"] = base64.RawURLEncoding.EncodeToString(pk)
				}
				// publicKey — x25519 密钥用 base64url 编码
				if pk := v.GetPublicKey(); len(pk) > 0 {
					realitySettings["publicKey"] = base64.RawURLEncoding.EncodeToString(pk)
				}
				// shortIds — protobuf 数组形式存的是 raw binary，需 hex 编码
				if len(v.ShortIds) > 0 {
					sids := make([]string, len(v.ShortIds))
					for i, sid := range v.ShortIds {
						sids[i] = hex.EncodeToString(sid)
					}
					realitySettings["shortIds"] = sids
				} else if sid := v.GetShortId(); len(sid) > 0 {
					// 单值形式存的是 ASCII hex 字符串
					realitySettings["shortIds"] = []string{string(sid)}
				}
				// SpiderX
				if v.SpiderX != "" {
					realitySettings["spiderX"] = v.SpiderX
				}
				// SpiderY
				if len(v.SpiderY) > 0 {
					realitySettings["spiderY"] = v.SpiderY
				}
				// Xver
				if v.Xver > 0 {
					realitySettings["xver"] = v.Xver
				}
				// Show
				if v.Show {
					realitySettings["show"] = true
				}
				// Fingerprint
				if v.Fingerprint != "" {
					realitySettings["fingerprint"] = v.Fingerprint
				}
				// Type
				if v.Type != "" {
					realitySettings["type"] = v.Type
				}
				// MinClientVer — hex 字符串
				if mcv := v.GetMinClientVer(); len(mcv) > 0 {
					realitySettings["minClientVer"] = string(mcv)
				}
				// MaxClientVer — hex 字符串
				if mcv := v.GetMaxClientVer(); len(mcv) > 0 {
					realitySettings["maxClientVer"] = string(mcv)
				}
				// MaxTimeDiff
				if v.MaxTimeDiff > 0 {
					realitySettings["maxTimeDiff"] = v.MaxTimeDiff
				}
				// MasterKeyLog
				if v.MasterKeyLog != "" {
					realitySettings["masterKeyLog"] = v.MasterKeyLog
				}
				detail.Stream.RealitySettings = realitySettings
			}
		}
	}
}

// parseTransportConfig 解析传输层特定配置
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
	// gRPC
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
			if grpcCfg.Authority != "" {
				settings["authority"] = grpcCfg.Authority
			}
			stream.GRPCSettings = settings
		}

	// WebSocket
	case strings.Contains(typeName, "ws"), strings.Contains(typeName, "websocket"):
		if wsCfg, ok := protoMsg.(*xrayWs.Config); ok {
			settings := map[string]interface{}{}
			if wsCfg.Host != "" {
				settings["host"] = wsCfg.Host
			}
			if wsCfg.Path != "" {
				settings["path"] = wsCfg.Path
			}
			stream.WSSettings = settings
		}

	// TCP
	case strings.Contains(typeName, "tcp"):
		if tcpCfg, ok := protoMsg.(*tcp.Config); ok {
			settings := map[string]interface{}{}
			if tcpCfg.HeaderSettings != nil {
				headerType := tcpCfg.HeaderSettings.GetType()
				headerMsg, _ := tcpCfg.HeaderSettings.GetInstance()
				settings["header"] = describeTcpHeader(headerMsg, headerType)
			}
			stream.TCPS = settings
		}

	// HTTPUpgrade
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

	// SplitHTTP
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
			stream.SplitSettings = settings
		}

	// H2 / HTTP (older configs)
	case strings.Contains(typeName, "h2"), strings.Contains(typeName, "http"):
		stream.HTTP2Settings = map[string]interface{}{}
	}
}

// describeTcpHeader 将 TCP header 配置描述为 JSON-friendly 格式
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

// parseProxySettings 解析 ProxySettings，提取协议名和用户列表
func parseProxySettings(typedMsg *serial.TypedMessage, detail *InboundDetail) {
	protoMsg, err := typedMsg.GetInstance()
	if err != nil {
		return
	}

	// 从类型名推断协议
	typeName := typedMsg.GetType()
	if strings.Contains(typeName, "vless") {
		detail.Protocol = "vless"
	} else if strings.Contains(typeName, "vmess") {
		detail.Protocol = "vmess"
	} else if strings.Contains(typeName, "trojan") {
		detail.Protocol = "trojan"
	} else if strings.Contains(typeName, "shadowsocks") {
		detail.Protocol = "shadowsocks"
	} else if strings.Contains(typeName, "dokodemo") {
		detail.Protocol = "dokodemo"
	} else if strings.Contains(typeName, "http") {
		detail.Protocol = "http"
	}

	// 提取用户列表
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
		if detail.Protocol == "shadowsocks" {
			detail.Settings.Users = extractClientInfo(users)
		} else {
			detail.Settings.Clients = extractClientInfo(users)
		}
	case clientProvider:
		clients := v.GetClients()
		detail.Settings.Clients = extractClientInfo(clients)
	}

	// 提取 VLESS decryption
	type decryptionProvider interface {
		GetDecryption() string
	}
	if dp, ok := protoMsg.(decryptionProvider); ok {
		detail.Settings.Decryption = dp.GetDecryption()
	}
}

// extractClientInfo 从 User 列表提取用户简要信息
func extractClientInfo(users []*protocol.User) []ClientInfo {
	if users == nil {
		return []ClientInfo{}
	}

	var clients []ClientInfo
	for _, u := range users {
		email := u.GetEmail()
		client := ClientInfo{
			Email: email,
			ID:    email, // 默认使用 email 作为 ID 标识
		}

		if account := u.GetAccount(); account != nil {
			accountType := account.GetType()
			protoMsg, err := account.GetInstance()
			if err != nil {
				log.Printf("[extractClientInfo] %s: failed to get account instance: %v (type: %s)", email, err, accountType)
				clients = append(clients, client)
				continue
			}

			// 提取各协议的 ID 和 Flow
			switch v := protoMsg.(type) {
			case *vless.Account:
				client.ID = v.GetId()
				client.Flow = v.GetFlow()
			case *vmess.Account:
				client.ID = v.GetId()
			case *trojan.Account:
				client.ID = v.GetPassword()
			case *shadowsocks.Account:
				client.ID = v.GetPassword()
			default:
				// 通用接口尝试
				type idProvider interface {
					GetId() string
				}
				type passwordProvider interface {
					GetPassword() string
				}
				type flowProvider interface {
					GetFlow() string
				}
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
				log.Printf("[extractClientInfo] %s: unknown account type %T (typeURL: %s), ID=%s, Flow=%s", email, protoMsg, accountType, client.ID, client.Flow)
			}
		} else {
			log.Printf("[extractClientInfo] %s: no account found in user object", email)
		}

		// 如果 ID 最终为空，使用 email 作为 fallback
		if client.ID == "" {
			client.ID = email
		}

		clients = append(clients, client)
	}

	return clients
}

// ==================== 未使用的 import 占位 ====================

var _ = hysteriaAccount.Account{}
var _ = shadowsocks_2022.ServerConfig{}

// ==================== buildInboundJSON 及相关函数 ====================

// buildInboundJSON 将 NodeInboundInfo 构建为入站 JSON 配置（参考 3x-ui 的 JSON 格式）
func buildInboundJSON(node NodeInboundInfo) ([]byte, error) {
	inbound := map[string]interface{}{
		"port":     node.Port,
		"protocol": node.Protocol,
		"tag":      node.Tag,
	}
	// listen 是 Xray 的绑定地址，应使用 node.Listen（绑定地址字段）
	// node.Address 是节点的外部地址（用于分享链接等），不应用于 listen
	if node.Listen != "" {
		inbound["listen"] = node.Listen
	}

	// 构建 proxy settings
	settings := buildProxySettingsJSON(node)
	inbound["settings"] = settings

	// 构建 stream settings
	if node.Transport != "" || node.TLS || node.StreamSecurity != "" {
		stream := buildStreamSettingsJSON(node)
		if stream != nil {
			inbound["streamSettings"] = stream
		}
	}

	// 构建 sniffing settings (Xray 规范: routeOnly + destOverride)
	sniffingConfig := map[string]interface{}{
		"enabled": node.SniffingEnabled,
	}
	if node.SniffingRouteOnly {
		sniffingConfig["routeOnly"] = true
	}
	// destOverride: 默认为 ["http", "tls", "quic"]
	if node.SniffingDestOverride != "" {
		sniffingConfig["destOverride"] = splitAndTrim(node.SniffingDestOverride)
	} else {
		sniffingConfig["destOverride"] = []string{"http", "tls", "quic"}
	}
	inbound["sniffing"] = sniffingConfig

	return json.Marshal(inbound)
}

// buildProxySettingsJSON 构建协议设置的 JSON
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
	case "trojan":
		return map[string]interface{}{
			"clients": []interface{}{},
		}
	case "shadowsocks":
		settings := map[string]interface{}{
			"users": []interface{}{},
		}
		if node.Method != "" {
			settings["method"] = node.Method
		}
		return settings
	default:
		return map[string]interface{}{
			"clients": []interface{}{},
		}
	}
}

// buildStreamSettingsJSON 构建流设置的 JSON
func buildStreamSettingsJSON(node NodeInboundInfo) map[string]interface{} {
	stream := map[string]interface{}{
		"network": node.Transport,
	}

	// 传输层设置
	switch node.Transport {
	case "tcp":
		if node.HeaderType != "" || node.Host != "" {
			tcpSettings := map[string]interface{}{}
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
			}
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
		stream["wsSettings"] = wsSettings

	case "h2":
		h2Settings := map[string]interface{}{}
		if node.Host != "" {
			h2Settings["host"] = strings.Split(node.Host, ",")
			for i := range h2Settings["host"].([]string) {
				h2Settings["host"].([]string)[i] = strings.TrimSpace(h2Settings["host"].([]string)[i])
			}
		}
		if node.Path != "" {
			h2Settings["path"] = node.Path
		}
		stream["httpSettings"] = h2Settings

	case "grpc":
		grpcSettings := map[string]interface{}{
			"serviceName": node.ServiceName,
		}
		if node.GrpcMultiMode {
			grpcSettings["multiMode"] = true
		}
		if node.GrpcIdleTimeout > 0 {
			grpcSettings["idle_timeout"] = node.GrpcIdleTimeout
		}
		if node.GrpcHealthCheck {
			grpcSettings["health_check"] = true
		}
		if node.GrpcPermitWithoutStream {
			grpcSettings["permit_without_stream"] = true
		}
		stream["grpcSettings"] = grpcSettings

	case "quic":
		quicSettings := map[string]interface{}{}
		if node.QuicSecurity != "" {
			quicSettings["security"] = node.QuicSecurity
		}
		if node.QuicKey != "" {
			quicSettings["key"] = node.QuicKey
		}
		if node.QuicType != "" {
			quicSettings["header"] = map[string]interface{}{
				"type": node.QuicType,
			}
		}
		stream["quicSettings"] = quicSettings

	case "httpupgrade":
		httpUpHost := node.HTTPUpHost
		if httpUpHost == "" {
			httpUpHost = node.Host
		}
		httpUpPath := node.HTTPUpPath
		if httpUpPath == "" {
			httpUpPath = node.Path
		}
		httpUpSettings := map[string]interface{}{
			"host": httpUpHost,
			"path": httpUpPath,
		}
		stream["httpupgradeSettings"] = httpUpSettings

	case "splithttp":
		splitSettings := map[string]interface{}{
			"host": node.Host,
			"path": node.Path,
		}
		stream["splithttpSettings"] = splitSettings

	case "xhttp":
		xhttpSettings := map[string]interface{}{
			"host": node.Host,
			"path": node.Path,
		}
		if node.XHTTPMode != "" {
			xhttpSettings["mode"] = node.XHTTPMode
		}
		if node.XHTTPPRName != "" {
			xhttpSettings["scrambleX"] = node.XHTTPPRName
		}
		if node.XHTTPExtra != "" {
			xhttpSettings["extra"] = node.XHTTPExtra
		}
		stream["xhttpSettings"] = xhttpSettings
	}

	// 安全设置
	if node.TLS || node.StreamSecurity == "tls" {
		stream["security"] = "tls"
		tlsSettings := map[string]interface{}{}
		if node.SNI != "" {
			tlsSettings["serverName"] = node.SNI
		}
		if node.AllowInsecure {
			tlsSettings["allowInsecure"] = true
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
		stream["tlsSettings"] = tlsSettings
	} else if node.StreamSecurity == "reality" {
		stream["security"] = "reality"
		realitySettings := map[string]interface{}{}
		dest := node.RealityDest
		if dest == "" {
			dest = node.SNI
		}
		if dest != "" {
			realitySettings["dest"] = dest
		}

		// serverNames: 数组格式 (Xray 规范)
		// 优先级: 显式 RealityServerNames > 从 dest 推导
		if node.RealityServerNames != "" {
			realitySettings["serverNames"] = splitAndTrim(node.RealityServerNames)
		} else if dest != "" {
			realitySettings["serverNames"] = []string{stripPort(dest)}
		}

		if node.RealityXver > 0 {
			realitySettings["xver"] = node.RealityXver
		}

		// shortIds: 数组格式 (Xray 规范) — 每个值必须是合法 hex 字符串
		if node.RealityShortID != "" {
			shortIds := filterHexStrings(node.RealityShortID)
			if len(shortIds) > 0 {
				realitySettings["shortIds"] = shortIds
			}
		}

		// privateKey: 服务端 REALITY 必需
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

// stripPort 从 "host:port" 中提取纯主机名
func stripPort(s string) string {
	idx := strings.LastIndex(s, ":")
	if idx == -1 {
		return s
	}
	return s[:idx]
}

// splitAndTrim 将逗号分隔的字符串拆分为去除空格的字符串数组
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

// filterHexStrings 将逗号分隔的字符串拆分后只保留合法 hex 字符串（REALITY shortIds 要求）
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

// isValidHex 检查字符串是否为合法 hex（只包含 0-9, a-f, A-F）
func isValidHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// ==================== 避免未引用 import 报错 ====================

var _ = (*net.IP)(nil)
