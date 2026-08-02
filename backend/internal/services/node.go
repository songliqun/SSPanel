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

	if node.StreamSecurity == "" {
		node.StreamSecurity = "none"
	}

	// Hysteria 基于 QUIC，内置 TLS 且必须有证书，必须由用户配置 certPath/keyPath
	if node.Protocol == "hysteria" && (node.CertPath == "" || node.KeyPath == "") {
		c.JSON(400, gin.H{"error": "Hysteria 节点必须配置 TLS 证书：请填写 certPath 与 keyPath"})
		return
	}

	db := database.GetDB()
	if err := db.Create(&node).Error; err != nil {
		log.Printf("[CreateNode] Database create failed: %v", err)
		c.JSON(500, gin.H{"error": fmt.Sprintf("创建节点失败: %v", err)})
		return
	}

	log.Printf("[CreateNode] Node %s (id=%d, serverId=%d) created in DB, protocol=%s, transport=%s, streamSecurity=%s",
		node.Name, node.ID, node.ServerID, node.Protocol, node.Transport, node.StreamSecurity)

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

	if req.StreamSecurity == "" {
		req.StreamSecurity = "none"
	}

	// Hysteria 基于 QUIC，内置 TLS 且必须有证书，必须由用户配置 certPath/keyPath
	if req.Protocol == "hysteria" && (req.CertPath == "" || req.KeyPath == "") {
		c.JSON(400, gin.H{"error": "Hysteria 节点必须配置 TLS 证书：请填写 certPath 与 keyPath"})
		return
	}

	db := database.GetDB()
	result := db.Model(&models.Node{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name":                 req.Name,
		"protocol":             req.Protocol,
		"address":              req.Address,
		"port":                 req.Port,
		"server_id":            req.ServerID,
		"alter_id":             req.AlterID,
		"transport":            req.Transport,
		"path":                 req.Path,
		"host":                 req.Host,
		"sni":                  req.SNI,
		"stream_security":      req.StreamSecurity,
		"cert_path":            req.CertPath,
		"key_path":             req.KeyPath,
		"fingerprint":          req.Fingerprint,
		"alpn":                 req.ALPN,
		"allow_insecure":       req.AllowInsecure,
		"reality_dest":         req.RealityDest,
		"reality_xver":         req.RealityXver,
		"reality_short_id":     req.RealityShortID,
		"reality_spider_x":     req.RealitySpiderX,
		"reality_private_key":  req.RealityPrivateKey,
		"reality_public_key":   req.RealityPublicKey,
		"reality_server_names": req.RealityServerNames,
		"sniffing_enabled":     req.SniffingEnabled,
		"sniffing_dest_override": req.SniffingDestOverride,
		"sniffing_route_only":  req.SniffingRouteOnly,
		"service_name":         req.ServiceName,
		"header_type":          req.HeaderType,
		"grpc_multi_mode":      req.GrpcMultiMode,
		"http_up_host":         req.HTTPUpHost,
		"http_up_path":         req.HTTPUpPath,
		"ws_heartbeat_period":  req.WsHeartbeatPeriod,
		"kcp_mtu":              req.KcpMtu,
		"kcp_tti":              req.KcpTti,
		"kcp_uplink_capacity":  req.KcpUplinkCapacity,
		"kcp_downlink_capacity": req.KcpDownlinkCapacity,
		"hysteria_udp_idle_timeout": req.HysteriaUdpIdleTimeout,
		"hysteria_version":          req.HysteriaVersion,
		"split_http_mode":       req.SplitHTTPMode,
		"split_http_headers":    req.SplitHTTPHeaders,
		"method":                req.Method,
		"user_level":            req.UserLevel,
		"flow":                  req.Flow,
		"parent_node_type":      req.ParentNodeType,
		"parent_node_id":        req.ParentNodeId,
		"listen":                req.Listen,
		"sort":                  req.Sort,
		"remark":                req.Remark,
	})

	if result.Error != nil {
		c.JSON(500, gin.H{"error": fmt.Sprintf("数据库更新失败: %v", result.Error)})
		return
	}

	if result.RowsAffected == 0 {
		c.JSON(404, gin.H{"error": "Node not found"})
		return
	}

	var updatedNode models.Node
	db.First(&updatedNode, id)

	if req.Flow != "" {
		db.Model(&models.NodeUser{}).Where("node_id = ?", id).Update("flow", req.Flow)
	} else {
		db.Model(&models.NodeUser{}).Where("node_id = ?", id).Update("flow", "")
	}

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

	var node models.Node
	if err := db.First(&node, id).Error; err != nil {
		c.JSON(404, gin.H{"error": "Node not found"})
		return
	}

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

	go func() {
		xraySvc := NewXrayAPIService()
		xraySvc.ToggleNodeInXray(&node)
	}()

	c.JSON(200, gin.H{"message": "Node toggled successfully", "enable": node.Enable})
}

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
