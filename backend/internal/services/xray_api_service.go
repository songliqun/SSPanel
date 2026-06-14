package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"fmt"
	"log"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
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
	db.Model(&models.Server{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name":          req.Name,
		"host":          req.Host,
		"xray_api_port": req.XrayAPIPort,
		"xray_api_key":  req.XrayAPIKey,
		"description":   req.Description,
	})

	c.JSON(200, gin.H{"message": "Service updated successfully"})
}

// DeleteService 删除Xray gRPC API服务
func (s *XrayAPIService) DeleteService(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("server_id = ?", id).Delete(&models.Node{})
		tx.Delete(&models.Server{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "Service deleted successfully"})
}

// TestServiceConnection 测试Xray gRPC API服务连接 — 通过 ListInbounds 验证
func (s *XrayAPIService) TestServiceConnection(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	db.First(&server, id)

	if server.ID == 0 {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	log.Printf("[TestService] Testing Xray gRPC API: %s (host: %s, port: %d)", server.Name, server.Host, server.XrayAPIPort)

	// 使用Xray gRPC客户端测试连接
	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
	}

	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to create API client: %v", err)})
		return
	}
	defer client.Close()

	// 通过 ListInbounds 获取入站列表来验证连接
	inbounds, err := client.ListInbounds()
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to connect to Xray gRPC: %v. Make sure Xray is running on this server with gRPC API enabled on port %d.", err, server.XrayAPIPort)})
		return
	}

	// 更新服务器在线状态
	db.Model(&server).Update("is_online", true)

	log.Printf("[TestService] Xray gRPC API healthy: %s (inbounds: %v)", server.Name, inbounds)
	c.JSON(200, gin.H{
		"message":  fmt.Sprintf("Xray gRPC API connection successful, found %d inbound(s)", len(inbounds)),
		"inbounds": inbounds,
		"server":   server,
	})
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

	// 创建Xray gRPC客户端
	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
	}

	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to create API client: %v", err)})
		return
	}
	defer client.Close()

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

	// 构建 DB 中启用节点的 tag 集合
	dbTagSet := make(map[string]bool)
	dbTagsToNodes := make(map[string]models.Node)

	// 获取 Xray 上已有用户
	var existingTraffic []*UserTraffic
	existingTraffic, _ = client.GetAllUserTraffic(false)
	existingUserSet := make(map[string]bool)
	for _, t := range existingTraffic {
		existingUserSet[t.Email] = true
	}

	for _, node := range nodes {
		inboundTag := nodeToInboundTag(node)
		dbTagSet[inboundTag] = true
		dbTagsToNodes[inboundTag] = node

		// 如果入站不存在，创建它
		if !existingTagSet[inboundTag] {
			inboundInfo := nodeToInboundInfo(node)
			if err := client.AddInbound(inboundInfo); err != nil {
				log.Printf("[Sync] Failed to create inbound %s: %v", inboundTag, err)
				continue
			}
			existingTagSet[inboundTag] = true
			log.Printf("[Sync] Created inbound %s for node %s", inboundTag, node.Name)
		}

		// 同步用户
		var enabledUsers []models.NodeUser
		db.Where("node_id = ? AND enable = ?", node.ID, true).Find(&enabledUsers)

		dbEmailSet := make(map[string]bool)
		for _, u := range enabledUsers {
			dbEmailSet[u.Email] = true
		}

		// 添加新用户
		for _, u := range enabledUsers {
			if !existingUserSet[u.Email] {
				info := NodeUserInfo{
					Email:    u.Email,
					Flow:     u.Flow,
					Protocol: node.Protocol,
				}
				if err := client.AlterInboundAddUser(inboundTag, info); err != nil {
					log.Printf("[Sync] Failed to add user %s to %s: %v", u.Email, inboundTag, err)
				} else {
					totalAdded++
					existingUserSet[u.Email] = true
				}
			}
		}

		// 删除多余用户
		for email := range existingUserSet {
			if !dbEmailSet[email] {
				if err := client.AlterInboundRemoveUser(inboundTag, email); err != nil {
					log.Printf("[Sync] Failed to remove user %s from %s: %v", email, inboundTag, err)
				} else {
					totalRemoved++
					delete(existingUserSet, email)
				}
			}
		}

		log.Printf("[Sync] Node %s (tag=%s): inbound OK, +%d users this node", node.Name, inboundTag, len(enabledUsers))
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

// nodeToInboundInfo 将 Node 模型转换为 NodeInboundInfo
func nodeToInboundInfo(node models.Node) NodeInboundInfo {
	return NodeInboundInfo{
		Tag:            nodeToInboundTag(node),
		Name:           node.Name,
		Protocol:       node.Protocol,
		Address:        node.Address,
		Port:           node.Port,
		Transport:      node.Transport,
		Path:           node.Path,
		Host:           node.Host,
		TLS:            node.TLS,
		SNI:            node.SNI,
		StreamSecurity: node.StreamSecurity,
	}
}

// AddNodeToXray 在 Xray 上创建节点入站并同步用户（供 NodeService.CreateNode 调用）
func (s *XrayAPIService) AddNodeToXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()
	client, err := s.getXrayClient(db, node.ServerID)
	if err != nil {
		log.Printf("[AddNode] %v", err)
		return
	}
	defer client.Close()

	inboundTag := nodeToInboundTag(*node)
	inboundInfo := nodeToInboundInfo(*node)

	// 添加入站
	if err := client.AddInbound(inboundInfo); err != nil {
		log.Printf("[AddNode] Failed to create inbound %s: %v", inboundTag, err)
		return
	}
	log.Printf("[AddNode] Created inbound %s for node %s", inboundTag, node.Name)

	// 同步用户
	s.syncNodeUsers(client, *node)
	log.Printf("[AddNode] Node %s added to Xray successfully", node.Name)
}

