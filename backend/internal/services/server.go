package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"fmt"
	"log"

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

	c.JSON(200, gin.H{"message": "Service updated successfully"})
}

// DeleteServer 删除Xray API服务
func (s *ServerService) DeleteServer(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("server_id = ?", id).Delete(&models.Node{})
		tx.Delete(&models.Server{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "Service deleted successfully"})
}

// TestServerConnection 测试Xray API服务连接
func (s *ServerService) TestServerConnection(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var server models.Server
	db.First(&server, id)

	if server.ID == 0 {
		c.JSON(404, gin.H{"error": "Service not found"})
		return
	}

	log.Printf("[TestConnection] Testing connection to server: %s (host: %s, port: %d)", server.Name, server.Host, server.XrayAPIPort)

	// 使用Xray API客户端测试连接
	apiConfig := XrayAPIConfig{
		Host:    server.Host,
		Port:    server.XrayAPIPort,
		Timeout: 30,
	}

	client, err := NewXrayAPIClient(apiConfig)
	if err != nil {
		log.Printf("[TestConnection] Failed to create client: %v", err)
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to create API client: %v", err)})
		return
	}
	defer client.Close()

	// 通过 ListInbounds 获取入站列表来判断健康状态
	inbounds, err := client.ListInbounds()
	if err != nil {
		log.Printf("[TestConnection] Connection test failed: %v", err)
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to connect to Xray API: %v. Make sure Xray is running on this server with API enabled on port %d.", err, server.XrayAPIPort)})
		return
	}

	// 更新服务器在线状态
	db.Model(&server).Update("is_online", true)

	log.Printf("[TestConnection] Connection test passed for server: %s (inbounds: %v)", server.Name, inbounds)
	c.JSON(200, gin.H{
		"message":  fmt.Sprintf("Xray API connection successful, found %d inbound(s)", len(inbounds)),
		"inbounds": inbounds,
		"server":   server,
	})
}
