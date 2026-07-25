package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// inboundUserMap 持久化内存状态：tag -> userUUID 集合
// 作为权威来源，避免每次重新查询 Xray 导致的状态不一致（如 Hysteria 用户提取不稳定）
var (
	inboundUserMap   = make(map[string]map[string]bool)
	inboundUserMapMu sync.Mutex
)

// XrayAPIService Xray gRPC API服务管理器
type XrayAPIService struct{}

func NewXrayAPIService() *XrayAPIService {
	return &XrayAPIService{}
}

// ==================== API路由处理器 ====================

// ListServices 列出所有Xray gRPC API服务
func (s *XrayAPIService) ListServices(c *gin.Context) {
	db := database.GetDB()
	var services []models.Server

	db.Preload("Nodes").Find(&services)
	c.JSON(200, services)
}

// CreateService 创建Xray gRPC API服务
func (s *XrayAPIService) CreateService(c *gin.Context) {
	var server models.Server
	if err := c.ShouldBindJSON(&server); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()
	if err := db.Create(&server).Error; err != nil {
		c.JSON(500, gin.H{"error": err.Error()})
		return
	}

	c.JSON(201, server)
}

// GetService 获取Xray gRPC API服务详情
func (s *XrayAPIService) GetService(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	db.Preload("Nodes").First(&server, id)

	if server.ID == 0 {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	c.JSON(200, server)
}

// UpdateService 更新Xray gRPC API服务
func (s *XrayAPIService) UpdateService(c *gin.Context) {
	id := c.Param("id")
	var req models.Server
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()

	// 读取旧配置，判断连接信息是否变更
	var oldServer models.Server
	db.First(&oldServer, id)
	if oldServer.Host != req.Host || oldServer.XrayAPIPort != req.XrayAPIPort {
		RemoveClient(oldServer.Host, oldServer.XrayAPIPort)
	}

	db.Model(&models.Server{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name":          req.Name,
		"host":          req.Host,
		"xray_api_port": req.XrayAPIPort,
		"xray_api_key":  req.XrayAPIKey,
		"description":   req.Description,
	})

	// 同步刷新流量流式连接
	if idUint, err := strconv.ParseUint(id, 10, 64); err == nil {
		if req.IsEnabled {
			go ReconnectServer(uint(idUint))  // 异步重连，不阻塞API响应
		} else {
			RemoveServer(uint(idUint))
		}
	}

	c.JSON(200, gin.H{"message": "Service updated successfully"})
}

// DeleteService 删除Xray gRPC API服务
func (s *XrayAPIService) DeleteService(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	// 提前读取服务器信息，用于清理连接池和流量流式连接
	var server models.Server
	db.First(&server, id)
	if server.ID != 0 {
		RemoveClient(server.Host, server.XrayAPIPort)
		RemoveServer(server.ID)
	}

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("server_id = ?", id).Delete(&models.Node{})
		tx.Delete(&models.Server{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "Service deleted successfully"})
}

// TestServiceConnection 测试Xray gRPC API服务连接 — 返回详细结果（含延迟）
func (s *XrayAPIService) TestServiceConnection(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	db.First(&server, id)

	if server.ID == 0 {
		c.JSON(404, gin.H{"error": "Service not found", "success": false})
		return
	}

	// 从连接池获取 Xray gRPC 客户端
	cfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)
	client, err := GetClient(cfg)
	if err != nil {
		c.JSON(500, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Failed to get API client: %v", err),
		})
		return
	}

	// 使用详细测试方法（含延迟测量）
	result, err := client.TestConnectionDetail()
	if err != nil {
		c.JSON(500, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Failed to connect to Xray gRPC: %v. Make sure Xray is running on this server with gRPC API enabled on port %d.", err, server.XrayAPIPort),
		})
		return
	}

	// 更新服务器在线状态
	db.Model(&server).Update("is_online", true)

	// 从 DB 加载节点数据，补充 sniffing 等 protobuf 不包含的信息
	enrichInboundsWithNodeData(db, server.ID, result.Inbounds)
	enrichInboundsWithNodeData(db, server.ID, result.NodeInbounds)

	// 构建入站 tag 列表
	inboundTags := make([]string, len(result.Inbounds))
	for j, ib := range result.Inbounds {
		inboundTags[j] = ib.Tag
	}

	c.JSON(200, gin.H{
		"success":      true,
		"message":      fmt.Sprintf("Xray gRPC API connection successful, found %d inbound(s) and %d node(s)", len(result.Inbounds), len(result.NodeInbounds)),
		"latencyMs":    result.LatencyMs,
		"timestamp":    result.Timestamp,
		"totalUsers":   result.TotalUsers,
		"inbounds":     result.Inbounds,
		"nodeInbounds": result.NodeInbounds,
		"inbound_tags": inboundTags,
		"users":        result.Users,
		"server":       server,
	})
}