// RemoveNodeFromXray 从 Xray 移除节点入站（供 NodeService.DeleteNode 调用）
func (s *XrayAPIService) RemoveNodeFromXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()
	client, err := s.getXrayClient(db, node.ServerID)
	if err != nil {
		log.Printf("[RemoveNode] %v", err)
		return
	}
	defer client.Close()

	inboundTag := nodeToInboundTag(*node)

	// 先删除入站（会同时清除用户）
	if err := client.RemoveInbound(inboundTag); err != nil {
		log.Printf("[RemoveNode] Failed to remove inbound %s: %v", inboundTag, err)
		return
	}
	log.Printf("[RemoveNode] Node %s (inbound %s) removed from Xray", node.Name, inboundTag)
}

// UpdateNodeInXray 更新节点（重建入站 + 同步用户）
func (s *XrayAPIService) UpdateNodeInXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()
	client, err := s.getXrayClient(db, node.ServerID)
	if err != nil {
		log.Printf("[UpdateNode] %v", err)
		return
	}
	defer client.Close()

	inboundTag := nodeToInboundTag(*node)

	// 先删除旧入站，再创建新的
	_ = client.RemoveInbound(inboundTag) // 忽略错误（可能不存在）
	inboundInfo := nodeToInboundInfo(*node)
	if err := client.AddInbound(inboundInfo); err != nil {
		log.Printf("[UpdateNode] Failed to recreate inbound %s: %v", inboundTag, err)
		return
	}

	// 重新同步用户
	s.syncNodeUsers(client, *node)
	log.Printf("[UpdateNode] Node %s updated in Xray", node.Name)
}

