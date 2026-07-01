package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"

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

func (s *StatsService) GetTrafficStats(c *gin.Context) {
	db := database.GetDB()
	var stats []models.TrafficStat
	db.Order("date desc").Limit(30).Find(&stats)

	c.JSON(200, stats)
}

func (s *StatsService) GetRecentLogs(c *gin.Context) {
	db := database.GetDB()
	var logs []models.OperationLog
	db.Order("created_at desc").Limit(20).Find(&logs)

	c.JSON(200, logs)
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
	since := now.Add(-24 * time.Hour)

	// 查询最近24小时按1分钟聚合的流量快照
	var snapshots []models.TrafficSnapshot
	db.Where("timestamp >= ?", since).Order("timestamp asc").Find(&snapshots)

	if len(snapshots) == 0 {
		c.JSON(200, gin.H{"series": []gin.H{}})
		return
	}

	// 按节点分组
	type seriesPoint struct {
		Time    string `json:"time"`
		Traffic int64  `json:"traffic"`
	}
	type seriesGroup struct {
		NodeID   uint          `json:"nodeId"`
		NodeName string        `json:"nodeName"`
		Server   string        `json:"server"`
		Data     []seriesPoint `json:"data"`
	}

	groupMap := make(map[string]*seriesGroup) // nodeName -> group
	var groupKeys []string                     // 保持顺序
	for _, s := range snapshots {
		key := s.NodeName
		if g, ok := groupMap[key]; !ok {
			g = &seriesGroup{
				NodeID:   s.NodeID,
				NodeName: s.NodeName,
				Server:   s.ServerName,
				Data:     make([]seriesPoint, 0),
			}
			groupMap[key] = g
			groupKeys = append(groupKeys, key)
		}
		groupMap[key].Data = append(groupMap[key].Data, seriesPoint{
			Time:    s.Timestamp.Format("01-02 15:04"),
			Traffic: s.TotalDL + s.TotalUL,
		})
	}

	// 将累计流量转换为单位时间内的流量增量（差值），使图表有升有降
	// 注意：从后往前计算，避免前面的值被修改后影响后续计算
	// 如果 Xray 重启导致计数器归零，差值为负，钳位为 0
	for _, key := range groupKeys {
		g := groupMap[key]
		for i := len(g.Data) - 1; i > 0; i-- {
			delta := g.Data[i].Traffic - g.Data[i-1].Traffic
			if delta < 0 {
				delta = 0 // Xray 重启导致计数器归零，不显示负值
			}
			g.Data[i].Traffic = delta
		}
		if len(g.Data) > 0 {
			g.Data[0].Traffic = 0
		}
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

	// 按服务器聚合24小时内的流量快照增量
	type snapshotAgg struct {
		ServerID uint
		MinTotal int64
		MaxTotal int64
	}
	aggMap := make(map[uint]*snapshotAgg)

	var snapshots []models.TrafficSnapshot
	db.Where("timestamp >= ?", since).Find(&snapshots)

	for _, snap := range snapshots {
		total := snap.TotalDL + snap.TotalUL
		if agg, ok := aggMap[snap.ServerID]; ok {
			if total < agg.MinTotal {
				agg.MinTotal = total
			}
			if total > agg.MaxTotal {
				agg.MaxTotal = total
			}
		} else {
			aggMap[snap.ServerID] = &snapshotAgg{
				ServerID: snap.ServerID,
				MinTotal: total,
				MaxTotal: total,
			}
		}
	}

	result := make([]serverTraffic24h, 0, len(servers))
	for _, server := range servers {
		traffic := int64(0)
		if agg, ok := aggMap[server.ID]; ok {
			delta := agg.MaxTotal - agg.MinTotal
			if delta < 0 {
				delta = 0
			}
			traffic = delta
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

	result := make([]serverTrafficGroup, 0)

	for _, server := range servers {
		// 查询该服务器下所有节点
		var nodes []models.Node
		db.Where("server_id = ?", server.ID).Find(&nodes)

		group := serverTrafficGroup{
			ServerID:   server.ID,
			ServerName: server.Name,
			Nodes:      make([]nodeTrafficItem, 0),
		}

		for _, node := range nodes {
			// 通过 NodeUser 找到该节点下所有用户，聚合 User.TrafficUsed
			var totalTraffic int64
			type trafficResult struct {
				Total int64
			}
			var res trafficResult
			db.Model(&models.NodeUser{}).
				Select("COALESCE(SUM(u.traffic_used), 0) as total").
				Joins("INNER JOIN users u ON u.id = node_users.user_id AND u.deleted_at IS NULL").
				Where("node_users.node_id = ?", node.ID).
				Scan(&res)
			totalTraffic = res.Total

			group.Nodes = append(group.Nodes, nodeTrafficItem{
				NodeID:   node.ID,
				NodeName: node.Name,
				DL:       totalTraffic, // Xray 不区分上下行，只存总流量
				UL:       0,
			})
		}

		result = append(result, group)
	}

	c.JSON(200, result)
}