// enrichInboundsWithNodeData 从 DB 节点数据补充 sniffing 等 Xray gRPC API 不返回的信息
func enrichInboundsWithNodeData(db *gorm.DB, serverID uint, inbounds []*InboundDetail) {
	var nodes []models.Node
	db.Where("server_id = ? AND enable = ?", serverID, true).Find(&nodes)

	tagToNode := make(map[string]models.Node)
	for _, n := range nodes {
		tag := nodeToInboundTag(n)
		tagToNode[tag] = n
	}

	for _, ib := range inbounds {
		node, ok := tagToNode[ib.Tag]
		if ok {
			// 补充 sniffing 信息（Xray gRPC API 不返回）—— 优先使用 DB 中节点的数据
			ib.Sniffing = &SniffingConfig{
				Enabled:   true,
				RouteOnly: node.SniffingRouteOnly,
			}
			if node.SniffingDestOverride != "" {
				ib.Sniffing.DestOverride = splitAndTrim(node.SniffingDestOverride)
			} else {
				ib.Sniffing.DestOverride = []string{"http", "tls"}
			}
		} else if ib.Sniffing == nil {
			// DB 中未匹配到节点（可能未启用或未关联），设置默认 sniffing
			ib.Sniffing = &SniffingConfig{
				Enabled:      true,
				RouteOnly:    true,
				DestOverride: []string{"http", "tls"},
			}
		}
	}
}

// SyncServiceToXray 将配置同步到Xray gRPC API服务（API 路由处理器）
func (s *XrayAPIService) SyncServiceToXray(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	if !server.IsEnabled {
		c.JSON(400, gin.H{"error": "Service is disabled"})
		return
	}

	// 从连接池获取 Xray gRPC 客户端
	apiCfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)
	client, err := GetClient(apiCfg)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to get API client: %v", err)})
		return
	}

	// 验证连接
	if err := client.TestConnection(); err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to connect to Xray gRPC: %v", err)})
		return
	}

	// 同步所有启用节点
	var nodes []models.Node
	db.Where("server_id = ? AND enable = ?", id, true).Find(&nodes)

	totalAdded, totalRemoved := s.syncAllNodesToXray(client, db, nodes)

	// 更新服务器状态
	db.Model(&server).Updates(map[string]interface{}{
		"is_online": true,
	})

	c.JSON(200, gin.H{
		"message":      "Configuration synced successfully",
		"service_id":   id,
		"nodes_synced": len(nodes),
		"users_added":  totalAdded,
		"users_removed": totalRemoved,
	})
}

