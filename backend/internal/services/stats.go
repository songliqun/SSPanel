package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"

	"fmt"
	"github.com/gin-gonic/gin"
	"time"
)

type StatsService struct{}

func NewStatsService() *StatsService {
	return &StatsService{}
}

func (s *StatsService) GetOverview(c *gin.Context) {
	db := database.GetDB()

	var userCount, serverCount, nodeCount, onlineNodeCount int64
	db.Model(&models.User{}).Count(&userCount)
	db.Model(&models.Server{}).Count(&serverCount)
	db.Model(&models.Node{}).Count(&nodeCount)
	db.Model(&models.Node{}).Where("enable = ?", true).Count(&onlineNodeCount)

	c.JSON(200, gin.H{
		"totalUsers":  userCount,
		"totalServers": serverCount,
		"totalNodes":  nodeCount,
		"onlineNodes": onlineNodeCount,
	})
}

func (s *StatsService) GetUserStats(c *gin.Context) {
	db := database.GetDB()
	var users []models.User
	db.Find(&users)

	stats := make([]map[string]interface{}, 0)
	for _, user := range users {
		stats = append(stats, map[string]interface{}{
			"id":            user.ID,
			"username":      user.Username,
			"trafficUsed":   user.TrafficUsed,
			"trafficLimit":  user.TrafficLimit,
		})
	}

	c.JSON(200, stats)
}

// nodeTrafficItem 单个节点的流量统计
type nodeTrafficItem struct {
	NodeID   uint   `json:"nodeId"`
	NodeName string `json:"nodeName"`
	DL       int64  `json:"dl"`
	UL       int64  `json:"ul"`
}

// serverTrafficGroup 一个服务器下所有节点的流量统计
type serverTrafficGroup struct {
	ServerID   uint              `json:"serverId"`
	ServerName string            `json:"serverName"`
	Nodes      []nodeTrafficItem `json:"nodes"`
}

func (s *StatsService) GetTrafficTimeline(c *gin.Context) {
	db := database.GetDB()
	now := time.Now()
	sinceTime := now.Add(-24 * time.Hour)

	// 支持增量刷新：前端传入 since（Unix毫秒），只返回该时间之后的新快照
	if sinceStr := c.Query("since"); sinceStr != "" {
		var ms int64
		fmt.Sscanf(sinceStr, "%d", &ms)
		t := time.UnixMilli(ms)
		if t.After(sinceTime) && t.Before(now) {
			sinceTime = t
		}
	}

	// 查询指定时间之后的流量快照（快照已是增量值，不需要再做差值转换）
	var snapshots []models.TrafficSnapshot
	db.Where("timestamp >= ?", sinceTime).Order("timestamp asc").Find(&snapshots)

	if len(snapshots) == 0 {
		c.JSON(200, gin.H{"series": []gin.H{}})
		return
	}

	type seriesPoint struct {
		Timestamp int64   `json:"timestamp"` // Unix 毫秒（前端自动转本地时区）
		Speed     float64 `json:"speed"`     // bytes/s，由增量流量除以时间间隔得到
	}

	type seriesGroup struct {
		NodeID   uint          `json:"nodeId"`
		NodeName string        `json:"nodeName"`
		Server   string        `json:"server"`
		Data     []seriesPoint `json:"data"`
	}

	groupMap := make(map[string]*seriesGroup) // serverID-nodeName -> group
	var groupKeys []string                     // 保持顺序
	for _, snap := range snapshots {
		key := fmt.Sprintf("%d-%s", snap.ServerID, snap.NodeName)
		g, ok := groupMap[key]
		if !ok {
			g = &seriesGroup{
				NodeID:   snap.NodeID,
				NodeName: snap.NodeName,
				Server:   snap.ServerName,
				Data:     make([]seriesPoint, 0),
			}
			groupMap[key] = g
			groupKeys = append(groupKeys, key)
		}
		ts := snap.Timestamp.UnixMilli()
		totalTraffic := float64(snap.TotalDL + snap.TotalUL)

		// speed = 本次增量 / 真实时间间隔（相邻快照时间差），单位 bytes/s
		// 快照实际刷盘间隔不固定（受制于轮询间隔与抖动），不能用写死的 10s 做分母，
		// 否则轮询间隔大于 10s 时速度会被系统性放大。
		var speed float64
		if n := len(g.Data); n > 0 {
			dt := float64(ts-g.Data[n-1].Timestamp) / 1000.0 // 真实间隔（秒）
			if dt > 0 {
				speed = totalTraffic / dt
			}
		}
		// 首条无前驱点：speed 保持 0，前端会按上一条已知值填充，不影响趋势
		g.Data = append(g.Data, seriesPoint{
			Timestamp: ts,
			Speed:     speed,
		})
	}

	series := make([]gin.H, 0)
	for _, key := range groupKeys {
		g := groupMap[key]
		series = append(series, gin.H{
			"nodeId":   g.NodeID,
			"nodeName": g.NodeName,
			"server":   g.Server,
			"data":     g.Data,
		})
	}

	c.JSON(200, gin.H{
		"series": series,
	})
}

