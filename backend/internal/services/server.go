package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"fmt"
	"log"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ServerService Xray API服务管理器（别名，保持向后兼容）
type ServerService struct{}

func NewServerService() *ServerService {
	return &ServerService{}
}

// ListServers 列出所有Xray API服务
func (s *ServerService) ListServers(c *gin.Context) {
	db := database.GetDB()
	var servers []models.Server

	db.Preload("Nodes").Find(&servers)
	c.JSON(200, servers)
}

// CreateServer 创建Xray API服务
func (s *ServerService) CreateServer(c *gin.Context) {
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

// GetServer 获取Xray API服务详情
func (s *ServerService) GetServer(c *gin.Context) {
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

// UpdateServer 更新Xray API服务
func (s *ServerService) UpdateServer(c *gin.Context) {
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
		"is_enabled":    req.IsEnabled,
		"description":   req.Description,
	})

	// 服务器配置变更后刷新流量流式连接
	if idUint, err := strconv.ParseUint(id, 10, 64); err == nil {
		if req.IsEnabled {
			go ReconnectServer(uint(idUint))  // 异步重连，不阻塞API响应
		} else {
			RemoveServer(uint(idUint))
		}
	}

	c.JSON(200, gin.H{"message": "Service updated successfully"})
}

// DeleteServer 删除Xray API服务
func (s *ServerService) DeleteServer(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	// 删除前清理流量流式连接
	if idUint, err := strconv.ParseUint(id, 10, 64); err == nil {
		RemoveServer(uint(idUint))
	}

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("server_id = ?", id).Delete(&models.Node{})
		tx.Delete(&models.Server{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "Service deleted successfully"})
}