// syncAllNodesToXray 同步所有指定节点到 Xray（入站 + 用户）
func (s *XrayAPIService) syncAllNodesToXray(client *XrayAPIClient, db *gorm.DB, nodes []models.Node) (int, int) {
	totalAdded := 0
	totalRemoved := 0

	inboundUserMapMu.Lock()
	defer inboundUserMapMu.Unlock()

	// 获取 Xray 上已有的入站列表
	existingInbounds, err := client.ListInbounds()
	if err != nil {
		log.Printf("[Sync] Failed to list inbounds: %v", err)
		existingInbounds = []string{}
	}
	existingTagSet := make(map[string]bool)
	for _, tag := range existingInbounds {
		existingTagSet[tag] = true
	}

	// 首次初始化：从 Xray 查询入站详情，填充持久化 inboundUserMap 中尚未记录的入站
	// 后续同步直接复用内存中的权威状态，避免 ListInboundsDetail 用户提取不稳定导致的重复添加
	if len(inboundUserMap) == 0 {
		inboundDetails, _ := client.ListInboundsDetail()
		for _, ib := range inboundDetails {
			if _, exists := inboundUserMap[ib.Tag]; !exists {
				users := make(map[string]bool)
				if ib.Settings != nil {
					for _, c := range ib.Settings.Clients {
						users[c.UserUUID] = true
					}
					for _, c := range ib.Settings.Users {
						users[c.UserUUID] = true
					}
				}
				inboundUserMap[ib.Tag] = users
			}
		}
	}

	// 构建 DB 中启用节点的 tag 集合
	dbTagSet := make(map[string]bool)
	dbTagsToNodes := make(map[string]models.Node)

	for _, node := range nodes {
		inboundTag := nodeToInboundTag(node)
		dbTagSet[inboundTag] = true
		dbTagsToNodes[inboundTag] = node

		isSS2022 := node.Protocol == "shadowsocks2022"

		// 加载启用用户
		var enabledUsers []models.NodeUser
		db.Where("node_id = ? AND enable = ?", node.ID, true).Preload("User").Find(&enabledUsers)

		// 构建 userID -> userUUID 映射（从 User 表获取 UUID）
		userUUIDMap := make(map[uint]string)
		for _, u := range enabledUsers {
			if u.User.UUID != "" {
				userUUIDMap[u.UserID] = u.User.UUID
			}
		}

		// 构建 DB 中已启用用户的 UUID 集合（Xray 以 UUID 作为唯一标识，避免同邮箱用户冲突）
		dbUUIDSet := make(map[string]bool)
		var ss2022Users []NodeUserInfo
		for _, u := range enabledUsers {
			userUUID, ok := userUUIDMap[u.UserID]
			if !ok {
				continue
			}
			dbUUIDSet[userUUID] = true
			if isSS2022 {
				userFlow := u.Flow
				if userFlow == "" {
					userFlow = node.Flow
				}
				ss2022Users = append(ss2022Users, NodeUserInfo{
					UserUUID:  userUUID,
					ID:        userUUID,
					Flow:      userFlow,
					Protocol:  node.Protocol,
					Method:    node.Method,
					UserLevel: node.UserLevel,
				})
			}
		}

		if isSS2022 {
			// SS2022: 入站创建时必须包含用户（MultiUserServerConfig），不支持 AlterInbound 动态添加/删除
			inboundInfo := nodeToInboundInfo(node)
			inboundInfo.Users = ss2022Users

			if existingTagSet[inboundTag] {
				// 入站已存在，需要重建以更新用户列表
				_ = client.RemoveInbound(inboundTag)
				delete(inboundUserMap, inboundTag)
			}

			if err := client.AddInbound(inboundInfo); err != nil {
				log.Printf("[Sync] Failed to create inbound %s: %v", inboundTag, err)
				continue
			}
			existingTagSet[inboundTag] = true
			inboundUserMap[inboundTag] = dbUUIDSet
			log.Printf("[Sync] SS2022 inbound %s created with %d users for node %s", inboundTag, len(ss2022Users), node.Name)
		} else {
			// 非 SS2022: 原有逻辑 — 创建空入站，通过 AlterInbound 管理用户
			// 如果入站不存在，创建它
			if !existingTagSet[inboundTag] {
				inboundInfo := nodeToInboundInfo(node)
				if err := client.AddInbound(inboundInfo); err != nil {
					log.Printf("[Sync] Failed to create inbound %s: %v", inboundTag, err)
					continue
				}
				existingTagSet[inboundTag] = true
				inboundUserMap[inboundTag] = make(map[string]bool)
				log.Printf("[Sync] Created inbound %s for node %s", inboundTag, node.Name)
			}

			xrayUsers := inboundUserMap[inboundTag]

			// 添加新用户（使用 UUID 作为 Xray Email 字段，保证唯一性）
			for _, u := range enabledUsers {
				userUUID, ok := userUUIDMap[u.UserID]
				if !ok {
					continue // 用户 UUID 为空，跳过
				}
				if !xrayUsers[userUUID] {
					// 优先使用 NodeUser.Flow，若为空则回退到 Node.Flow
					userFlow := u.Flow
					if userFlow == "" {
						userFlow = node.Flow
					}
					info := NodeUserInfo{
						UserUUID:  userUUID,
						ID:        userUUID,
						Flow:      userFlow,
						Protocol:  node.Protocol,
						Method:    node.Method,
						UserLevel: node.UserLevel,
					}
					if err := client.AlterInboundAddUser(inboundTag, info); err != nil {
						log.Printf("[Sync] Failed to add user %s (%s) to %s: %v", u.User.UUID, userUUID, inboundTag, err)
					} else {
						totalAdded++
						xrayUsers[userUUID] = true
					}
				}
			}

			// 删除多余用户（仅从当前入站移除）
			for uuid := range xrayUsers {
				if !dbUUIDSet[uuid] {
					if err := client.AlterInboundRemoveUser(inboundTag, uuid); err != nil {
						log.Printf("[Sync] Failed to remove user %s from %s: %v", uuid, inboundTag, err)
					} else {
						totalRemoved++
						delete(xrayUsers, uuid)
					}
				}
			}

			inboundUserMap[inboundTag] = xrayUsers
			log.Printf("[Sync] Node %s (tag=%s): inbound OK, +%d users this node", node.Name, inboundTag, len(enabledUsers))
		}
	}

	// 删除 Xray 上存在但 DB 中不存在的入站（跳过系统入站如 api）
	for tag := range existingTagSet {
		if !dbTagSet[tag] {
			// 跳过 Xray 系统入站（gRPC API 等），不应被删除
			if isSystemInbound(tag) {
				log.Printf("[Sync] Skipping system inbound %s", tag)
				continue
			}
			if err := client.RemoveInbound(tag); err != nil {
				log.Printf("[Sync] Failed to remove stale inbound %s: %v", tag, err)
			} else {
				delete(inboundUserMap, tag) // 同步清理持久化状态
				log.Printf("[Sync] Removed stale inbound %s", tag)
			}
		}
	}

	return totalAdded, totalRemoved
}

