package services

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"golang.org/x/net/http2"
)

// XrayAPIClient Xray API 客户端 (使用 gRPC/h2c 协议)
// 通过 HTTP/2 cleartext (h2c) + gRPC wire format 与 Xray API 通信
type XrayAPIClient struct {
	host    string
	port    int
	timeout int

	once    sync.Once
	http    *http.Client
	baseURL string
	initErr error
}

// XrayAPIConfig Xray API 配置
type XrayAPIConfig struct {
	Host    string // Xray API 主机地址
	Port    int    // Xray gRPC API 端口 (默认 10085)
	Timeout int    // 请求超时时间(秒)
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

// InboundConfig 入站配置
type InboundConfig struct {
	Tag            string                 `json:"tag"`
	Protocol       string                 `json:"protocol"`
	Settings       map[string]interface{} `json:"settings"`
	StreamSettings map[string]interface{} `json:"streamSettings"`
}

// UserConfig 用户配置
type UserConfig struct {
	Email    string  `json:"email"`
	ID       string  `json:"id"`
	AlterID  *uint   `json:"alterId,omitempty"`
	Security *string `json:"security,omitempty"`
	Type     *string `json:"type,omitempty"`
	Network  *string `json:"network,omitempty"`
	Protocol string  `json:"protocol"`
}

// NewXrayAPIClient 创建Xray API客户端
func NewXrayAPIClient(config XrayAPIConfig) (*XrayAPIClient, error) {
	if config.Port == 0 {
		config.Port = 10085
	}
	if config.Timeout == 0 {
		config.Timeout = 30
	}

	return &XrayAPIClient{
		host:    config.Host,
		port:    config.Port,
		timeout: config.Timeout,
	}, nil
}

// init 初始化 h2c HTTP/2 客户端
func (c *XrayAPIClient) init() error {
	c.once.Do(func() {
		addr := fmt.Sprintf("%s:%d", c.host, c.port)

		// 创建 h2c transport — 直接拨号 TCP 后做 HTTP/2 preface + settings
		h2t := &http2.Transport{
			AllowHTTP: true, // 允许明文 h2c
			DialTLS: func(network, addr string, cfg *tls.Config) (net.Conn, error) {
				// 不加密，直接拨号 TCP
				return net.DialTimeout(network, addr, time.Duration(c.timeout)*time.Second)
			},
		}

		c.http = &http.Client{
			Timeout:   time.Duration(c.timeout) * time.Second,
			Transport: h2t,
		}
		c.baseURL = "http://" + addr
	})
	return c.initErr
}

// invoke gRPC 调用 — HTTP/2 POST + gRPC wire format
func (c *XrayAPIClient) invoke(method string, request []byte) ([]byte, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	// gRPC wire format: 1 byte flags (0=uncompressed) + 4 bytes length (big-endian) + data
	var framed bytes.Buffer
	framed.WriteByte(0)
	binary.Write(&framed, binary.BigEndian, uint32(len(request)))
	framed.Write(request)

	requestURL := c.baseURL + method

	req, err := http.NewRequest("POST", requestURL, &framed)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v", err)
	}

	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Te", "trailers")
	req.Header.Set("Grpc-Timeout", fmt.Sprintf("%d", c.timeout*1000)+"m")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gRPC call failed (%s): %v", method, err)
	}
	defer resp.Body.Close()

	// DEBUG: log all response headers and trailers for troubleshooting
	debugHeaders := fmt.Sprintf("Status=%d Headers=%v", resp.StatusCode, resp.Header)
	if len(resp.Trailer) > 0 {
		debugHeaders += fmt.Sprintf(" Trailers=%v", resp.Trailer)
	}
	log.Printf("[gRPC DEBUG] %s <- %s", method, debugHeaders)

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("gRPC call failed (%s): HTTP %d - %s", method, resp.StatusCode, string(body))
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %v", err)
	}

	// DEBUG: log raw response
	log.Printf("[gRPC DEBUG] %s response: %d bytes, hex=%x", method, len(respBody), respBody)

	// gRPC trailer-only response check: when the server returns an error,
	// it may send only trailers (no DATA frames). In that case, read the
	// gRPC status from HTTP/2 trailers and return a descriptive error.
	if len(respBody) == 0 {
		status := resp.Trailer.Get("Grpc-Status")
		msg := resp.Trailer.Get("Grpc-Message")
		// Also try resp.Header — some h2c implementations put trailers there
		if status == "" {
			status = resp.Header.Get("Grpc-Status")
		}
		if msg == "" {
			msg = resp.Header.Get("Grpc-Message")
		}
		if status != "" && status != "0" {
			if msg != "" {
				// URL-safe unescape the gRPC message (percent-encoded)
				unescaped, _ := url.QueryUnescape(msg)
				return nil, fmt.Errorf("gRPC error (status=%s): %s", status, unescaped)
			}
			return nil, fmt.Errorf("gRPC error (status=%s)", status)
		}
		// No error in trailers — empty response is valid for RPCs with empty return type
		return []byte{}, nil
	}

	// 解析 gRPC frame: 1 byte flags + 4 bytes length + data
	if len(respBody) < 5 {
		return nil, fmt.Errorf("response too short: %d bytes, hex=%x", len(respBody), respBody)
	}
	return respBody[5:], nil
}