// serverTraffic24h 单个服务器24小时流量统计
type serverTraffic24h struct {
	ServerID   uint   `json:"serverId"`
	ServerName string `json:"serverName"`
	Traffic24h int64  `json:"traffic24h"` // 过去24小时总流量（字节）
}

func (s *StatsService) GetServerTraffic24h(c *gin.Context) {
	db := database.GetDB()
	now := time.Now()
	since := now.Add(-24 * time.Hour)

	// 查询所有服务器
	var servers []models.Server
	db.Find(&servers)

	if len(servers) == 0 {
		c.JSON(200, []serverTraffic24h{})
		return
	}

	// 快照已是增量值，直接求和即可得到 24 小时总流量
	// 修复：之前使用 max-min 算法，Xray 重启后计数器归零会导致结果严重失真
	type snapshotSum struct {
		ServerID uint
		Total    int64
	}
	sumMap := make(map[uint]*snapshotSum)

	var snapshots []models.TrafficSnapshot
	db.Where("timestamp >= ?", since).Find(&snapshots)

	for _, snap := range snapshots {
		total := snap.TotalDL + snap.TotalUL
		if agg, ok := sumMap[snap.ServerID]; ok {
			agg.Total += total
		} else {
			sumMap[snap.ServerID] = &snapshotSum{
				ServerID: snap.ServerID,
				Total:    total,
			}
		}
	}

	result := make([]serverTraffic24h, 0, len(servers))
	for _, server := range servers {
		traffic := int64(0)
		if agg, ok := sumMap[server.ID]; ok {
			traffic = agg.Total
		}
		result = append(result, serverTraffic24h{
			ServerID:   server.ID,
			ServerName: server.Name,
			Traffic24h: traffic,
		})
	}

	c.JSON(200, result)
}

func (s *StatsService) GetNodeTraffic(c *gin.Context) {
	db := database.GetDB()

	// 查询所有服务器
	var servers []models.Server
	db.Find(&servers)

	if len(servers) == 0 {
		c.JSON(200, []serverTrafficGroup{})
		return
	}

	// 一次批量查询：获取所有节点的流量聚合，避免 N+1 问题
	type nodeTrafficResult struct {
		NodeID   uint   `json:"node_id"`
		NodeName string `json:"node_name"`
		ServerID uint   `json:"server_id"`
		Total    int64  `json:"total"`
	}
	var results []nodeTrafficResult
	serverIDs := make([]uint, 0, len(servers))
	for _, s := range servers {
		serverIDs = append(serverIDs, s.ID)
	}
	db.Model(&models.Node{}).
		Select("n.id as node_id, n.name as node_name, n.server_id, COALESCE(SUM(u.traffic_used), 0) as total").
		Joins("LEFT JOIN node_users nu ON nu.node_id = n.id").
		Joins("LEFT JOIN users u ON u.id = nu.user_id AND u.deleted_at IS NULL").
		Where("n.server_id IN ?", serverIDs).
		Group("n.id").
		Scan(&results)

	// 按服务器分组
	serverMap := make(map[uint]*serverTrafficGroup)
	var serverOrder []uint
	for _, server := range servers {
		group := &serverTrafficGroup{
			ServerID:   server.ID,
			ServerName: server.Name,
			Nodes:      make([]nodeTrafficItem, 0),
		}
		serverMap[server.ID] = group
		serverOrder = append(serverOrder, server.ID)
	}

	for _, r := range results {
		if g, ok := serverMap[r.ServerID]; ok {
			g.Nodes = append(g.Nodes, nodeTrafficItem{
				NodeID:   r.NodeID,
				NodeName: r.NodeName,
				DL:       r.Total, // Xray 不区分上下行，只存总流量
				UL:       0,
			})
		}
	}

	result := make([]serverTrafficGroup, 0, len(serverOrder))
	for _, sid := range serverOrder {
		result = append(result, *serverMap[sid])
	}

	c.JSON(200, result)
}