// nodeToInboundTag 获取节点的入站 tag
func nodeToInboundTag(node models.Node) string {
	if node.Name != "" {
		return node.Name
	}
	return fmt.Sprintf("node-%d", node.ID)
}

// isSystemInbound 判断是否为 Xray 系统入站（如 gRPC API 服务）
func isSystemInbound(tag string) bool {
	return tag == "api" || tag == "dns" || tag == "default_outbound" || tag == "block" || tag == "block-inbound"
}

// isDeadlineExceeded 判断错误是否为 gRPC 超时
func isDeadlineExceeded(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "DeadlineExceeded")
}

// executeWithRetry 执行 Xray gRPC 操作，若超时则自动重建连接并重试一次
// 适用于所有可能因长连接损坏而失败的 gRPC 操作
func (s *XrayAPIService) executeWithRetry(db *gorm.DB, server *models.Server, label string, action func(*XrayAPIClient) error) error {
	client, err := s.getXrayClient(db, server.ID)
	if err != nil {
		log.Printf("[%s] Failed to get Xray client: %v", label, err)
		return err
	}
	defer client.Close()

	if err := action(client); err != nil && isDeadlineExceeded(err) {
		log.Printf("[%s] Operation failed with deadline exceeded: %v — 尝试重建连接并重试", label, err)
		ResetClient(server.Host, server.XrayAPIPort)

		// 重新获取客户端并重试
		newClient, err2 := s.getXrayClient(db, server.ID)
		if err2 != nil {
			log.Printf("[%s] Failed to get Xray client after reset: %v", label, err2)
			return fmt.Errorf("%w (reconnect failed: %v)", err, err2)
		}
		defer newClient.Close()

		if err2 := action(newClient); err2 != nil {
			return err2
		}
		log.Printf("[%s] Operation succeeded after retry", label)
	} else if err != nil {
		return err
	}
	return nil
}

