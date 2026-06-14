package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type NodeService struct{}

func NewNodeService() *NodeService {
	return &NodeService{}
}

func (s *NodeService) ListNodes(c *gin.Context) {
	db := database.GetDB()
	var nodes []models.Node

	db.Preload("Server").Preload("Owner").Find(&nodes)
	c.JSON(200, nodes)
}

func (s *NodeService) CreateNode(c *gin.Context) {
	var node models.Node
	if err := c.ShouldBindJSON(&node); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()
	db.Create(&node)

	// 异步：在 Xray 上创建入站并同步用户
	go func() {
		xraySvc := NewXrayAPIService()
		xraySvc.AddNodeToXray(&node)
	}()

	c.JSON(201, node)
}

func (s *NodeService) GetNode(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var node models.Node
	db.Preload("Server").Preload("Owner").First(&node, id)

	if node.ID == 0 {
		c.JSON(404, gin.H{"error": "Node not found"})
		return
	}

	c.JSON(200, node)
}

func (s *NodeService) UpdateNode(c *gin.Context) {
	id := c.Param("id")
	var req models.Node
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()
	db.Model(&models.Node{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name":            req.Name,
		"protocol":        req.Protocol,
		"address":         req.Address,
		"port":            req.Port,
		"alter_id":        req.AlterID,
		"transport":       req.Transport,
		"path":            req.Path,
		"host":            req.Host,
		"tls":             req.TLS,
		"sni":             req.SNI,
		"stream_security": req.StreamSecurity,
		// NOTE: 不更新 enable 字段，状态切换应通过 ToggleNode API
		"sort":   req.Sort,
		"remark": req.Remark,
	})

	// 读取更新后的节点数据
	var updatedNode models.Node
	db.First(&updatedNode, id)

	// 异步：仅在节点启用时，在 Xray 上重建入站并同步用户
	// 如果节点已禁用，不应在 Xray 上创建入站
	go func() {
		if updatedNode.Enable {
			xraySvc := NewXrayAPIService()
			xraySvc.UpdateNodeInXray(&updatedNode)
		}
	}()

	c.JSON(200, gin.H{"message": "Node updated successfully"})
}

func (s *NodeService) DeleteNode(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	// 先读取节点数据（删除前需要知道 serverId）
	var node models.Node
	if err := db.First(&node, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "Node not found"})
		return
	}

	// 异步：从 Xray 移除入站
	go func() {
		xraySvc := NewXrayAPIService()
		xraySvc.RemoveNodeFromXray(&node)
	}()

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("node_id = ?", id).Delete(&models.NodeUser{})
		tx.Delete(&models.Node{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "Node deleted successfully"})
}

func (s *NodeService) ToggleNode(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var node models.Node
	db.First(&node, id)

	if node.ID == 0 {
		c.JSON(404, gin.H{"error": "Node not found"})
		return
	}

	node.Enable = !node.Enable
	db.Save(&node)

	// 异步：在 Xray 上创建或移除入站
	go func() {
		xraySvc := NewXrayAPIService()
		xraySvc.ToggleNodeInXray(&node)
	}()

	c.JSON(200, gin.H{"message": "Node toggled successfully", "enable": node.Enable})
}
