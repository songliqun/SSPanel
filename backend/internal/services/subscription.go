package services

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"SSPanel/internal/database"
	"SSPanel/internal/models"

	"github.com/gin-gonic/gin"
)

// CheckSubscriptionTemplate 检查订阅模板中是否包含中间节点组
func (s *SubscriptionService) CheckSubscriptionTemplate(c *gin.Context) {
	templateBytes, err := os.ReadFile("data/config.yaml")
	if err != nil {
		c.JSON(500, gin.H{"hasMiddleNodeGroup": false})
		return
	}
	hasMiddleNodeGroup := strings.Contains(string(templateBytes), "中间节点")
	c.JSON(200, gin.H{"hasMiddleNodeGroup": hasMiddleNodeGroup})
}

type SubscriptionService struct{}

func NewSubscriptionService() *SubscriptionService {
	return &SubscriptionService{}
}

// GetSubscriptionByToken 通过订阅令牌获取用户的 Clash 订阅配置（公开路由）
func (s *SubscriptionService) GetSubscriptionByToken(c *gin.Context) {
	token := c.Param("token")
	db := database.GetDB()

	var nodeUsers []models.NodeUser
	db.Preload("Node").Preload("Node.Server").Preload("User").
		Joins("JOIN users ON users.id = node_users.user_id").
		Joins("JOIN nodes ON nodes.id = node_users.node_id").
		Where("users.subscription_url = ? AND users.is_active = ?", token, true).
		Where("node_users.enable = ? AND nodes.enable = ?", true, true).
		Find(&nodeUsers)

	if len(nodeUsers) == 0 {
		c.String(404, "Subscription not found")
		return
	}

	enableFreeNode := true
	routerMode := false
	var user *models.User
	if len(nodeUsers) > 0 && nodeUsers[0].User != nil {
		enableFreeNode = nodeUsers[0].User.EnableFreeNode
		routerMode = nodeUsers[0].User.RouterMode
		user = nodeUsers[0].User
	}
	config, err := buildClashConfig(nodeUsers, enableFreeNode, routerMode)
	if err != nil {
		c.String(500, "Failed to load subscription template: "+err.Error())
		return
	}

	// 从 User 表获取流量信息（TrafficMonitor 后台定时从 Xray API 同步）
	var used int64
	var total int64
	var expire int64
	if user != nil {
		used = user.TrafficUsed
		total = user.TrafficLimit
		if !user.ExpiresAt.IsZero() {
			expire = user.ExpiresAt.Unix()
		}
	}

	// 构建 Subscription-Userinfo 头：OpenClash / Clash 客户端解析订阅信息
	// 格式: upload=X; download=Y; total=Z; expire=timestamp
	// 注意: TrafficMonitor 只记录总用量，upload/download 各用总用量的一半作为近似
	halfUsed := used / 2
	userInfo := fmt.Sprintf("upload=%d; download=%d; total=%d", halfUsed, halfUsed, total)
	if expire > 0 {
		userInfo += fmt.Sprintf("; expire=%d", expire)
	}

	// 设置所有 Clash/OpenClash 客户端识别订阅信息所需的响应头
	c.Header("Subscription-Userinfo", userInfo)
	c.Header("profile-update-interval", "1440")
	c.Header("Content-Type", "text/plain; charset=utf-8")
	c.String(200, config)
}

// GetMySubscriptionURL 获取当前登录用户自己的订阅地址
func (s *SubscriptionService) GetMySubscriptionURL(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)
	db := database.GetDB()

	var user models.User
	if err := db.First(&user, userID).Error; err != nil {
		c.JSON(404, gin.H{"error": "用户不存在"})
		return
	}

	if user.SubscriptionURL == "" {
		token := generateSubscriptionToken()
		db.Model(&user).Update("subscription_url", token)
		user.SubscriptionURL = token
	}

	subURL := buildSubscriptionURL(c, user.SubscriptionURL)

	c.JSON(200, gin.H{
		"token": user.SubscriptionURL,
		"url":   subURL,
	})
}