// nodeToInboundInfo 将 Node 模型转换为 NodeInboundInfo
func nodeToInboundInfo(node models.Node) NodeInboundInfo {
	return NodeInboundInfo{
		Tag:                nodeToInboundTag(node),
		Name:               node.Name,
		Protocol:           node.Protocol,
		Address:            node.Address,
		Listen:             node.Listen,
		Port:               node.Port,
		Transport:          node.Transport,
		Path:               node.Path,
		Host:               node.Host,
		SNI:                node.SNI,
		StreamSecurity:     node.StreamSecurity,
		Fingerprint:        node.Fingerprint,
		ALPN:               node.ALPN,
					AllowInsecure:      node.AllowInsecure,
			TLSCert:            readFileContent(node.CertPath),
			TLSKey:             readFileContent(node.KeyPath),
		RealityDest:        node.RealityDest,
		RealityXver:        node.RealityXver,
		RealityShortID:     node.RealityShortID,
		RealitySpiderX:     node.RealitySpiderX,
		RealityPrivateKey:  node.RealityPrivateKey,
		RealityPublicKey:   node.RealityPublicKey,
		RealityServerNames: node.RealityServerNames,
		SniffingEnabled:    node.SniffingEnabled,
		SniffingDestOverride: node.SniffingDestOverride,
		SniffingRouteOnly:  node.SniffingRouteOnly,
		ServiceName:        node.ServiceName,
		HeaderType:         node.HeaderType,
		GrpcMultiMode:      node.GrpcMultiMode,
		HTTPUpHost:         node.HTTPUpHost,
		HTTPUpPath:         node.HTTPUpPath,
		WsHeartbeatPeriod:  node.WsHeartbeatPeriod,
		KcpMtu:             node.KcpMtu,
		KcpTti:             node.KcpTti,
		KcpUplinkCapacity:  node.KcpUplinkCapacity,
		KcpDownlinkCapacity: node.KcpDownlinkCapacity,
		HysteriaUdpIdleTimeout: node.HysteriaUdpIdleTimeout,
		HysteriaVersion:        node.HysteriaVersion,
		SplitHTTPMode:      node.SplitHTTPMode,
		SplitHTTPHeaders:   node.SplitHTTPHeaders,
		Method:             node.Method,
		NodeID:             node.ID,
		UserLevel:          node.UserLevel,
	}
}

// loadNodeUsers 加载节点的启用用户，返回 []NodeUserInfo
func loadNodeUsers(db *gorm.DB, node models.Node) []NodeUserInfo {
	var enabledUsers []models.NodeUser
	db.Where("node_id = ? AND enable = ?", node.ID, true).Preload("User").Find(&enabledUsers)

	var users []NodeUserInfo
	userUUIDMap := make(map[uint]string)
	for _, u := range enabledUsers {
		if u.User.UUID != "" {
			userUUIDMap[u.UserID] = u.User.UUID
		}
	}
	for _, u := range enabledUsers {
		userUUID, ok := userUUIDMap[u.UserID]
		if !ok {
			continue
		}
		userFlow := u.Flow
		if userFlow == "" {
			userFlow = node.Flow
		}
		users = append(users, NodeUserInfo{
			UserUUID:  userUUID,
			ID:        userUUID,
			Flow:      userFlow,
			Protocol:  node.Protocol,
			Method:    node.Method,
			UserLevel: node.UserLevel,
		})
	}
	return users
}

// AddNodeToXray 在 Xray 上创建节点入站并同步用户（供 NodeService.CreateNode 调用）
func (s *XrayAPIService) AddNodeToXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, node.ServerID).Error; err != nil {
		log.Printf("[AddNode] Server %d not found for node %s: %v", node.ServerID, node.Name, err)
		return
	}

	inboundTag := nodeToInboundTag(*node)
	inboundInfo := nodeToInboundInfo(*node)

	// SS2022: 入站创建时必须包含用户（MultiUserServerConfig），不支持 AlterInbound 动态添加
	if node.Protocol == "shadowsocks2022" {
		inboundInfo.Users = loadNodeUsers(db, *node)
	}

	err := s.executeWithRetry(db, &server, fmt.Sprintf("[AddNode] Node %s", node.Name), func(client *XrayAPIClient) error {
		if err := client.AddInbound(inboundInfo); err != nil {
			log.Printf("[AddNode] Failed to create inbound %s for node %s: %v", inboundTag, node.Name, err)
			return err
		}
		// SS2022 入站已包含用户，无需再同步
		if node.Protocol != "shadowsocks2022" {
			s.syncNodeUsers(client, *node, true) // 刚创建的空入站，无现有用户
		}
		return nil
	})
	if err != nil {
		log.Printf("[AddNode] Failed to add node %s to Xray: %v", node.Name, err)
	}
}

// RemoveNodeFromXray 从 Xray 移除节点入站（供 NodeService.DeleteNode 调用）
func (s *XrayAPIService) RemoveNodeFromXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, node.ServerID).Error; err != nil {
		log.Printf("[RemoveNode] Server %d not found for node %s: %v", node.ServerID, node.Name, err)
		return
	}

	inboundTag := nodeToInboundTag(*node)

	err := s.executeWithRetry(db, &server, fmt.Sprintf("[RemoveNode] Node %s", node.Name), func(client *XrayAPIClient) error {
		return client.RemoveInbound(inboundTag)
	})
	if err != nil {
		log.Printf("[RemoveNode] Failed to remove inbound %s: %v", inboundTag, err)
	} else {
		inboundUserMapMu.Lock()
		delete(inboundUserMap, inboundTag)
		inboundUserMapMu.Unlock()
	}
}

