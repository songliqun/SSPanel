package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"log"
	"time"
)

// TrafficMonitor 后台流量监控器
type TrafficMonitor struct {
	interval time.Duration
	ticker   *time.Ticker
	done     chan struct{}
}

// StartTrafficMonitor 启动后台流量监控
// interval 为轮询间隔，默认 60 秒
func StartTrafficMonitor(interval time.Duration) {
	if interval == 0 {
		interval = 60 * time.Second
	}

	monitor := &TrafficMonitor{
		interval: interval,
		ticker:   time.NewTicker(interval),
		done:     make(chan struct{}),
	}

	log.Printf("[TrafficMonitor] 已启动，轮询间隔 %v", interval)

	go func() {
		for {
			select {
			case <-monitor.done:
				monitor.ticker.Stop()
				log.Printf("[TrafficMonitor] 已停止")
				return
			case <-monitor.ticker.C:
				monitor.checkOnce()
			}
		}
	}()
}

// StopTrafficMonitor 停止监控
func StopTrafficMonitor(monitor *TrafficMonitor) {
	close(monitor.done)
}

// checkOnce 执行一次流量检查
func (m *TrafficMonitor) checkOnce() {
	db := database.GetDB()

	// 获取所有启用的服务
	var servers []models.Server
	db.Where("is_enabled = ?", true).Find(&servers)

	if len(servers) == 0 {
		return
	}

	// 汇总每个 uuid 的流量: uuid -> 总流量
	totalTraffic := make(map[string]int64)

	for _, server := range servers {
		apiConfig := XrayAPIConfig{
			Host:    server.Host,
			Port:    server.XrayAPIPort,
			Timeout: 30,
			APIKey:  server.XrayAPIKey,
		}

		client, err := NewXrayAPIClient(apiConfig)
		if err != nil {
			log.Printf("[TrafficMonitor] 服务 %s: 创建客户端失败: %v", server.Name, err)
			continue
		}

		trafficList, err := client.GetAllUserTraffic(false)
		client.Close()
		if err != nil {
			log.Printf("[TrafficMonitor] 服务 %s: 获取流量失败: %v", server.Name, err)
			continue
		}

		// 累加流量（Xray 返回的 email 字段实际上是我们的 UUID）
		for _, t := range trafficList {
			totalTraffic[t.Email] += t.Up + t.Down
		}
	}

	// 获取所有用户及其流量限制
	var users []models.User
	db.Select("id", "email", "traffic_limit", "is_active").Find(&users)

	userLimitMap := make(map[string]int64)  // email -> trafficLimit
	userActiveMap := make(map[string]bool)  // email -> isActive

	for _, u := range users {
		userLimitMap[u.Email] = u.TrafficLimit
		userActiveMap[u.Email] = u.IsActive
	}

	// 获取所有 NodeUser: userUUID -> {email, node_id, enable, user}
	var allNodeUsers []models.NodeUser
	db.Select("id", "email", "node_id", "enable", "user_id").Preload("User").Find(&allNodeUsers)

	// userUUID -> NodeUser 映射（UUID 从 User 表获取）
	nuMap := make(map[string]models.NodeUser)

	for _, nu := range allNodeUsers {
		userUUID := ""
		if nu.User != nil {
			userUUID = nu.User.UUID
		}
		if userUUID != "" {
			nuMap[userUUID] = nu
		}
	}

	// 按用户邮箱汇总流量
	userTraffic := make(map[string]int64) // email -> 总流量
	for uuid, total := range totalTraffic {
		if nu, ok := nuMap[uuid]; ok {
			userTraffic[nu.Email] += total
		}
	}

	// 将计算出的流量更新到用户表
	for email, total := range userTraffic {
		db.Model(&models.User{}).Where("email = ?", email).Update("traffic_used", total)
	}
	// 对于有 Xray 记录但不在 NodeUser 中的用户，也尝试更新
	// （避免残留数据导致问题，跳过不在数据库中的用户）

	// 检查每个用户是否超限
	overLimitUsers := make(map[string]bool) // email -> isOverLimit

	for email, total := range userTraffic {
		limit := userLimitMap[email]
		if limit <= 0 {
			continue // 无限制
		}
		if total > limit {
			overLimitUsers[email] = true
			log.Printf("[TrafficMonitor] 用户 %s 流量超限: %s / %s",
				email,
				FormatTraffic(total),
				FormatTraffic(limit))
		}
	}

	// 对超限用户：禁用 NodeUser + 从 Xray 移除
	for email := range overLimitUsers {
		if !userActiveMap[email] {
			continue // 已禁用的用户跳过
		}

		// 找到该用户的所有启用的 NodeUser
		var enabledNUs []models.NodeUser
		for _, nu := range allNodeUsers {
			if nu.Email == email && nu.Enable {
				enabledNUs = append(enabledNUs, nu)
			}
		}

		for _, nu := range enabledNUs {
			// 禁用 NodeUser
			db.Model(&models.NodeUser{}).Where("id = ?", nu.ID).Update("enable", false)

			// 从 Xray 移除
			var node models.Node
			db.First(&node, nu.NodeID)
			if node.ServerID == 0 {
				continue
			}

			var server models.Server
			db.First(&server, node.ServerID)

			apiConfig := XrayAPIConfig{
				Host:    server.Host,
				Port:    server.XrayAPIPort,
				Timeout: 30,
				APIKey:  server.XrayAPIKey,
			}

			client, err := NewXrayAPIClient(apiConfig)
			if err != nil {
				log.Printf("[TrafficMonitor] %s: 创建客户端失败: %v", server.Name, err)
				continue
			}

			inboundTag := nodeToInboundTag(node)
				userUUID := ""
				if nu.User != nil {
					userUUID = nu.User.UUID
				}
			if err := client.AlterInboundRemoveUser(inboundTag, userUUID); err != nil {
				log.Printf("[TrafficMonitor] 从 Xray 移除 %s@%s 失败: %v", email, inboundTag, err)
			} else {
				log.Printf("[TrafficMonitor] 已从 Xray 移除超限用户 %s@%s", email, inboundTag)
			}
			client.Close()
		}
	}
}
