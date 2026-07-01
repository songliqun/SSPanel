package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	"log"
	"sync"
	"time"

	"gorm.io/gorm"
)

// TrafficMonitor 后台流量监控器
type TrafficMonitor struct {
	interval time.Duration
	ticker   *time.Ticker
	done     chan struct{}

	// baselineMap: uuid -> 上次查询的累计流量（用于计算增量）
	mu          sync.RWMutex
	baselineMap map[string]int64

	// snapshotBaselineMap: nodeID -> 上次快照的累计流量（用于图表增量显示）
	snapMu            sync.RWMutex
	snapshotBaseline  map[uint]int64

	// userBaselineMap: email -> 上次 DB 的 traffic_used（用于超限检查时的增量累加）
	userMu          sync.RWMutex
	userBaselineMap map[string]int64
}

// StartTrafficMonitor 启动后台流量监控
// interval 为轮询间隔，默认 15 秒（利用长连接池，可以更高频率）
func StartTrafficMonitor(interval time.Duration) {
	if interval == 0 {
		interval = 15 * time.Second
	}

	monitor := &TrafficMonitor{
		interval:        interval,
		ticker:          time.NewTicker(interval),
		done:            make(chan struct{}),
		baselineMap:     make(map[string]int64),
		snapshotBaseline: make(map[uint]int64),
		userBaselineMap: make(map[string]int64),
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

// checkOnce 执行一次流量检查（增量计算模式）
func (m *TrafficMonitor) checkOnce() {
	db := database.GetDB()

	// 获取所有启用的服务
	var servers []models.Server
	db.Where("is_enabled = ?", true).Find(&servers)

	if len(servers) == 0 {
		return
	}

	// 从 Xray 拉取当前计数器值
	// uuidTraffic: uuid -> 当前累计流量（从 Xray 启动起）
	uuidTraffic := make(map[string]int64)
	// serverUUIDTraffic: serverID -> (uuid -> traffic) 用于快照
	serverUUIDTraffic := make(map[uint]map[string]int64)

	for _, server := range servers {
		cfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)

		client, err := GetClient(cfg)
		if err != nil {
			log.Printf("[TrafficMonitor] 服务 %s: 获取客户端失败: %v", server.Name, err)
			continue
		}

		trafficList, err := client.GetAllUserTraffic(false)
		if err != nil {
			log.Printf("[TrafficMonitor] 服务 %s: 获取流量失败: %v", server.Name, err)
			continue
		}

		serverUUIDTraffic[server.ID] = make(map[string]int64)
		for _, t := range trafficList {
			total := t.Up + t.Down
			serverUUIDTraffic[server.ID][t.Email] = total
			uuidTraffic[t.Email] += total
		}
	}

	// ===== 增量计算：uuid -> delta =====
	m.mu.Lock()
	uuidDeltas := make(map[string]int64) // uuid -> 本轮增量

	for uuid, current := range uuidTraffic {
		prev := m.baselineMap[uuid]
		delta := current - prev

		if delta < 0 {
			// Xray 重启导致计数器归零，忽略这次更新
			// 但更新 baseline 为当前值，避免后续持续误判
			m.baselineMap[uuid] = current
			continue
		}

		uuidDeltas[uuid] = delta
		m.baselineMap[uuid] = current
	}

	// 更新快照的增量数据
	for _, server := range servers {
		if traffic, ok := serverUUIDTraffic[server.ID]; ok {
			m.recordTrafficSnapshot(db, server, traffic)
		}
	}
	m.mu.Unlock()

	// 如果没有增量，跳过数据库操作
	if len(uuidDeltas) == 0 {
		return
	}

	// ===== 将 uuid 增量映射到用户 email，然后累加到数据库 =====
	type trafficUpdate struct {
		Email string
		Delta int64
	}

	// uuid -> NodeUser 映射
	var allNodeUsers []models.NodeUser
	db.Select("id", "email", "node_id", "enable", "user_id").Preload("User").Find(&allNodeUsers)

	uuidToEmail := make(map[string]map[string]bool) // uuid -> 该 uuid 关联的 email 集合
	for _, nu := range allNodeUsers {
		if nu.User == nil {
			continue
		}
		userUUID := nu.User.UUID
		if userUUID == "" {
			continue
		}
		if uuidToEmail[userUUID] == nil {
			uuidToEmail[userUUID] = make(map[string]bool)
		}
		uuidToEmail[userUUID][nu.Email] = true
	}

	// uuid 增量 -> email 增量
	emailDeltas := make(map[string]int64)
	for uuid, delta := range uuidDeltas {
		emails, ok := uuidToEmail[uuid]
		if !ok {
			continue
		}
		// 一个 uuid 可能关联多个 email（多 NodeUser），增量平分
		perEmail := delta / int64(len(emails))
		for email := range emails {
			emailDeltas[email] += perEmail
		}
	}

	// 累加增量到数据库
	if len(emailDeltas) == 0 {
		return
	}

	var updates []trafficUpdate
	for email, delta := range emailDeltas {
		if delta <= 0 {
			continue
		}
		updates = append(updates, trafficUpdate{Email: email, Delta: delta})
	}

	// 批量累加 + 更新用户基线
	for _, u := range updates {
		db.Exec("UPDATE users SET traffic_used = traffic_used + ? WHERE email = ?", u.Delta, u.Email)
		m.userMu.Lock()
		m.userBaselineMap[u.Email] += u.Delta
		m.userMu.Unlock()
		log.Printf("[TrafficMonitor] %s 增量: %s", u.Email, FormatTraffic(u.Delta))
	}

	// ===== 检查用户流量是否超限（使用 DB 中的最新值） =====
	var users []models.User
	db.Select("email", "traffic_limit", "traffic_used", "is_active").Find(&users)

	userLimitMap := make(map[string]int64)
	userActiveMap := make(map[string]bool)
	userCurrentMap := make(map[string]int64)

	for _, u := range users {
		userLimitMap[u.Email] = u.TrafficLimit
		userActiveMap[u.Email] = u.IsActive
		userCurrentMap[u.Email] = u.TrafficUsed
	}

	for _, u := range updates {
		limit := userLimitMap[u.Email]
		if limit <= 0 {
			continue
		}
		current := userCurrentMap[u.Email]
		if current > limit {
			m.handleOverLimit(db, u.Email, allNodeUsers)
		}
	}
}

// recordTrafficSnapshot 记录流量快照（累计值，前端计算差值显示图表）
func (m *TrafficMonitor) recordTrafficSnapshot(db *gorm.DB, server models.Server, uuidTraffic map[string]int64) {
	var nodes []models.Node
	db.Where("server_id = ?", server.ID).Find(&nodes)

	if len(nodes) == 0 {
		return
	}

	// uuid -> []nodeID 映射
	type nodeUserRecord struct {
		NodeID uint
		UserID uint
	}
	var nodeUsers []nodeUserRecord
	db.Table("node_users").
		Select("node_id, user_id").
		Where("node_id IN (?)", db.Table("nodes").Select("id").Where("server_id = ?", server.ID)).
		Find(&nodeUsers)

	var users []models.User
	db.Select("id", "uuid").Find(&users)
	userIDToUUID := make(map[uint]string)
	for _, u := range users {
		userIDToUUID[u.ID] = u.UUID
	}

	uuidToNodes := make(map[string][]uint)
	for _, nu := range nodeUsers {
		uuid := userIDToUUID[nu.UserID]
		if uuid != "" {
			uuidToNodes[uuid] = append(uuidToNodes[uuid], nu.NodeID)
		}
	}

	now := time.Now()
	nodeTraffic := make(map[uint]int64)

	// 根据 uuidTraffic 和 NodeUser 关联，计算每个节点的累计流量
	for uuid, traffic := range uuidTraffic {
		if nodeIDs, ok := uuidToNodes[uuid]; ok {
			perNodeTraffic := traffic / int64(len(nodeIDs))
			for _, nodeID := range nodeIDs {
				nodeTraffic[nodeID] += perNodeTraffic
			}
		}
	}

	// Xray 重启检测：如果节点流量大幅下降，跳过这次快照
	m.snapMu.Lock()
	for _, node := range nodes {
		traffic := nodeTraffic[node.ID]
		prev := m.snapshotBaseline[node.ID]
		if prev > 0 && traffic < prev/2 {
			// Xray 重启导致计数器归零，跳过
			m.snapshotBaseline[node.ID] = traffic
			continue
		}

		snapshot := models.TrafficSnapshot{
			ServerID:   server.ID,
			ServerName: server.Name,
			NodeID:     node.ID,
			NodeName:   node.Name,
			TotalDL:     traffic,
			TotalUL:     0,
			Timestamp:   now,
		}
		db.Create(&snapshot)
		m.snapshotBaseline[node.ID] = traffic
	}
	m.snapMu.Unlock()

	// 清理 24 小时前的旧快照
	db.Where("timestamp < ?", now.Add(-24*time.Hour)).Delete(&models.TrafficSnapshot{})
}

// handleOverLimit 处理超限用户（禁用 NodeUser + 从 Xray 移除）
func (m *TrafficMonitor) handleOverLimit(db *gorm.DB, email string, allNodeUsers []models.NodeUser) {
	// 找到该用户的所有启用的 NodeUser
	var enabledNUs []models.NodeUser
	for _, nu := range allNodeUsers {
		if nu.Email == email && nu.Enable {
			enabledNUs = append(enabledNUs, nu)
		}
	}

	if len(enabledNUs) == 0 {
		return // 已经全部禁用
	}

	var users []models.User
	db.Select("email", "is_active", "traffic_used", "traffic_limit").Where("email = ?", email).Find(&users)
	if len(users) == 0 || !users[0].IsActive {
		return
	}

	current := users[0].TrafficUsed
	limit := users[0].TrafficLimit

	log.Printf("[TrafficMonitor] 用户 %s 流量超限: %s / %s", email, FormatTraffic(current), FormatTraffic(limit))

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

		cfg := GetServerConfig(server.Host, server.XrayAPIPort, server.XrayAPIKey)

		client, err := GetClient(cfg)
		if err != nil {
			log.Printf("[TrafficMonitor] %s: 获取客户端失败: %v", server.Name, err)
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
	}
}