// UpdateNodeInXray 更新节点（重建入站 + 同步用户）
func (s *XrayAPIService) UpdateNodeInXray(node *models.Node) {
	if node.ServerID == 0 {
		log.Printf("[UpdateNode] Node %s (id=%d): ServerID is 0, skipping Xray sync", node.Name, node.ID)
		return
	}
	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, node.ServerID).Error; err != nil {
		log.Printf("[UpdateNode] Node %s (id=%d): Server %d not found: %v", node.Name, node.ID, node.ServerID, err)
		return
	}

	inboundTag := nodeToInboundTag(*node)
	inboundInfo := nodeToInboundInfo(*node)

	// SS2022: 入站创建时必须包含用户（MultiUserServerConfig），不支持 AlterInbound 动态添加
	if node.Protocol == "shadowsocks2022" {
		inboundInfo.Users = loadNodeUsers(db, *node)
	}

	label := fmt.Sprintf("[UpdateNode] Node %s", node.Name)

	err := s.executeWithRetry(db, &server, label, func(client *XrayAPIClient) error {
		// 先删除旧入站（如果不存在也不报错）
		_ = client.RemoveInbound(inboundTag)
		// 创建新的入站
		if err := client.AddInbound(inboundInfo); err != nil {
			log.Printf("[UpdateNode] Node %s (id=%d): Failed to create inbound %s: %v", node.Name, node.ID, inboundTag, err)
			return err
		}
		log.Printf("[UpdateNode] Node %s (id=%d): Inbound %s created successfully in Xray", node.Name, node.ID, inboundTag)
		// SS2022 入站已包含用户，无需再同步
		if node.Protocol != "shadowsocks2022" {
			s.syncNodeUsers(client, *node, true) // 刚创建的空入站，无现有用户
		}
		return nil
	})
	if err != nil {
		log.Printf("[UpdateNode] Node %s (id=%d): Failed to update node in Xray: %v", node.Name, node.ID, err)
	}
}

// ToggleNodeInXray 切换节点启用状态
func (s *XrayAPIService) ToggleNodeInXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, node.ServerID).Error; err != nil {
		log.Printf("[ToggleNode] Server %d not found for node %s: %v", node.ServerID, node.Name, err)
		return
	}

	inboundTag := nodeToInboundTag(*node)

	if node.Enable {
		// 启用：创建入站 + 同步用户
		inboundInfo := nodeToInboundInfo(*node)
		// SS2022: 入站创建时必须包含用户（MultiUserServerConfig），不支持 AlterInbound 动态添加
		if node.Protocol == "shadowsocks2022" {
			inboundInfo.Users = loadNodeUsers(db, *node)
		}
		err := s.executeWithRetry(db, &server, fmt.Sprintf("[ToggleNode] Node %s (enable)", node.Name), func(client *XrayAPIClient) error {
			if err := client.AddInbound(inboundInfo); err != nil {
				log.Printf("[ToggleNode] Failed to create inbound %s: %v", inboundTag, err)
				return err
			}
			// SS2022 入站已包含用户，无需再同步
			if node.Protocol != "shadowsocks2022" {
				s.syncNodeUsers(client, *node, true) // 刚创建的空入站，无现有用户
			}
			return nil
		})
		if err != nil {
			log.Printf("[ToggleNode] Failed to enable node %s: %v", node.Name, err)
		}
	} else {
		// 禁用：移除入站
		err := s.executeWithRetry(db, &server, fmt.Sprintf("[ToggleNode] Node %s (disable)", node.Name), func(client *XrayAPIClient) error {
			return client.RemoveInbound(inboundTag)
		})
		if err != nil {
			log.Printf("[ToggleNode] Failed to disable node %s: %v", node.Name, err)
		} else {
			inboundUserMapMu.Lock()
			delete(inboundUserMap, inboundTag)
			inboundUserMapMu.Unlock()
		}
	}
}