// TestServerConnection 测试Xray API服务连接（返回详细结果）
func (s *ServerService) TestServerConnection(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	db.First(&server, id)

	if server.ID == 0 {
		c.JSON(404, gin.H{"error": "Service not found", "success": false})
		return
	}

	log.Printf("[TestConnection] Testing connection to server: %s (host: %s, port: %d)", server.Name, server.Host, server.XrayAPIPort)

	// 使用Xray API客户端测试连接
	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
		APIKey:  server.XrayAPIKey,
		TLSCert: server.TLSCert, // 有证书直接用，没有则自动获取
	}

	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		log.Printf("[TestConnection] Failed to create client: %v", err)
		c.JSON(500, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Failed to create API client: %v", err),
		})
		return
	}
	defer client.Close()

	// 使用详细测试方法（含延迟测量）
	result, err := client.TestConnectionDetail()
	if err != nil {
		log.Printf("[TestConnection] Connection test failed: %v", err)
		c.JSON(500, gin.H{
			"success": false,
			"error":   fmt.Sprintf("Failed to connect to Xray API: %v. Make sure Xray is running on this server with API enabled on port %d.", err, server.XrayAPIPort),
		})
		return
	}

	// 更新服务器在线状态
	db.Model(&server).Update("is_online", true)

	// 如果服务器没有 TLS 证书，尝试获取并保存
	if server.TLSCert == "" {
		addr := fmt.Sprintf("%s:%d", server.Host, server.XrayAPIPort)
		certPEM, err := fetchTLSCert(addr)
		if err != nil {
			log.Printf("[TestConnection] 获取 TLS 证书失败: %v（可稍后重试）", err)
		} else {
			db.Model(&server).Update("tls_cert", certPEM)
			log.Printf("[TestConnection] TLS 证书已保存 (server=%s)", server.Name)
		}
	}

	// 从 Xray stats API 获取实际运行中的用户和流量
	// Xray 的 ListInbounds 不返回动态添加的用户，需要用 stats 来获取
	allTraffic, _ := client.GetAllUserTraffic(false)
	trafficMap := make(map[string]*UserTraffic)
	for _, t := range allTraffic {
		trafficMap[t.UserUUID] = t
	}

	// 查询该服务器下所有节点的 NodeUser，建立 UUID -> NodeUser 映射
	var nodes []models.Node
	db.Where("server_id = ?", server.ID).Find(&nodes)

	uuidToNodeUser := make(map[string]models.NodeUser)
	for _, n := range nodes {
		var nus []models.NodeUser
		db.Where("node_id = ? AND enable = ?", n.ID, true).Preload("User").Find(&nus)
		for _, nu := range nus {
			userUUID := ""
			if nu.User != nil {
				userUUID = nu.User.UUID
			}
			if userUUID != "" {
				uuidToNodeUser[userUUID] = nu
			}
		}
	}

	// 构建 tag -> nodeID/protocol 映射
	type nodeInfo struct {
		id       uint
		protocol string
	}
	tagToNodeInfo := make(map[string]nodeInfo)
	for _, n := range nodes {
		tag := n.Name
		if tag == "" {
			tag = fmt.Sprintf("node-%d", n.ID)
		}
		tagToNodeInfo[tag] = nodeInfo{id: n.ID, protocol: n.Protocol}
	}

	// 把 Xray stats 中的用户按入站分组（通过 NodeUser 的 UUID 查找 stats）
	// 同时把数据库中 NodeUser 但不在 stats 中的也加上（刚添加的用户）
	seenUUIDs := make(map[string]bool)
	for uuid, nu := range uuidToNodeUser {
		seenUUIDs[uuid] = false // 初始为 false，后面会被 stats 中的命中标记

		// 找到节点对应的入站 tag
		nodeData := tagToNodeInfo[getNodeTag(nu.NodeID, nodes)]
		if nodeData.id == 0 {
			continue
		}

		// 检查该用户的 UUID 是否在 Xray stats 中存在（Xray User.Email 即用户 UUID）
		if t, ok := trafficMap[nu.UUID]; ok {
			seenUUIDs[uuid] = true
			// 添加到对应入站
			for _, ib := range result.NodeInbounds {
				if ib.Tag == getNodeTag(nu.NodeID, nodes) {
					if ib.Settings == nil {
						ib.Settings = &InboundSettings{}
					}
					ci := ClientInfo{
						UserUUID: uuid,
						ID:       uuid,
						Flow:     nu.Flow,
						Up:       t.Up,
						Down:     t.Down,
					}
					if nodeData.protocol == "shadowsocks" {
						ib.Settings.Users = append(ib.Settings.Users, ci)
					} else {
						ib.Settings.Clients = append(ib.Settings.Clients, ci)
					}
					break
				}
			}
		}
	}

	// 也把不在 stats 中的数据库用户加上（刚添加，尚无流量）
	for uuid, nu := range uuidToNodeUser {
		if seenUUIDs[uuid] {
			continue
		}
		nodeData := tagToNodeInfo[getNodeTag(nu.NodeID, nodes)]
		if nodeData.id == 0 {
			continue
		}
		for _, ib := range result.NodeInbounds {
			if ib.Tag == getNodeTag(nu.NodeID, nodes) {
				if ib.Settings == nil {
					ib.Settings = &InboundSettings{}
				}
				ci := ClientInfo{
					UserUUID: uuid,
					ID:       uuid,
					Flow:     nu.Flow,
				}
				if nodeData.protocol == "shadowsocks" {
					ib.Settings.Users = append(ib.Settings.Users, ci)
				} else {
					ib.Settings.Clients = append(ib.Settings.Clients, ci)
				}
				break
			}
		}
	}

	// 重新计算总用户数
	totalUsers := 0
	for _, ib := range result.NodeInbounds {
		if ib.Settings != nil {
			totalUsers += len(ib.Settings.Clients)
			totalUsers += len(ib.Settings.Users)
		}
	}

	// 构建入站 tag 列表
	inboundTags := make([]string, len(result.Inbounds))
	for j, ib := range result.Inbounds {
		inboundTags[j] = ib.Tag
	}

	c.JSON(200, gin.H{
		"success":      true,
		"message":      fmt.Sprintf("Xray API connection successful, found %d inbound(s) and %d node(s)", len(result.Inbounds), len(result.NodeInbounds)),
		"latencyMs":    result.LatencyMs,
		"timestamp":    result.Timestamp,
		"totalUsers":   totalUsers,
		"inbounds":     result.Inbounds,
		"nodeInbounds": result.NodeInbounds,
		"inbound_tags": inboundTags,
		"users":        result.Users,
		"server":       server,
	})
}

// getNodeTag 获取节点的入站 tag（与 xray_api_service.go 中的逻辑一致）
func getNodeTag(nodeID uint, nodes []models.Node) string {
	for _, n := range nodes {
		if n.ID == nodeID {
			if n.Name != "" {
				return n.Name
			}
			return fmt.Sprintf("node-%d", n.ID)
		}
	}
	return ""
}
