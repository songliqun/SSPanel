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

	// 从 Xray stats API 获取流量数据（用于 enrich protobuf 中的用户）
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

	// 1. Xray protobuf 用户作为主列表，数据库只做 enrich（补充流量、Flow 等），不再追加新用户
	for _, ib := range result.NodeInbounds {
		if ib.Settings == nil {
			continue
		}

		// enrich Users (Shadowsocks / SS2022)
		for i := range ib.Settings.Users {
			uuid := ib.Settings.Users[i].UserUUID
			if uuid == "" {
				uuid = ib.Settings.Users[i].ID
			}
			// 补充流量数据
			if t, ok := trafficMap[uuid]; ok {
				if ib.Settings.Users[i].Up == 0 && ib.Settings.Users[i].Down == 0 {
					ib.Settings.Users[i].Up = t.Up
					ib.Settings.Users[i].Down = t.Down
				}
			}
			// 补充 Flow（数据库有而 Xray 没有时）
			if nu, ok := uuidToNodeUser[uuid]; ok {
				if ib.Settings.Users[i].Flow == "" {
					ib.Settings.Users[i].Flow = nu.Flow
				}
			}
		}

		// enrich Clients (VLESS / VMess / Trojan 等)
		for i := range ib.Settings.Clients {
			uuid := ib.Settings.Clients[i].UserUUID
			if uuid == "" {
				uuid = ib.Settings.Clients[i].ID
			}
			// 补充流量数据
			if t, ok := trafficMap[uuid]; ok {
				if ib.Settings.Clients[i].Up == 0 && ib.Settings.Clients[i].Down == 0 {
					ib.Settings.Clients[i].Up = t.Up
					ib.Settings.Clients[i].Down = t.Down
				}
			}
			// 补充 Flow（数据库有而 Xray 没有时）
			if nu, ok := uuidToNodeUser[uuid]; ok {
				if ib.Settings.Clients[i].Flow == "" {
					ib.Settings.Clients[i].Flow = nu.Flow
				}
			}
		}

		// 2. Fallback：如果 Xray 中该入站没有用户，从数据库追加 NodeUser（避免 sync 未执行时列表为空）
		if len(ib.Settings.Users) == 0 && len(ib.Settings.Clients) == 0 {
			// Xray 中没有用户，从数据库追加作为 fallback
			for _, n := range nodes {
				ntag := n.Name
				if ntag == "" {
					ntag = fmt.Sprintf("node-%d", n.ID)
				}
				if ntag != ib.Tag {
					continue
				}
				var nus []models.NodeUser
				database.GetDB().Preload("User").Where("node_id = ? AND enable = ?", n.ID, true).Find(&nus)
				for _, nu := range nus {
					userUUID := ""
					if nu.User != nil {
						userUUID = nu.User.UUID
					}
					if userUUID == "" {
						continue
					}
					ci := ClientInfo{
						UserUUID: userUUID,
						ID:       userUUID,
						Flow:     nu.Flow,
					}
					if t, ok := trafficMap[userUUID]; ok {
						ci.Up = t.Up
						ci.Down = t.Down
					}
					ib.Settings.Clients = append(ib.Settings.Clients, ci)
				}
			}
		}

		// 3. 去重：同一入站内可能因为 enrich/fallback 产生重复用户（尤其是带前置节点的节点）
		ib.Settings.Clients = deduplicateClients(ib.Settings.Clients)
		ib.Settings.Users = deduplicateClients(ib.Settings.Users)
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

// deduplicateClients 按 UserUUID 去重（保留第一个），防止同一入站内出现重复用户
func deduplicateClients(clients []ClientInfo) []ClientInfo {
	seen := make(map[string]bool, len(clients))
	result := make([]ClientInfo, 0, len(clients))
	for _, c := range clients {
		uuid := c.UserUUID
		if uuid == "" {
			uuid = c.ID
		}
		if seen[uuid] {
			continue
		}
		seen[uuid] = true
		result = append(result, c)
	}
	return result
}
