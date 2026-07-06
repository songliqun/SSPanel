package services

import (
	"crypto/rand"
	"fmt"
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// generateUUID 生成一个随机的 UUID v4 字符串
func generateUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "00000000-0000-0000-0000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant RFC 4122
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type UserService struct{}

func NewUserService() *UserService {
	return &UserService{}
}

func (s *UserService) ListUsers(c *gin.Context) {
	db := database.GetDB()
	var users []models.User

	db.Find(&users)
	c.JSON(200, users)
}

func (s *UserService) CreateUser(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	// 自动生成 UUID
	if req.UUID == "" {
		req.UUID = generateUUID()
	}

	var expiresAt time.Time
	if req.ExpiresAt != "" {
		var err error
		// 尝试多种日期格式
		formats := []string{
			"2006-01-02 15:04:05",
			"2006-01-02",
			time.RFC3339,
		}
		for _, layout := range formats {
			t, e := time.ParseInLocation(layout, req.ExpiresAt, time.Local)
			if e == nil {
				expiresAt = t
				break
			}
		}
		if expiresAt.IsZero() && err != nil {
			c.JSON(400, gin.H{"error": "invalid expiresAt format, expected YYYY-MM-DD or RFC3339"})
			return
		}
	}

	user := models.User{
		Username:       req.Username,
		Password:       req.Password,
		UUID:           req.UUID,
		Role:           req.Role,
		IsActive:       req.IsActive,
		ExpiresAt:      expiresAt,
		TrafficLimit:   req.TrafficLimit,
		EnableFreeNode: req.EnableFreeNode,
		RouterMode:     req.RouterMode,
	}

	db := database.GetDB()
	db.Create(&user)
	c.JSON(201, user)
}

func (s *UserService) GetUser(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var user models.User
	db.First(&user, id)

	if user.ID == 0 {
		c.JSON(404, gin.H{"error": "User not found"})
		return
	}

	c.JSON(200, user)
}

func (s *UserService) UpdateUser(c *gin.Context) {
	id := c.Param("id")
	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()
	updates := map[string]interface{}{
		"role":             req.Role,
		"is_active":        req.IsActive,
		"expires_at":       req.ExpiresAt,
		"traffic_limit":    req.TrafficLimit,
		"enable_free_node": req.EnableFreeNode,
		"router_mode":      req.RouterMode,
	}
	if req.EnableFreeNode != nil {
		updates["enable_free_node"] = *req.EnableFreeNode
	} else {
		// 请求体未包含该字段时，从 map 移除避免覆盖
		delete(updates, "enable_free_node")
	}
	if req.RouterMode != nil {
		updates["router_mode"] = *req.RouterMode
	} else {
		delete(updates, "router_mode")
	}
	if req.UUID != "" {
		updates["uuid"] = req.UUID
	}
	db.Model(&models.User{}).Where("id = ?", id).Updates(updates)

	c.JSON(200, gin.H{"message": "User updated successfully"})
}

func (s *UserService) DeleteUser(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("owner_id = ?", id).Delete(&models.Node{})
		tx.Where("user_id = ?", id).Delete(&models.NodeUser{})
		tx.Delete(&models.User{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "User deleted successfully"})
}

// ListMyNodes 获取当前登录用户自己已分配的节点列表（带节点详情）
func (s *UserService) ListMyNodes(c *gin.Context) {
	userID := c.MustGet("user_id").(uint)
	db := database.GetDB()

	var nodeUsers []models.NodeUser
	db.Preload("Node").Where("user_id = ?", userID).Find(&nodeUsers)

	// 收集需要查询的前置节点 ID，并补充 parentNodeName 到返回数据中
	parentNodeIDs := make(map[uint]bool)
	for _, nu := range nodeUsers {
		if nu.UseParent && nu.Node != nil && nu.Node.ParentNodeId > 0 {
			parentNodeIDs[nu.Node.ParentNodeId] = true
		}
	}

	var parentNodeNameMap map[uint]string
	if len(parentNodeIDs) > 0 {
		var ids []uint
		for id := range parentNodeIDs {
			ids = append(ids, id)
		}
		var parentNodes []models.Node
		db.Select("id, name").Where("id IN ?", ids).Find(&parentNodes)
		parentNodeNameMap = make(map[uint]string)
		for _, pn := range parentNodes {
			parentNodeNameMap[pn.ID] = pn.Name
		}
	}

	// 构建返回数据：NodeUser + parentNodeName
	result := make([]gin.H, 0, len(nodeUsers))
	for _, nu := range nodeUsers {
		item := gin.H{
			"id":        nu.ID,
			"nodeId":    nu.NodeID,
			"userId":    nu.UserID,
			"uuid":      nu.UUID,
			"sort":      nu.Sort,
			"enable":    nu.Enable,
			"flow":      nu.Flow,
			"useParent": nu.UseParent,
			"node":      nu.Node,
		}
		if nu.UseParent && nu.Node != nil {
			if nu.Node.ParentNodeType == "group" {
				item["parentNodeName"] = "♻️ 中间节点"
			} else if nu.Node.ParentNodeId > 0 {
				if name, ok := parentNodeNameMap[nu.Node.ParentNodeId]; ok {
					item["parentNodeName"] = name
				}
			}
		}
		result = append(result, item)
	}

	c.JSON(200, result)
}

// ListUserNodes 获取用户已分配的节点列表（带节点详情，管理员专用）
func (s *UserService) ListUserNodes(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var nodeUsers []models.NodeUser
	db.Preload("Node").Where("user_id = ?", id).Find(&nodeUsers)

	c.JSON(200, nodeUsers)
}

// CreateUserRequest 创建用户请求体（避免直接绑定 models.User 导致 time.Time 解析失败）
type CreateUserRequest struct {
	Username       string  `json:"username"`
	Password       string  `json:"password"`
	UUID           string  `json:"uuid"`
	Role           string  `json:"role"`
	IsActive       bool    `json:"isActive"`
	ExpiresAt      string  `json:"expiresAt"`
	TrafficLimit   int64   `json:"trafficLimit"`
	EnableFreeNode bool    `json:"enableFreeNode"`
	RouterMode     bool    `json:"routerMode"`
}

// UpdateUserRequest 更新用户请求体（避免直接绑定 models.User 导致 time.Time 解析失败）
type UpdateUserRequest struct {
	Role           string `json:"role"`
	IsActive       bool   `json:"isActive"`
	ExpiresAt      string `json:"expiresAt"`
	TrafficLimit   int64  `json:"trafficLimit"`
	UUID           string `json:"uuid"`
	EnableFreeNode *bool  `json:"enableFreeNode,omitempty"`
	RouterMode     *bool  `json:"routerMode,omitempty"`
}

// BatchSetUserNodesRequest 批量设置用户节点请求体
type BatchSetUserNodesRequest struct {
	NodeIDs []int `json:"nodeIds" binding:"required"` // 正数=直接访问, 负数=通过前置节点访问（链式代理）
}

// BatchSetUserNodes 批量设置用户可访问的节点
func (s *UserService) BatchSetUserNodes(c *gin.Context) {
	idStr := c.Param("id")
	userID, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		c.JSON(400, gin.H{"error": "Invalid user ID"})
		return
	}

	var req BatchSetUserNodesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()

	// 先检查用户是否存在
	var user models.User
	if err := db.First(&user, userID).Error; err != nil {
		c.JSON(404, gin.H{"error": "User not found"})
		return
	}

	// 收集所有需要同步的节点 ID（去重）
	syncNodeIDs := make(map[uint]bool)

	db.Transaction(func(tx *gorm.DB) error {
		// 删除旧的节点关联
		tx.Where("user_id = ?", userID).Delete(&models.NodeUser{})

		// 批量创建新的节点关联
		for _, nodeIDInt := range req.NodeIDs {
			useParent := nodeIDInt < 0
			nodeID := uint(nodeIDInt)
			if useParent {
				nodeID = uint(-nodeIDInt)
			}

			syncNodeIDs[nodeID] = true

			// 检查节点是否存在
			var node models.Node
			if err := tx.First(&node, nodeID).Error; err != nil {
				continue // 跳过不存在的节点
			}

			nu := models.NodeUser{
				NodeID:    nodeID,
				UserID:    uint(userID),
				UUID:      user.UUID, // 作为 Xray User.Email 写入节点配置
				Enable:    true,
				Flow:      node.Flow, // 继承节点的 flow
				UseParent: useParent,
			}
			tx.Create(&nu)
		}
		return nil
	})

	// 同步到 Xray（只同步直接访问的节点，链式代理不影响 Xray 配置）
	xrayService := NewXrayAPIService()
	for nodeID := range syncNodeIDs {
		if err := xrayService.SyncNodeUsersByID(nodeID); err != nil {
			c.JSON(200, gin.H{
				"message": "User nodes updated but Xray sync failed",
				"error":   fmt.Sprintf("Failed to sync node %d: %v", nodeID, err),
			})
			return
		}
	}

	c.JSON(200, gin.H{"message": "User nodes updated successfully"})
}

// ResetUserTraffic 重置用户的已用流量为 0
func (s *UserService) ResetUserTraffic(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var user models.User
	if err := db.First(&user, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "User not found"})
		return
	}

	db.Model(&models.User{}).Where("id = ?", id).Update("traffic_used", 0)

	c.JSON(200, gin.H{"message": "User traffic reset successfully"})
}

// ResetUserUUID 后端生成新 UUID 并更新用户（避免前端本地生成，保证服务端权威）
func (s *UserService) ResetUserUUID(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var user models.User
	if err := db.First(&user, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "User not found"})
		return
	}

	newUUID := generateUUID()
	db.Model(&models.User{}).Where("id = ?", id).Update("uuid", newUUID)

	c.JSON(200, gin.H{"message": "User UUID reset successfully", "uuid": newUUID})
}