// GetUserSubscriptionURL 获取用户的订阅地址（需认证，管理员专用）
func (s *SubscriptionService) GetUserSubscriptionURL(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var user models.User
	if err := db.First(&user, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "用户不存在"})
		return
	}

	// 如果没有订阅令牌，生成一个
	if user.SubscriptionURL == "" {
		token := generateSubscriptionToken()
		db.Model(&user).Update("subscription_url", token)
		user.SubscriptionURL = token
	}

	// 构建完整的订阅 URL
	subURL := buildSubscriptionURL(c, user.SubscriptionURL)

	c.JSON(200, gin.H{
		"token":   user.SubscriptionURL,
		"url":     subURL,
	})
}

func buildSubscriptionURL(c *gin.Context, token string) string {
	scheme := "http"
	if c.IsWebsocket() {
		scheme = "ws"
	}
	// 检查是否通过 HTTPS 访问
	if proto := c.GetHeader("X-Forwarded-Proto"); proto == "https" {
		scheme = "https"
	} else if c.Request.TLS != nil {
		scheme = "https"
	}

	host := c.Request.Host
	if host == "" {
		host = "localhost:8080"
	}

	return fmt.Sprintf("%s://%s/sub/%s", scheme, host, token)
}

func buildClashConfig(nodeUsers []models.NodeUser, enableFreeNode bool, routerMode bool) (string, error) {
	var nodeInfoBuilder strings.Builder
	var plainNames []string    // 不带前置节点的普通节点名
	var dialerNames []string   // 带前置节点的链式代理名

	// 从磁盘读取模板文件
	templateBytes, err := os.ReadFile("data/config.yaml")
	if err != nil {
		return "", err
	}
	templateContent := string(templateBytes)

	// 检测模板中是否有中间节点组
	hasMiddleNodeGroup := strings.Contains(templateContent, "中间节点")

	// 构建节点 ID → 代理名称的映射，方便查找前置节点的代理名
	nodeNameMap := make(map[uint]string)
	for _, nu := range nodeUsers {
		if nu.Node == nil {
			continue
		}
		proxyName, _ := buildProxyName(nu, *nu.Node)
		nodeNameMap[nu.Node.ID] = proxyName
	}

	// 去重标记：同一个 (nodeId, useParent) 只处理一次
	type nodeKey struct {
		NodeID    uint
		UseParent bool
	}
	processed := make(map[nodeKey]bool)

	for _, nu := range nodeUsers {
		if nu.Node == nil {
			continue
		}
		node := *nu.Node
		key := nodeKey{NodeID: node.ID, UseParent: nu.UseParent}
		if processed[key] {
			continue
		}
		processed[key] = true

		proxyName, serverAddr := buildProxyName(nu, node)

		if nu.UseParent {
			// 仅生成链式代理配置（通过前置节点访问）
			if node.ParentNodeType == "node" && node.ParentNodeId > 0 {
				if parentName, ok := nodeNameMap[node.ParentNodeId]; ok {
					chainedName := fmt.Sprintf("%s -> %s", parentName, proxyName)
					dialerNames = append(dialerNames, chainedName)
					chainedConfig := buildProxyConfigSingle(nu, node, chainedName, serverAddr)
					chainedConfig = addDialerProxy(chainedConfig, parentName)
					nodeInfoBuilder.WriteString(chainedConfig)
					nodeInfoBuilder.WriteString("\n")
				}
			} else if node.ParentNodeType == "group" && hasMiddleNodeGroup {
				chainedName := fmt.Sprintf("♻️ 中间节点 -> %s", proxyName)
				dialerNames = append(dialerNames, chainedName)
				chainedConfig := buildProxyConfigSingle(nu, node, chainedName, serverAddr)
				chainedConfig = addDialerProxy(chainedConfig, "♻️ 中间节点")
				nodeInfoBuilder.WriteString(chainedConfig)
				nodeInfoBuilder.WriteString("\n")
			}
		} else {
			// 生成直接访问的基础配置（替换 {{node_name}}）
			plainNames = append(plainNames, proxyName)

			baseConfig := buildProxyConfigSingle(nu, node, proxyName, serverAddr)
			nodeInfoBuilder.WriteString(baseConfig)
			nodeInfoBuilder.WriteString("\n")
		}
	}

	config := templateContent

	// 替换 {{node_info}} 为用户的节点代理配置（去掉尾部换行）
	nodeInfo := strings.TrimSuffix(nodeInfoBuilder.String(), "\n")
	config = strings.ReplaceAll(config, "{{node_info}}", nodeInfo)

	// 替换 {{node_name}} 为普通节点名字列表（去掉尾部换行）
	plainNamesStr := strings.TrimSuffix(formatNodeNames(plainNames), "\n")
	config = strings.ReplaceAll(config, "{{node_name}}", plainNamesStr)

	// 替换 {{node_dialer}} 为带前置节点的链式代理名字列表
	dialerNamesStr := formatNodeNames(dialerNames)
	if dialerNamesStr != "" {
		dialerNamesStr = strings.TrimSuffix(dialerNamesStr, "\n")
	}
	// 如果没有 dialer 节点，整行移除 {{node_dialer}} 占位符行
	config = replacePlaceholderLine(config, "{{node_dialer}}", dialerNamesStr)

	// 始终移除 FreeNode 标记注释
	config = stripFreeNodeComments(config)

	// 根据用户 FreeNode 开关决定是否处理免费节点相关内容
	if enableFreeNode {
		freeURL := GetFreeURL()
		if freeURL != "" {
			config = strings.ReplaceAll(config, "{{free_url}}", freeURL)
		} else {
			config = strings.ReplaceAll(config, "{{free_url}}", "")
		}
	} else {
		config = stripFreeNodeSections(config)
	}

	// 根据用户路由器模式决定是否去除 Route 模块（rule-providers + rules）
	if routerMode {
		config = stripRouteSections(config)
		// 移除了 rules 后，Clash 在 Rule 模式下无法路由流量。
		// 改为 Global 模式：所有流量走 proxy-groups 的第一个代理。
		config = strings.ReplaceAll(config, "mode: Rule", "mode: Global")
	}

	// 始终移除 Route 标记注释行（无论路由器模式开关状态）
	config = stripRouteComments(config)

	return config, nil
}