// TestConnection 测试连接 — 通过 ListInbounds 获取入站列表来判断健康状态
func (c *XrayAPIClient) TestConnection() error {
	tags, err := c.ListInbounds()
	if err != nil {
		return err
	}
	log.Printf("Xray gRPC API healthy: %s:%d (inbounds: %v)", c.host, c.port, tags)
	return nil
}

// ==================== HandlerService 实现 ====================

// ListInbounds 列出所有入站配置
func (c *XrayAPIClient) ListInbounds() ([]string, error) {
	if err := c.init(); err != nil {
		return nil, err
	}

	resp, err := c.invoke("/xray.app.proxyman.command.HandlerService/ListInbounds", []byte{})
	if err != nil {
		return nil, fmt.Errorf("ListInbounds failed: %v", err)
	}

	tags, err := parseInboundList(resp)
	if err != nil {
		return nil, fmt.Errorf("failed to parse ListInboundResponse: %v", err)
	}

	if tags == nil {
		tags = []string{}
	}
	return tags, nil
}

// GetUserTraffic 获取单个用户流量
func (c *XrayAPIClient) GetUserTraffic(email string, reset bool) (*UserTraffic, error) {
	emailBytes := encodeProtoString(1, email)

	resp, err := c.invoke("/xray.app.proxyman.command.HandlerService/GetUserTraffic", emailBytes)
	if err != nil {
		return nil, fmt.Errorf("GetUserTraffic failed: %v", err)
	}

	users, err := parseUserTrafficList(resp)
	if err != nil {
		return nil, fmt.Errorf("failed to parse GetUserResponse: %v", err)
	}

	if len(users) == 0 {
		return nil, fmt.Errorf("user %s not found", email)
	}
	return users[0], nil
}

// GetAllUserTraffic 获取所有用户流量
func (c *XrayAPIClient) GetAllUserTraffic(reset bool) ([]*UserTraffic, error) {
	resp, err := c.invoke("/xray.app.proxyman.command.HandlerService/GetAllUserTraffic", []byte{})
	if err != nil {
		return nil, fmt.Errorf("GetAllUserTraffic failed: %v", err)
	}

	users, err := parseUserTrafficList(resp)
	if err != nil {
		return nil, fmt.Errorf("failed to parse GetUserResponse: %v", err)
	}

	if users == nil {
		users = []*UserTraffic{}
	}
	return users, nil
}

// ResetUserTraffic 重置单个用户流量
func (c *XrayAPIClient) ResetUserTraffic(email string) error {
	emailBytes := encodeProtoString(1, email)

	_, err := c.invoke("/xray.app.proxyman.command.HandlerService/ResetUserTraffic", emailBytes)
	if err != nil {
		return fmt.Errorf("ResetUserTraffic failed for %s: %v", email, err)
	}

	log.Printf("Traffic reset for user: %s", email)
	return nil
}

// ResetAllTraffic 重置所有用户流量
func (c *XrayAPIClient) ResetAllTraffic() error {
	_, err := c.invoke("/xray.app.proxyman.command.HandlerService/ResetAllTraffic", []byte{})
	if err != nil {
		return fmt.Errorf("ResetAllTraffic failed: %v", err)
	}

	log.Printf("All traffic reset successfully")
	return nil
}

// GetStats 获取统计信息
func (c *XrayAPIClient) GetStats(pattern string, reset bool) ([]*StatItem, error) {
	req := makeProtoMessage(map[uint64]interface{}{
		1: pattern,
	})

	resp, err := c.invoke("/xray.app.stats.command.StatsService/GetStats", req)
	if err != nil {
		return nil, fmt.Errorf("GetStats failed: %v", err)
	}

	stats, err := parseStatList(resp)
	if err != nil {
		return nil, fmt.Errorf("failed to parse GetStatsResponse: %v", err)
	}

	if stats == nil {
		stats = []*StatItem{}
	}
	return stats, nil
}