// syncNodeUsers 同步单个节点的用户到 Xray（需要已有 XrayAPIClient）
// inboundIsEmpty: true = 入站刚创建/重建，清空内存中的用户状态；false = 保留现有状态
func (s *XrayAPIService) syncNodeUsers(client *XrayAPIClient, node models.Node, inboundIsEmpty bool) {
	inboundTag := nodeToInboundTag(node)

	// SS2022: 不支持 AlterInbound 动态添加/删除用户，需要重建入站来同步用户列表
	if node.Protocol == "shadowsocks2022" {
		s.syncSS2022NodeUsers(client, node)
		return
	}

	var enabledUsers []models.NodeUser
	database.GetDB().Where("node_id = ? AND enable = ?", node.ID, true).Preload("User").Find(&enabledUsers)

	if len(enabledUsers) == 0 {
		return
	}

	// 构建 userID -> userUUID 映射（从 User 表获取 UUID）
	userUUIDMap := make(map[uint]string)
	for _, u := range enabledUsers {
		if u.User.UUID != "" {
			userUUIDMap[u.UserID] = u.User.UUID
		}
	}

	inboundUserMapMu.Lock()
	if inboundIsEmpty {
		inboundUserMap[inboundTag] = make(map[string]bool)
	} else if inboundUserMap[inboundTag] == nil {
		inboundUserMap[inboundTag] = make(map[string]bool)
	}
	// 复制当前状态到本地集合，避免在网络操作期间持有锁
	existingSet := make(map[string]bool, len(inboundUserMap[inboundTag]))
	for k, v := range inboundUserMap[inboundTag] {
		existingSet[k] = v
	}
	inboundUserMapMu.Unlock()

	added := 0
	for _, u := range enabledUsers {
		userUUID, ok := userUUIDMap[u.UserID]
		if !ok {
			continue // 用户 UUID 为空，跳过
		}
		if !existingSet[userUUID] {
			userFlow := u.Flow
			if userFlow == "" {
				userFlow = node.Flow
			}
			info := NodeUserInfo{
				UserUUID:  userUUID,
				ID:        userUUID,
				Flow:      userFlow,
				Protocol:  node.Protocol,
				Method:    node.Method,
				UserLevel: node.UserLevel,
			}
			if err := client.AlterInboundAddUser(inboundTag, info); err != nil {
				log.Printf("[SyncUsers] Failed to add %s (%s) to %s: %v", u.User.UUID, userUUID, inboundTag, err)
			} else {
				added++
				existingSet[userUUID] = true // 更新本地集合
			}
		}
	}
	// 批量写回持久化状态
	inboundUserMapMu.Lock()
	inboundUserMap[inboundTag] = existingSet
	inboundUserMapMu.Unlock()
	log.Printf("[SyncUsers] Node %s: +%d users synced", node.Name, added)
}

// syncSS2022NodeUsers 同步 SS2022 节点用户 — 通过重建入站实现（SS2022 不支持 AlterInbound 动态添加/删除）
func (s *XrayAPIService) syncSS2022NodeUsers(client *XrayAPIClient, node models.Node) {
	inboundTag := nodeToInboundTag(node)

	// 加载当前启用的用户
	ss2022Users := loadNodeUsers(database.GetDB(), node)

	// 重建入站以包含最新的用户列表
	inboundInfo := nodeToInboundInfo(node)
	inboundInfo.Users = ss2022Users

	// 先删除旧入站再创建新的（入站不存在时 Remove 会返回错误但不影响后续操作）
	_ = client.RemoveInbound(inboundTag)
	if err := client.AddInbound(inboundInfo); err != nil {
		log.Printf("[SyncSS2022] Failed to rebuild inbound %s for node %s: %v", inboundTag, node.Name, err)
		return
	}
	// 更新持久化用户状态
	userSet := make(map[string]bool)
	for _, u := range ss2022Users {
		userSet[u.UserUUID] = true
	}
	inboundUserMapMu.Lock()
	inboundUserMap[inboundTag] = userSet
	inboundUserMapMu.Unlock()
	log.Printf("[SyncSS2022] Node %s (tag=%s): inbound rebuilt with %d users", node.Name, inboundTag, len(ss2022Users))
}