// stripFreeNodeSections 从订阅配置中移除所有免费节点相关的区块
func stripFreeNodeSections(config string) string {
	lines := strings.Split(config, "\n")
	var result []string

	inProxyProviders := false
	inFreeNodeGroup := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// 移除 proxy-providers 块
		if strings.HasPrefix(trimmed, "proxy-providers:") {
			inProxyProviders = true
			continue
		}
		if inProxyProviders {
			// 遇到顶层 key（无缩进的非空行）表示块结束
			if trimmed != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				inProxyProviders = false
			} else {
				continue
			}
		}

		// 检测 ❌ 免费节点 proxy-group
		if strings.Contains(trimmed, "- name: ❌ 免费节点") {
			inFreeNodeGroup = true
			continue
		}
		if inFreeNodeGroup {
			// 遇到下一个 - name: 表示组结束
			if strings.Contains(trimmed, "- name:") {
				inFreeNodeGroup = false
			} else {
				continue
			}
		}

		// 移除对其他组中 ❌ 免费节点引用的行
		if strings.HasPrefix(trimmed, "- ❌ 免费节点") {
			continue
		}

		result = append(result, line)
	}

	return strings.Join(result, "\n")
}

// stripFreeNodeComments 移除所有 FreeNode 标记注释行（无论 FreeNode 开关状态）
func stripFreeNodeComments(config string) string {
	lines := strings.Split(config, "\n")
	var result []string
	for _, line := range lines {
		if strings.Contains(line, "#==================>>FreeNode<<==================") {
			continue
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

// stripRouteComments 移除所有 Route 标记注释行（无论路由器模式开关状态）
func stripRouteComments(config string) string {
	lines := strings.Split(config, "\n")
	var result []string
	for _, line := range lines {
		if strings.Contains(line, "#==================>>Route<<==================") {
			continue
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

// routeMarker 用于标记需要移除的 Route 内容行（与 FreeNode 一样成对使用）
const routeMarker = "#==================>>Route<<=================="

// stripRouteSections 基于 #==================>>Route<<================== 标记，
// 采用"包裹式"删除：两个 marker 之间的所有内容被删除。
// 逻辑与 FreeNode 的 inFreeNodeGroup 完全一致——marker 成对出现，
// 第一个开启丢弃模式，第二个关闭丢弃模式。
func stripRouteSections(config string) string {
	lines := strings.Split(config, "\n")
	var result []string

	inStrip := false // 是否在两个 marker 之间（包裹区域内）

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// 遇到 Route 标记 → 切换丢弃状态，跳过该标记行本身
		if trimmed == routeMarker {
			inStrip = !inStrip
			continue
		}

		// 在包裹区域内 → 丢弃该行
		if inStrip {
			continue
		}

		result = append(result, line)
	}

	return strings.Join(result, "\n")
}

// formatNodeNames 将节点名称列表格式化为 YAML 列表项
func formatNodeNames(names []string) string {
	var sb strings.Builder
	for _, name := range names {
		sb.WriteString(fmt.Sprintf("      - %s\n", name))
	}
	return sb.String()
}

// replacePlaceholderLine 替换模板中的占位符整行：若 replacement 为空则移除整行，否则替换内容
func replacePlaceholderLine(config, placeholder, replacement string) string {
	lines := strings.Split(config, "\n")
	var result []string
	for _, line := range lines {
		if strings.Contains(line, placeholder) {
			if replacement != "" {
				line = strings.ReplaceAll(line, placeholder, replacement)
			} else {
				continue // 跳过该行
			}
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

// certServer 返回节点用于 server 字段的地址：仅当节点开启 TLS（或 Hysteria 协议，
// 其本身基于 QUIC/TLS）时，优先使用证书（certPath）解析出的域名；否则直接返回原始地址。
// 即只有开启 TLS 的节点，server 才会被自动替换为证书域名。订阅不输出 sni/servername 字段，
// 客户端直接用 server（域名）验证证书。
func certServer(node models.Node, serverAddr string) string {
	if node.Protocol != "hysteria" && node.StreamSecurity != "tls" {
		return serverAddr
	}
	if domain := extractCertDomain(node.CertPath); domain != "" {
		return domain
	}
	return serverAddr
}

func buildProxyName(nu models.NodeUser, node models.Node) (string, string) {
	// 使用节点的 address 作为服务器地址
	serverAddr := node.Address
	if serverAddr == "" {
		serverAddr = node.Server.Host
	}
	// 如果是回环地址，自动获取本机公网 IP 替代
	serverAddr = resolveToLocalhost(serverAddr)
	name := node.Remark
	if name == "" {
		name = node.Name
	}
	return name, serverAddr
}

// buildProxyConfigSingle 生成单个节点的 YAML 流式配置（单行）
func buildProxyConfigSingle(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	switch strings.ToLower(node.Protocol) {
	case "vmess":
		return buildVMessConfig(nu, node, name, serverAddr)
	case "vless":
		return buildVLESSConfig(nu, node, name, serverAddr)
	case "shadowsocks":
		return buildShadowsocksConfig(nu, node, name, serverAddr)
	case "shadowsocks2022":
		return buildSS2022Config(nu, node, name, serverAddr)
	case "trojan":
		return buildTrojanConfig(nu, node, name, serverAddr)
	case "hysteria":
		return buildHysteriaConfig(nu, node, name, serverAddr)
	default:
		return ""
	}
}

// flowMap 将 key-value 对拼接为 YAML 流式映射: {k1: v1, k2: v2, ...}
func flowMap(pairs []string) string {
	return "  - {" + strings.Join(pairs, ", ") + "}"
}

// flowNestedMap 生成带嵌套花括号的 key-value 对: key: {k1: v1, k2: v2}
func flowNestedMap(key string, pairs []string) string {
	return fmt.Sprintf("%s: {%s}", key, strings.Join(pairs, ", "))
}

func buildVMessConfig(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	transport := strings.ToLower(node.Transport)
	if transport == "" {
		transport = "tcp"
	}

	pairs := []string{
		fmt.Sprintf("name: \"%s\"", name),
		fmt.Sprintf("type: vmess"),
		fmt.Sprintf("server: %s", certServer(node, serverAddr)),
		fmt.Sprintf("port: %d", node.Port),
		fmt.Sprintf("uuid: %s", nu.User.UUID),
		fmt.Sprintf("alterId: %d", node.AlterID),
		"cipher: auto",
		"udp: true",
	}

	// 网络类型
	if transport == "ws" {
		pairs = append(pairs, fmt.Sprintf("ws-path: %s", node.Path))
		if node.Host != "" {
			pairs = append(pairs, flowNestedMap("ws-opts", []string{flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", node.Host)})}))
		}
	} else if transport == "grpc" {
		pairs = append(pairs, fmt.Sprintf("grpc-service-name: %s", node.ServiceName))
	} else if transport == "httpupgrade" {
		host := node.HTTPUpHost
		if host == "" {
			host = node.Host
		}
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", host)}))
		}
		pairs = append(pairs, flowNestedMap("httpupgrade-opts", inner))
	} else if transport == "splithttp" {
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if node.Host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", node.Host)}))
		}
		pairs = append(pairs, flowNestedMap("splithttp-opts", inner))
	}

	// TLS 仅（VMess 不支持 REALITY）
	if node.StreamSecurity == "tls" {
		pairs = append(pairs, "tls: true")
		pairs = append(pairs, fmt.Sprintf("skip-cert-verify: %v", node.AllowInsecure))
		// TLS 节点的 server 已使用证书域名，无需输出 servername/sni 字段
		if node.Fingerprint != "" {
			pairs = append(pairs, fmt.Sprintf("client-fingerprint: %s", node.Fingerprint))
		}
	}

	return flowMap(pairs)
}

func buildVLESSConfig(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	transport := strings.ToLower(node.Transport)
	if transport == "" {
		transport = "tcp"
	}

	pairs := []string{
		fmt.Sprintf("name: \"%s\"", name),
		"type: vless",
		fmt.Sprintf("server: %s", certServer(node, serverAddr)),
		fmt.Sprintf("port: %d", node.Port),
		fmt.Sprintf("uuid: %s", nu.User.UUID),
		fmt.Sprintf("network: %s", transport),
		"udp: true",
	}

	flow := nu.Flow
	if flow == "" {
		flow = node.Flow
	}
	if flow != "" {
		pairs = append(pairs, fmt.Sprintf("flow: %s", flow))
	}

	// 传输层参数
	if transport == "ws" {
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if node.Host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", node.Host)}))
		}
		pairs = append(pairs, flowNestedMap("ws-opts", inner))
	} else if transport == "grpc" {
		pairs = append(pairs, flowNestedMap("grpc-opts", []string{fmt.Sprintf("grpc-service-name: %s", node.ServiceName)}))
	} else if transport == "httpupgrade" {
		host := node.HTTPUpHost
		if host == "" {
			host = node.Host
		}
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", host)}))
		}
		pairs = append(pairs, flowNestedMap("httpupgrade-opts", inner))
	} else if transport == "splithttp" {
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if node.Host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", node.Host)}))
		}
		pairs = append(pairs, flowNestedMap("splithttp-opts", inner))
	}

	// TLS / REALITY
	streamSecurity := strings.ToLower(node.StreamSecurity)
	if node.StreamSecurity == "tls" {
		pairs = append(pairs, "tls: true")
		pairs = append(pairs, fmt.Sprintf("skip-cert-verify: %v", node.AllowInsecure))
		// TLS 节点的 server 已使用证书域名，无需输出 servername/sni 字段
		if node.Fingerprint != "" {
			pairs = append(pairs, fmt.Sprintf("client-fingerprint: %s", node.Fingerprint))
		}
	} else if streamSecurity == "reality" {
		pairs = append(pairs, writeRealityPairs(node)...)
	}

	return flowMap(pairs)
}

func buildShadowsocksConfig(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	method := node.Method
	if method == "" {
		method = "aes-256-gcm"
	}

	pairs := []string{
		fmt.Sprintf("name: \"%s\"", name),
		"type: ss",
		fmt.Sprintf("server: %s", serverAddr),
		fmt.Sprintf("port: %d", node.Port),
		fmt.Sprintf("cipher: %s", method),
		fmt.Sprintf("password: %s", nu.User.UUID),
		"udp: true",
	}

	return flowMap(pairs)
}

func buildSS2022Config(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	method := node.Method
	if method == "" {
		method = "2022-blake3-aes-256-gcm"
	}
	// SS2022 服务端主密钥 server_key：由节点 ID 确定性派生（与 Xray 入站配置中的派生方式一致）
	serverKey := deriveSS2022ServerKey(node.ID)
	// SS2022 用户密钥：使用 SHA-256(UUID) 派生确定性密钥（与 Xray 入站配置中的派生方式一致）
	userKeyBytes := sha256.Sum256([]byte(nu.User.UUID))
	// SS2022 多用户模式客户端 password 格式：<server_key>:<user_psk>
	password := serverKey + ":" + base64.StdEncoding.EncodeToString(userKeyBytes[:])

	pairs := []string{
		fmt.Sprintf("name: \"%s\"", name),
		"type: ss",
		fmt.Sprintf("server: %s", serverAddr),
		fmt.Sprintf("port: %d", node.Port),
		fmt.Sprintf("cipher: %s", method),
		fmt.Sprintf("password: %s", password),
		"udp: true",
	}

	return flowMap(pairs)
}

func buildHysteriaConfig(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	hv := node.HysteriaVersion
	if hv <= 0 {
		hv = 2 // 默认 Hysteria 2
	}

	// Hysteria 基于 QUIC/TLS，证书通常签给域名。server 使用证书（certPath）解析出的域名，
	// 且不输出 sni 字段，客户端直接用 server 验证证书。
	server := certServer(node, serverAddr)

	if hv >= 2 {
		// Hysteria 2 配置
		pairs := []string{
			fmt.Sprintf("name: \"%s\"", name),
			"type: hysteria2",
			fmt.Sprintf("server: %s", server),
			fmt.Sprintf("port: %d", node.Port),
			fmt.Sprintf("password: %s", nu.User.UUID),
		}

		// TLS 参数（Hysteria 2 基于 QUIC，使用配置的 TLS 证书；
		// 是否跳过证书校验由节点 AllowInsecure 决定，正式证书建议关闭）
		pairs = append(pairs, fmt.Sprintf("skip-cert-verify: %v", node.AllowInsecure))

		return flowMap(pairs)
	}

	// Hysteria 1 配置
	pairs := []string{
		fmt.Sprintf("name: \"%s\"", name),
		"type: hysteria",
		fmt.Sprintf("server: %s", server),
		fmt.Sprintf("port: %d", node.Port),
		fmt.Sprintf("auth: %s", nu.User.UUID),
		"up: \"10 Mbps\"",
		"down: \"50 Mbps\"",
		"udp: true",
	}

	// TLS 参数（是否跳过证书校验由节点 AllowInsecure 决定）
	pairs = append(pairs, fmt.Sprintf("skip-cert-verify: %v", node.AllowInsecure))

	return flowMap(pairs)
}

func buildTrojanConfig(nu models.NodeUser, node models.Node, name string, serverAddr string) string {
	transport := strings.ToLower(node.Transport)
	if transport == "" {
		transport = "tcp"
	}

	pairs := []string{
		fmt.Sprintf("name: \"%s\"", name),
		"type: trojan",
		fmt.Sprintf("server: %s", certServer(node, serverAddr)),
		fmt.Sprintf("port: %d", node.Port),
		fmt.Sprintf("password: %s", nu.User.UUID),
		"udp: true",
	}

	// 传输层参数
	if transport == "ws" {
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if node.Host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", node.Host)}))
		}
		pairs = append(pairs, flowNestedMap("ws-opts", inner))
	} else if transport == "grpc" {
		pairs = append(pairs, flowNestedMap("grpc-opts", []string{fmt.Sprintf("grpc-service-name: %s", node.ServiceName)}))
	} else if transport == "httpupgrade" {
		host := node.HTTPUpHost
		if host == "" {
			host = node.Host
		}
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", host)}))
		}
		pairs = append(pairs, flowNestedMap("httpupgrade-opts", inner))
	} else if transport == "splithttp" {
		inner := []string{fmt.Sprintf("path: %s", node.Path)}
		if node.Host != "" {
			inner = append(inner, flowNestedMap("headers", []string{fmt.Sprintf("Host: %s", node.Host)}))
		}
		pairs = append(pairs, flowNestedMap("splithttp-opts", inner))
	}

	// TLS 仅（Trojan 不支持 REALITY）
	if node.StreamSecurity == "tls" {
		pairs = append(pairs, "tls: true")
		pairs = append(pairs, fmt.Sprintf("skip-cert-verify: %v", node.AllowInsecure))
		// TLS 节点的 server 已使用证书域名，无需输出 servername/sni 字段
		if node.Fingerprint != "" {
			pairs = append(pairs, fmt.Sprintf("client-fingerprint: %s", node.Fingerprint))
		}
	}

	return flowMap(pairs)
}

func generateSubscriptionToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return fmt.Sprintf("%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10])
}

// writeRealityPairs 生成 REALITY 配置的 key-value 对
func writeRealityPairs(node models.Node) []string {
	pairs := []string{"tls: true"}

	if node.RealityServerNames != "" {
		names := strings.Split(node.RealityServerNames, ",")
		serverName := strings.TrimSpace(names[0])
		if serverName != "" {
			pairs = append(pairs, fmt.Sprintf("servername: %s", serverName))
		}
	}

	if node.RealityPublicKey != "" || node.RealityShortID != "" {
		inner := []string{}
		if node.RealityPublicKey != "" {
			inner = append(inner, fmt.Sprintf("public-key: %s", node.RealityPublicKey))
		}
		shortID := node.RealityShortID
		if idx := strings.Index(shortID, ","); idx != -1 {
			shortID = strings.TrimSpace(shortID[:idx])
		}
		if shortID != "" {
			inner = append(inner, fmt.Sprintf("short-id: %s", shortID))
		}
		pairs = append(pairs, flowNestedMap("reality-opts", inner))
	}

	if node.Fingerprint != "" {
		pairs = append(pairs, fmt.Sprintf("client-fingerprint: %s", node.Fingerprint))
	}

	return pairs
}

// addDialerProxy 在流式映射末尾添加 dialer-proxy 字段
func addDialerProxy(config, proxyName string) string {
	// config 格式: "  - {...}"
	// 在闭合 } 前插入 dialer-proxy
	idx := strings.LastIndex(config, "}")
	if idx == -1 {
		return config
	}
	return config[:idx] + fmt.Sprintf(", dialer-proxy: \"%s\"", proxyName) + config[idx:]
}

// publicIPCache 缓存获取到的公网 IP，避免每次生成订阅都请求外部接口
var publicIPCache struct {
	sync.Once
	ip string
}

// isLoopback 判断地址是否为回环地址
func isLoopback(addr string) bool {
	addr = strings.TrimSpace(addr)
	if addr == "127.0.0.1" || addr == "::1" || addr == "localhost" {
		return true
	}
	ip := net.ParseIP(addr)
	if ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// resolveToLocalhost 当地址是回环地址时，自动获取本机公网 IP 替代
func resolveToLocalhost(addr string) string {
	if !isLoopback(addr) {
		return addr
	}

	// 只请求一次，缓存结果
	publicIPCache.Do(func() {
		publicIPCache.ip = fetchPublicIP()
	})

	if publicIPCache.ip != "" {
		return publicIPCache.ip
	}
	return addr
}

// fetchPublicIP 通过外部 API 获取本机公网 IP
func fetchPublicIP() string {
	services := []string{
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
		"https://icanhazip.com",
	}

	client := &http.Client{Timeout: 5 * time.Second}
	for _, url := range services {
		resp, err := client.Get(url)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		ip := strings.TrimSpace(string(body))
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	return ""
}