// ==================== AddInbound / RemoveInbound 操作 ====================

// AddInbound 向 Xray 添加入站
func (c *XrayAPIClient) AddInbound(node NodeInboundInfo) error {
	req := BuildAddInboundRequest(node)
	log.Printf("[AddInbound DEBUG] tag=%s protocol=%s port=%d transport=%s addr=%s reqLen=%d hex=%x",
		node.Tag, node.Protocol, node.Port, node.Transport, node.Address, len(req), req)

	_, err := c.invoke("/xray.app.proxyman.command.HandlerService/AddInbound", req)
	if err != nil {
		return fmt.Errorf("AddInbound failed for %s: %v", node.Tag, err)
	}

	log.Printf("Xray API: Added inbound %s (protocol=%s, port=%d, transport=%s)",
		node.Tag, node.Protocol, node.Port, node.Transport)
	return nil
}

// RemoveInbound 从 Xray 移除入站
func (c *XrayAPIClient) RemoveInbound(tag string) error {
	req := BuildRemoveInboundRequest(tag)

	_, err := c.invoke("/xray.app.proxyman.command.HandlerService/RemoveInbound", req)
	if err != nil {
		return fmt.Errorf("RemoveInbound failed for %s: %v", tag, err)
	}

	log.Printf("Xray API: Removed inbound %s", tag)
	return nil
}

// ==================== AlterInbound 操作 ====================

// AlterInboundAddUser 向指定入站添加用户
func (c *XrayAPIClient) AlterInboundAddUser(inboundTag string, info NodeUserInfo) error {
	req := BuildAddUserRequest(inboundTag, info)

	_, err := c.invoke("/xray.app.proxyman.command.HandlerService/AlterInbound", req)
	if err != nil {
		return fmt.Errorf("AlterInbound AddUser failed for %s@%s: %v", info.Email, inboundTag, err)
	}

	log.Printf("Xray API: Added user %s to inbound %s (protocol=%s)", info.Email, inboundTag, info.Protocol)
	return nil
}

// AlterInboundRemoveUser 从指定入站移除用户
func (c *XrayAPIClient) AlterInboundRemoveUser(inboundTag string, email string) error {
	req := BuildRemoveUserRequest(inboundTag, email)

	_, err := c.invoke("/xray.app.proxyman.command.HandlerService/AlterInbound", req)
	if err != nil {
		return fmt.Errorf("AlterInbound RemoveUser failed for %s@%s: %v", email, inboundTag, err)
	}

	log.Printf("Xray API: Removed user %s from inbound %s", email, inboundTag)
	return nil
}

// ==================== 辅助方法 ====================

// encodeProtoString 编码 protobuf string 字段
func encodeProtoString(fieldNum int, value string) []byte {
	tag := (fieldNum << 3) | 2
	data := []byte(value)
	result := make([]byte, 0, 2+len(data))
	result = appendVarint(result, tag)
	result = appendVarint(result, len(data))
	result = append(result, data...)
	return result
}

// appendVarint 追加 varint
func appendVarint(buf []byte, n interface{}) []byte {
	switch v := n.(type) {
	case int:
		return appendVarintU(buf, uint64(v))
	case int64:
		return appendVarintU(buf, uint64(v))
	case uint64:
		return appendVarintU(buf, v)
	case uint32:
		return appendVarintU(buf, uint64(v))
	default:
		return buf
	}
}

// appendVarintU 无符号 varint 编码
func appendVarintU(buf []byte, v uint64) []byte {
	for v >= 0x80 {
		buf = append(buf, byte(v)|0x80)
		v >>= 7
	}
	return append(buf, byte(v))
}

// makeProtoMessage 构建简单 protobuf message
func makeProtoMessage(fields map[uint64]interface{}) []byte {
	var result []byte
	for fieldNum, value := range fields {
		switch v := value.(type) {
		case string:
			tag := (int(fieldNum) << 3) | 2
			result = appendVarint(result, tag)
			result = appendVarint(result, len(v))
			result = append(result, []byte(v)...)
		case bool:
			tag := (int(fieldNum) << 3) | 0
			result = appendVarint(result, tag)
			if v {
				result = appendVarint(result, 1)
			} else {
				result = appendVarint(result, 0)
			}
		case int64:
			tag := (int(fieldNum) << 3) | 0
			result = appendVarint(result, tag)
			result = appendVarint(result, v)
		}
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
	return nil
}