// ToggleNodeInXray 切换节点启用状态
func (s *XrayAPIService) ToggleNodeInXray(node *models.Node) {
	if node.ServerID == 0 {
		return
	}
	db := database.GetDB()
	client, err := s.getXrayClient(db, node.ServerID)
	if err != nil {
		log.Printf("[ToggleNode] %v", err)
		return
	}
	defer client.Close()

	inboundTag := nodeToInboundTag(*node)

	if node.Enable {
		// 启用：创建入站 + 同步用户
		inboundInfo := nodeToInboundInfo(*node)
		if err := client.AddInbound(inboundInfo); err != nil {
			log.Printf("[ToggleNode] Failed to create inbound %s: %v", inboundTag, err)
			return
		}
		s.syncNodeUsers(client, *node)
		log.Printf("[ToggleNode] Node %s enabled in Xray", node.Name)
	} else {
		// 禁用：移除入站
		if err := client.RemoveInbound(inboundTag); err != nil {
			log.Printf("[ToggleNode] Failed to remove inbound %s: %v", inboundTag, err)
			return
		}
		log.Printf("[ToggleNode] Node %s disabled in Xray", node.Name)
	}
}

// syncNodeUsers 同步单个节点的用户到 Xray
func (s *XrayAPIService) syncNodeUsers(client *XrayAPIClient, node models.Node) {
	inboundTag := nodeToInboundTag(node)

	var enabledUsers []models.NodeUser
	database.GetDB().Where("node_id = ? AND enable = ?", node.ID, true).Find(&enabledUsers)

	if len(enabledUsers) == 0 {
		return
	}

	// 获取现有用户
	existingTraffic, _ := client.GetAllUserTraffic(false)
	existingSet := make(map[string]bool)
	for _, t := range existingTraffic {
		existingSet[t.Email] = true
	}

	added := 0
	for _, u := range enabledUsers {
		if !existingSet[u.Email] {
			info := NodeUserInfo{
				Email:    u.Email,
				Flow:     u.Flow,
				Protocol: node.Protocol,
			}
			if err := client.AlterInboundAddUser(inboundTag, info); err != nil {
				log.Printf("[SyncUsers] Failed to add %s to %s: %v", u.Email, inboundTag, err)
			} else {
				added++
			}
		}
	}
	log.Printf("[SyncUsers] Node %s: +%d users synced", node.Name, added)
}

// getXrayClient 创建 Xray API 客户端（内部工具方法）
func (s *XrayAPIService) getXrayClient(db *gorm.DB, serverID uint) (*XrayAPIClient, error) {
	var server models.Server
	if err := db.First(&server, serverID).Error; err != nil {
		return nil, fmt.Errorf("server %d not found: %v", serverID, err)
	}
	if !server.IsEnabled {
		return nil, fmt.Errorf("server %d is disabled", serverID)
	}

	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
	}
	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		return nil, err
	}

	if err := client.TestConnection(); err != nil {
		return nil, fmt.Errorf("Xray connection failed: %v", err)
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

	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
	}

	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to create API client: %v", err)})
		return
	}
	defer client.Close()

	// 获取该服务的所有节点用户
	var nodes []models.Node
	db.Where("server_id = ?", id).Find(&nodes)

	var emails []string
	for _, node := range nodes {
		var users []models.NodeUser
		db.Where("node_id = ?", node.ID).Find(&users)
		for _, user := range users {
			emails = append(emails, user.Email)
		}
	}

	if len(emails) == 0 {
		c.JSON(200, gin.H{"traffic": []interface{}{}})
		return
	}

	// 获取所有用户流量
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
	email := c.Query("email")

	db := database.GetDB()

	var server models.Server
	if err := db.First(&server, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
	}

	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to create API client: %v", err)})
		return
	}
	defer client.Close()

	if email != "" {
		// 重置单个用户流量
		if err := client.ResetUserTraffic(email); err != nil {
			c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to reset traffic for %s: %v", email, err)})
			return
		}

		// 更新数据库中的流量记录
		db.Model(&models.NodeUser{}).Where("email = ?", email).Updates(map[string]interface{}{
			"dl": 0,
			"ul": 0,
		})

		c.JSON(200, gin.H{"message": fmt.Sprintf("Traffic reset for user: %s", email)})
	} else {
		// 重置所有用户流量
		if err := client.ResetAllTraffic(); err != nil {
			c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to reset all traffic: %v", err)})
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

		c.JSON(200, gin.H{"message": "All traffic reset successfully"})
	}
}