// SyncNodeUsersByID 根据节点 ID 同步该节点的用户到 Xray（公共方法，自动创建连接）
func (s *XrayAPIService) SyncNodeUsersByID(nodeID uint) error {
	db := database.GetDB()

	var node models.Node
	if err := db.First(&node, nodeID).Error; err != nil {
		log.Printf("[SyncNodeUsers] Node %d not found", nodeID)
		return fmt.Errorf("node %d not found", nodeID)
	}
	if !node.Enable {
		log.Printf("[SyncNodeUsers] Node %d is not enabled, skipping sync", nodeID)
		return fmt.Errorf("node %d is not enabled", nodeID)
	}
	if node.ServerID == 0 {
		log.Printf("[SyncNodeUsers] Node %d has no server, skipping sync", nodeID)
		return fmt.Errorf("node %d has no server", nodeID)
	}

	client, err := s.getXrayClient(db, node.ServerID)
	if err != nil {
		log.Printf("[SyncNodeUsers] Failed to connect to Xray: %v", err)
		return fmt.Errorf("failed to connect to Xray: %w", err)
	}
	defer client.Close()

	s.syncNodeUsers(client, node, false) // 入站已存在，需查询现有用户做去重
	log.Printf("[SyncNodeUsers] Node %d synced successfully", nodeID)
	return nil
}

// getXrayClient 从连接池获取 Xray API 客户端（内部工具方法）
func (s *XrayAPIService) getXrayClient(db *gorm.DB, serverID uint) (*XrayAPIClient, error) {
	var server models.Server
	if err := db.First(&server, serverID).Error; err != nil {
		return nil, fmt.Errorf("server %d not found: %v", serverID, err)
	}
	if !server.IsEnabled {
		return nil, fmt.Errorf("server %d is disabled", serverID)
	}

	cfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)
	client, err := GetClient(cfg)
	if err != nil {
		return nil, err
	}

	return client, nil
}

// SyncNodeToXray 同步单个节点到 Xray（向后兼容，供 NodeService 调用）
func (s *XrayAPIService) SyncNodeToXray(node *models.Node) {
	s.UpdateNodeInXray(node)
}

// GetServiceTraffic 获取服务流量统计
func (s *XrayAPIService) GetServiceTraffic(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	apiCfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)
	client, err := GetClient(apiCfg)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to get API client: %v", err)})
		return
	}

	// 获取该服务的所有节点用户的 UUID（Xray 以 UUID 作为 user identifier）
	var nodes []models.Node
	db.Where("server_id = ?", id).Find(&nodes)

	uuidSet := make(map[string]bool)
	for _, node := range nodes {
		var nodeUsers []models.NodeUser
		db.Select("uuid").Where("node_id = ?", node.ID).Find(&nodeUsers)
		for _, nu := range nodeUsers {
			if nu.UUID != "" {
				uuidSet[nu.UUID] = true
			}
		}
	}

	var uuids []string
	for uuid := range uuidSet {
		uuids = append(uuids, uuid)
	}

	if len(uuids) == 0 {
		c.JSON(200, gin.H{"traffic": []interface{}{}})
		return
	}

	// 获取所有用户流量（Xray API 返回的是全部用户，无需传入 UUID 列表）
	traffic, err := client.GetAllUserTraffic(false)
	if err != nil {
		c.JSON(200, gin.H{
			"traffic": []interface{}{},
			"server":  server,
			"note":    fmt.Sprintf("Could not fetch traffic from Xray API: %v", err),
		})
		return
	}

	c.JSON(200, gin.H{
		"traffic": traffic,
		"server":  server,
	})
}

// ResetServiceTraffic 重置服务流量统计
func (s *XrayAPIService) ResetServiceTraffic(c *gin.Context) {
	id := c.Param("id")
	uuid := c.Query("uuid") // 用户 UUID，对应 Xray User.Email

	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	apiCfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)
	client, err := GetClient(apiCfg)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to get API client: %v", err)})
		return
	}

	// Xray Stats API 不支持按单个用户重置统计，统一重置所有统计以保持数据一致
	if err := client.ResetAllTraffic(); err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to reset traffic: %v", err)})
		return
	}

	var nodes []models.Node
	db.Where("server_id = ?", id).Find(&nodes)

	for _, node := range nodes {
		db.Model(&models.NodeUser{}).Where("node_id = ?", node.ID).Updates(map[string]interface{}{
			"dl": 0,
			"ul": 0,
		})
	}

	if uuid != "" {
		c.JSON(200, gin.H{"message": fmt.Sprintf("Traffic reset for user: %s (Xray 不支持按用户重置，已重置所有用户流量)", uuid)})
	} else {
		c.JSON(200, gin.H{"message": "All traffic reset successfully"})
	}
}

// readFileContent 读取文件内容并返回字符串（用于读取 TLS 证书/私钥）
func readFileContent(path string) string {
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("[readFileContent] 读取文件失败 %s: %v", path, err)
		return ""
	}
	return string(data)
}
