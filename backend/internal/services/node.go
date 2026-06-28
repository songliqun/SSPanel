package services

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"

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

	// 确保 streamSecurity 有默认值
	if node.StreamSecurity == "" {
		if node.TLS {
			node.StreamSecurity = "tls"
		} else {
			node.StreamSecurity = "none"
		}
	}

	db := database.GetDB()
	if err := db.Create(&node).Error; err != nil {
		log.Printf("[CreateNode] Database create failed: %v", err)
		c.JSON(500, gin.H{"error": fmt.Sprintf("创建节点失败: %v", err)})
		return
	}

	log.Printf("[CreateNode] Node %s (id=%d, serverId=%d) created in DB, protocol=%s, transport=%s, streamSecurity=%s, tls=%v",
		node.Name, node.ID, node.ServerID, node.Protocol, node.Transport, node.StreamSecurity, node.TLS)

	// 在 Xray 上创建入站并同步用户（异步，错误记录在日志）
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

	// 确保 streamSecurity 有默认值
	if req.StreamSecurity == "" {
		if req.TLS {
			req.StreamSecurity = "tls"
		} else {
			req.StreamSecurity = "none"
		}
	}

	db := database.GetDB()
	result := db.Model(&models.Node{}).Where("id = ?", id).Updates(map[string]interface{}{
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
		// TLS/REALITY 高级参数
		"fingerprint":        req.Fingerprint,
		"alpn":               req.ALPN,
		"allow_insecure":     req.AllowInsecure,
		"reality_dest":       req.RealityDest,
		"reality_xver":       req.RealityXver,
		"reality_short_id":   req.RealityShortID,
		"reality_spider_x":     req.RealitySpiderX,
		"reality_private_key":  req.RealityPrivateKey,
		"reality_public_key":   req.RealityPublicKey,
		"reality_server_names": req.RealityServerNames,
		// Sniffing
		"sniffing_enabled":       req.SniffingEnabled,
		"sniffing_dest_override": req.SniffingDestOverride,
		"sniffing_route_only":    req.SniffingRouteOnly,
		// 传输层高级参数
		"service_name":            req.ServiceName,
		"header_type":             req.HeaderType,
		"quic_security":           req.QuicSecurity,
		"quic_key":                req.QuicKey,
		"quic_type":               req.QuicType,
		"grpc_multi_mode":         req.GrpcMultiMode,
		"grpc_idle_timeout":       req.GrpcIdleTimeout,
		"grpc_health_check":       req.GrpcHealthCheck,
		"grpc_permit_without_stream": req.GrpcPermitWithoutStream,
		"http_up_host":            req.HTTPUpHost,
		"http_up_path":            req.HTTPUpPath,
		"http_options":            req.HTTPOptions,
		"x_http_mode":              req.XHTTPMode,
		"x_http_pr_name":           req.XHTTPPRName,
		"x_http_extra":             req.XHTTPExtra,
		// 协议特定参数
		"method":        req.Method,
		"user_level":    req.UserLevel,
		"trojan_flood":  req.TrojanFlood,
		"flow":          req.Flow,
		"vmess_net":     req.VMessNet,
		// 前置节点（链式代理）
		"parent_node_type": req.ParentNodeType,
		"parent_node_id":   req.ParentNodeId,
		// 其他参数
		"listen": req.Listen,
		// NOTE: 不更新 enable 字段，状态切换应通过 ToggleNode API
		"sort":   req.Sort,
		"remark": req.Remark,
	})

	if result.Error != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("数据库更新失败: %v", result.Error)})
		return
	}

	if result.RowsAffected == 0 {
		c.JSON(404, gin.H{"error": "Node not found"})
		return
	}

	// 读取更新后的节点数据
	var updatedNode models.Node
	db.First(&updatedNode, id)

	// 同步更新该节点下所有 NodeUser 的 flow
	if req.Flow != "" {
		db.Model(&models.NodeUser{}).Where("node_id = ?", id).Update("flow", req.Flow)
	} else {
		db.Model(&models.NodeUser{}).Where("node_id = ?", id).Update("flow", "")
	}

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

// GenerateX25519KeyPair 生成 X25519 密钥对，用于 REALITY
func (s *NodeService) GenerateX25519KeyPair(c *gin.Context) {
	curve := ecdh.X25519()
	privateKey, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("Failed to generate key pair: %v", err)})
		return
	}

	publicKeyBytes := privateKey.PublicKey().Bytes()
	privateKeyBytes := privateKey.Bytes()

	c.JSON(200, gin.H{
		"privateKey": base64.RawURLEncoding.EncodeToString(privateKeyBytes[:]),
		"publicKey":  base64.RawURLEncoding.EncodeToString(publicKeyBytes[:]),
	})
}
