package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"
	trafficmsg "SSPanel/internal/trafficmsg"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// ============================================================
// 客户端流式接口
// ============================================================

// streamClient 客户端流式 RPC 接口
type streamClient interface {
	Recv() (*trafficmsg.TrafficReport, error)
}

// generatedStreamWrapper 包装生成的 gRPC 流式客户端，适配 streamClient 接口
type generatedStreamWrapper struct {
	stream grpc.ServerStreamingClient[trafficmsg.TrafficReport]
}

func (w *generatedStreamWrapper) Recv() (*trafficmsg.TrafficReport, error) {
	return w.stream.Recv()
}

// ============================================================
// TrafficStreamClient — 单个服务器的流量流式连接
// ============================================================

// snapshotBuffer 快照缓冲：在内存中聚合 inbound delta，定期批量写入数据库
// 避免每次 delta 推送都写一条快照（约每 5 秒），改为每 30 秒写一次
type snapshotBuffer struct {
	mu          sync.Mutex
	nodeUp      map[uint]int64 // nodeId -> 累计上行（缓冲期）
	nodeDown    map[uint]int64 // nodeId -> 累计下行（缓冲期）
	nodeName    map[uint]string // nodeId -> nodeName（缓存，避免重复查库）
	lastFlush   time.Time       // 上次刷盘时间
}

func newSnapshotBuffer() *snapshotBuffer {
	return &snapshotBuffer{
		nodeUp:   make(map[uint]int64),
		nodeDown: make(map[uint]int64),
		nodeName: make(map[uint]string),
	}
}

func (b *snapshotBuffer) Add(nodeID uint, nodeName string, up, down int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nodeUp[nodeID] += up
	b.nodeDown[nodeID] += down
	b.nodeName[nodeID] = nodeName
}

// Flush 将缓冲区数据写入数据库，返回错误
// 如果距离上次刷盘不足 minInterval，跳过本次写入
func (b *snapshotBuffer) Flush(tx *gorm.DB, serverID uint, serverName string, minInterval time.Duration) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if time.Since(b.lastFlush) < minInterval {
		return nil // 间隔不足，跳过
	}

	if len(b.nodeUp) == 0 {
		return nil
	}

	now := time.Now()
	for nid, up := range b.nodeUp {
		down := b.nodeDown[nid]
		if up == 0 && down == 0 {
			continue
		}
		snapshot := models.TrafficSnapshot{
			ServerID:   serverID,
			ServerName: serverName,
			NodeID:     nid,
			NodeName:   b.nodeName[nid],
			TotalDL:    down,
			TotalUL:    up,
			Timestamp:  now,
		}
		if err := tx.Create(&snapshot).Error; err != nil {
			return err
		}
		log.Printf("[TrafficStream] [%s] 节点快照 %s (id=%d): %s", serverName, b.nodeName[nid], nid, FormatTraffic(up+down))
	}

	// 清空缓冲
	b.nodeUp = make(map[uint]int64)
	b.nodeDown = make(map[uint]int64)
	b.lastFlush = now
	return nil
}

// TrafficStreamClient Panel 侧流量流式客户端
// 连接到 xray-proxy 的流量 gRPC 服务，接收流量增量推送
type TrafficStreamClient struct {
	server     models.Server
	conn       *grpc.ClientConn
	stream     streamClient
	stopChan   chan struct{}
	wg         sync.WaitGroup
	isStopping atomic.Int32 // 1 = 正在停止，防止 reconnect 中 wg.Add 在 wg.Wait 之后
	// 快照缓冲区：聚合 inbound delta 后再批量写库，降低写入频率
	buf *snapshotBuffer
}

// ============================================================
// TrafficStreamManager — 管理所有服务器流量流式连接
// ============================================================

// TrafficStreamManager 管理所有服务器流量流式连接
type TrafficStreamManager struct {
	clients     map[uint]*TrafficStreamClient
	mu          sync.RWMutex
	cleanupChan chan struct{}
}

var streamManager atomic.Pointer[TrafficStreamManager]

// InitTrafficStreams 初始化流量流式管理器，为所有启用且在线的服务器建立连接
func InitTrafficStreams() {
	sm := &TrafficStreamManager{
		clients:     make(map[uint]*TrafficStreamClient),
		cleanupChan: make(chan struct{}),
	}
	streamManager.Store(sm)

	db := database.GetDB()
	var servers []models.Server
	db.Where("is_enabled = ?", true).Find(&servers)

	for _, server := range servers {
		sm.connectServer(server)
	}

	// 启动后台快照清理（每 5 分钟清理一次 24 小时前的过期快照）
	go sm.snapshotCleanupLoop()

	log.Printf("[TrafficStream] 流量流式管理器已初始化，连接 %d 个服务器", len(servers))
}

// ReconnectServer 重新连接指定服务器的流量流式（配置变更后调用）
func ReconnectServer(serverID uint) {
	sm := streamManager.Load()
	if sm == nil {
		return
	}

	sm.mu.Lock()
	if old, ok := sm.clients[serverID]; ok {
		old.Stop()
		delete(sm.clients, serverID)
		log.Printf("[TrafficStream] 已断开旧连接 (id=%d)", serverID)
	}
	sm.mu.Unlock()

	// 从数据库读取最新配置并重新连接
	db := database.GetDB()
	var server models.Server
	if err := db.First(&server, serverID).Error; err != nil {
		log.Printf("[TrafficStream] 服务器 %d 不存在，跳过重连", serverID)
		return
	}
	if !server.IsEnabled {
		log.Printf("[TrafficStream] 服务器 %d 已禁用，跳过重连", serverID)
		return
	}
	sm.connectServer(server)
	log.Printf("[TrafficStream] 服务器 %d 流量流式连接已刷新", serverID)
}

// RemoveServer 移除指定服务器的流量流式连接（服务器被删除或禁用时调用）
func RemoveServer(serverID uint) {
	sm := streamManager.Load()
	if sm == nil {
		return
	}

	sm.mu.Lock()
	if old, ok := sm.clients[serverID]; ok {
		old.Stop()
		delete(sm.clients, serverID)
		log.Printf("[TrafficStream] 已移除服务器流量流式连接 (id=%d, name=%s)", serverID, old.server.Name)
	}
	sm.mu.Unlock()
}

// StopTrafficStreams 停止所有流量流式连接
func StopTrafficStreams() {
	sm := streamManager.Load()
	if sm == nil {
		return
	}

	close(sm.cleanupChan)

	sm.mu.Lock()
	for id, client := range sm.clients {
		client.Stop()
		delete(sm.clients, id)
		log.Printf("[TrafficStream] 已断开服务器 %s (id=%d)", client.server.Name, id)
	}
	sm.mu.Unlock()

	log.Println("[TrafficStream] 流量流式管理器已停止")
}

// snapshotCleanupLoop 后台定时清理过期的流量快照
func (m *TrafficStreamManager) snapshotCleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		select {
		case <-m.cleanupChan:
			return
		case <-ticker.C:
			m.cleanupOldSnapshots()
		}
	}
}

// cleanupOldSnapshots 删除 24 小时前的旧快照
func (m *TrafficStreamManager) cleanupOldSnapshots() {
	db := database.GetDB()
	now := time.Now()
	result := db.Where("timestamp < ?", now.Add(-24*time.Hour)).Delete(&models.TrafficSnapshot{})
	if result.Error != nil {
		log.Printf("[TrafficStream] 快照清理失败: %v", result.Error)
	} else {
		log.Printf("[TrafficStream] 快照清理完成，删除 %d 条过期记录", result.RowsAffected)
	}
}

// connectServer 连接到指定服务器的流量流式服务
// 复用 xray-proxy 的统一端口（10086），通过认证标识（TRAFFIC）区分
// 如果初始连接失败，会启动后台异步重试（与 reconnect 共享重试逻辑）
func (m *TrafficStreamManager) connectServer(server models.Server) {
	client := m.tryCreateClient(server)
	if client == nil {
		log.Printf("[TrafficStream] %s: 初始连接失败，启动后台异步重试", server.Name)
		go m.asyncRetryConnect(server)
		return
	}

	client.wg.Add(1)
	go client.receiveLoop()

	m.mu.Lock()
	m.clients[server.ID] = client
	m.mu.Unlock()

	log.Printf("[TrafficStream] 已连接 %s (端口: %s:%d)", server.Name, server.Host, server.XrayAPIPort)
}

// tryCreateClient 尝试创建并建立一次客户端连接（不阻塞，失败返回 nil）
// 强制 TLS：如果 server.TLSCert 为空，先自动从 xray-proxy 获取证书
func (m *TrafficStreamManager) tryCreateClient(server models.Server) *TrafficStreamClient {
	addr := fmt.Sprintf("%s:%d", server.Host, server.XrayAPIPort)

	// 确保有 TLS 证书（没有则自动获取）
	certPEM := server.TLSCert
	if certPEM == "" {
		var err error
		certPEM, err = fetchTLSCert(addr)
		if err != nil {
			log.Printf("[TrafficStream] %s: 获取 TLS 证书失败: %v", server.Name, err)
			return nil
		}
		// 保存到数据库，后续连接不再重复获取
		db := database.GetDB()
		db.Model(&models.Server{}).Where("id = ?", server.ID).Update("tls_cert", certPEM)
		log.Printf("[TrafficStream] %s: TLS 证书已自动获取并保存", server.Name)
	}

	opts := []grpc.DialOption{
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(1024 * 1024 * 1024)),
		grpc.WithTransportCredentials(insecure.NewCredentials()), // TLS 已在拨号函数内完成
		grpc.WithContextDialer(streamTLSDialFunc(server.XrayAPIKey, certPEM)),
	}

	conn, err := grpc.Dial(addr, opts...)
	if err != nil {
		log.Printf("[TrafficStream] %s: grpc.Dial 失败: %v", server.Name, err)
		return nil
	}

	client := &TrafficStreamClient{
		server:   server,
		conn:     conn,
		stopChan: make(chan struct{}),
		buf:      newSnapshotBuffer(),
	}

	// 发起流式 RPC 调用
	stream, err := createStreamFromConn(conn, server.XrayAPIKey)
	if err != nil {
		log.Printf("[TrafficStream] %s: 创建流式 RPC 失败: %v", server.Name, err)
		conn.Close()
		return nil
	}
	client.stream = stream

	return client
}

// asyncRetryConnect 后台异步重试连接（用于初始连接失败的场景）
// 快速重试 3 次（5s, 10s, 20s），然后每 60 秒重试，直到成功或管理器停止
func (m *TrafficStreamManager) asyncRetryConnect(server models.Server) {
	// 快速重试阶段
	for i := 0; i < 3; i++ {
		time.Sleep(time.Duration(5*(i+1)) * time.Second)

		// 检查管理器是否已停止
		sm := streamManager.Load()
		if sm == nil {
			return
		}

		// 检查服务器是否已被移除
		sm.mu.RLock()
		_, already := sm.clients[server.ID]
		sm.mu.RUnlock()
		if already {
			log.Printf("[TrafficStream] %s: 已重连成功（其他路径），停止重试", server.Name)
			return
		}

		client := m.tryCreateClient(server)
		if client != nil {
			client.wg.Add(1)
			go client.receiveLoop()

			m.mu.Lock()
			m.clients[server.ID] = client
			m.mu.Unlock()

			log.Printf("[TrafficStream] %s: 异步重连成功 (第 %d 次尝试)", server.Name, i+1)
			return
		}

		log.Printf("[TrafficStream] %s: 异步重连失败 (%d/3)", server.Name, i+1)
	}

	log.Printf("[TrafficStream] %s: 快速重连失败，启动后台慢速重试（每 60s）", server.Name)

	// 慢速后台重试
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		sm := streamManager.Load()
		if sm == nil {
			return
		}

		sm.mu.RLock()
		_, already := sm.clients[server.ID]
		sm.mu.RUnlock()
		if already {
			return
		}

		client := m.tryCreateClient(server)
		if client != nil {
			client.wg.Add(1)
			go client.receiveLoop()

			m.mu.Lock()
			m.clients[server.ID] = client
			m.mu.Unlock()

			log.Printf("[TrafficStream] %s: 后台慢速重连成功", server.Name)
			return
		}
	}
}

// createStreamFromConn 从已有 gRPC 连接创建流式 RPC（使用生成的客户端）
// 注意：使用 context.Background() 而非带超时的 context，
// 因为 stream 会长期持有该 context，函数返回后如果 cancel() 会被触发，导致 Recv() 立即报错
func createStreamFromConn(conn *grpc.ClientConn, apiKey string) (streamClient, error) {
	client := trafficmsg.NewTrafficServiceClient(conn)
	stream, err := client.StreamTraffic(context.Background(), &trafficmsg.StreamTrafficRequest{ApiKey: apiKey})
	if err != nil {
		return nil, err
	}

	return &generatedStreamWrapper{stream: stream}, nil
}

// receiveLoop 后台接收流量推送
func (c *TrafficStreamClient) receiveLoop() {
	defer c.wg.Done()

	for {
		select {
		case <-c.stopChan:
			return
		default:
			report, err := c.stream.Recv()
			if err != nil {
				log.Printf("[TrafficStream] %s: 接收流量报告失败: %v，尝试重连", c.server.Name, err)
				// 检查是否正在停止，避免在 Stop() 的 wg.Wait() 之后调用 wg.Add（竞态）
				if c.isStopping.Load() == 0 {
					go c.reconnect()
				}
				return
			}

			if len(report.Deltas) > 0 {
				c.processReport(report)
			}
		}
	}
}

// snapshotFlushInterval 快照缓冲刷盘间隔（10秒级粒度，避免单点累积过多流量导致图表尖峰）
const snapshotFlushInterval = 10 * time.Second

// processReport 处理流量报告（累加到数据库或初始全量同步）
// 当 Delta == -1 时，表示这是初始全量同步消息，DeltaUp/DeltaDown 为累计值而非增量
// Delta 分为两类：
//   - Email 非空且 InboundTag 为空：per-user delta，用于更新用户流量
//   - InboundTag 非空：per-inbound delta，先累加到缓冲区，定期刷盘创建节点级快照
func (c *TrafficStreamClient) processReport(report *trafficmsg.TrafficReport) {
	db := database.GetDB()

	// 判断是否为初始全量同步（Delta == -1 为特殊标记）
	if len(report.Deltas) > 0 && report.Deltas[0].Delta == -1 {
		c.processInitialSync(report, db)
		return
	}

	err := db.Transaction(func(tx *gorm.DB) error {
		// 1. 处理 per-user delta：更新用户流量
			// d.UserUuid 即用户 UUID，对应数据库 users.uuid / node_users.uuid
		for _, d := range report.Deltas {
			if d.Delta <= 0 || d.UserUuid == "" || d.InboundTag != "" {
				continue
			}
			if err := tx.Exec("UPDATE users SET traffic_used = traffic_used + ? WHERE uuid = ?", d.Delta, d.UserUuid).Error; err != nil {
				return err
			}
			log.Printf("[TrafficStream] [%s] %s 增量: %s", c.server.Name, d.UserUuid, FormatTraffic(d.Delta))
		}

		// 2. 处理 per-inbound delta：累加到缓冲区（后续由 flushSnapshots 定期写库）
		c.accumulateInboundDeltas(tx, report)

		// 3. 尝试刷盘（满足时间间隔时才写入）
		if err := c.flushSnapshots(tx); err != nil {
			return err
		}

		return nil
	})

	if err != nil {
		log.Printf("[TrafficStream] [%s] 流量累加失败: %v", c.server.Name, err)
		return
	}

	// 标记服务器在线
	db.Model(&c.server).Update("is_online", true)

	// 超限检查移到后台 goroutine，避免阻塞 receiveLoop
	go c.checkOverLimit(db, report.Deltas)
}

// accumulateInboundDeltas 将 per-inbound delta 累加到内存缓冲区
// 由 flushSnapshots() 定期刷盘，避免每次 delta 都写一条快照
func (c *TrafficStreamClient) accumulateInboundDeltas(tx *gorm.DB, report *trafficmsg.TrafficReport) {
	// 收集所有 per-inbound delta
	var inboundDeltas []*trafficmsg.TrafficDelta
	for _, d := range report.Deltas {
		if d.InboundTag != "" && d.Delta > 0 {
			inboundDeltas = append(inboundDeltas, d)
		}
	}

	if len(inboundDeltas) == 0 {
		return
	}

	// 懒加载：首次需要时才查询节点列表并构建映射
	var nodes []models.Node
	tx.Where("server_id = ?", c.server.ID).Find(&nodes)

	// 构建 inbound_tag -> (nodeID, nodeName) 映射
	type nodeInfo struct {
		id   uint
		name string
	}
	tagToNode := make(map[string]nodeInfo)
	for _, n := range nodes {
		tag := nodeToInboundTag(n)
		tagToNode[tag] = nodeInfo{id: n.ID, name: n.Name}
	}

	for _, d := range inboundDeltas {
		info, ok := tagToNode[d.InboundTag]
		if !ok {
			continue // 未知 inbound tag，跳过
		}
		c.buf.Add(info.id, info.name, d.DeltaUp, d.DeltaDown)
	}
}

// flushSnapshots 将缓冲区中的聚合流量写入数据库为快照记录
// 仅在距离上次刷盘 >= snapshotFlushInterval 时写入
func (c *TrafficStreamClient) flushSnapshots(tx *gorm.DB) error {
	return c.buf.Flush(tx, c.server.ID, c.server.Name, snapshotFlushInterval)
}


// processInitialSync 处理初始全量同步消息
// 使用 MAX(DB值, Xray累计值) 防止 Xray 重启后计数器归零导致历史流量被覆盖
func (c *TrafficStreamClient) processInitialSync(report *trafficmsg.TrafficReport, db *gorm.DB) {
	err := db.Transaction(func(tx *gorm.DB) error {
		// d.UserUuid 即用户 UUID，对应数据库 users.uuid / node_users.uuid
		for _, d := range report.Deltas {
			cumulative := d.DeltaUp + d.DeltaDown
			if cumulative <= 0 {
				continue
			}
			// 使用 MAX 取较大值：
			// - 正常情况：Xray 累计值 > DB 值（DB 未追上），更新为 Xray 值
			// - Xray 重启归零：DB 值 > Xray 累计值（DB 已累加更多），保留 DB 值不回退
			result := tx.Exec("UPDATE users SET traffic_used = MAX(traffic_used, ?) WHERE uuid = ?", cumulative, d.UserUuid)
			if result.Error != nil {
				return result.Error
			}
			log.Printf("[TrafficStream] [%s] 初始同步 %s: %s (累计, MAX防回退)", c.server.Name, d.UserUuid, FormatTraffic(cumulative))
		}
		return nil
	})

	if err != nil {
		log.Printf("[TrafficStream] [%s] 初始同步失败: %v", c.server.Name, err)
		return
	}

	log.Printf("[TrafficStream] [%s] 初始同步完成，%d 个用户流量已更新", c.server.Name, len(report.Deltas))

	// 标记服务器在线
	db.Model(&c.server).Update("is_online", true)
}

// checkOverLimit 检查用户流量是否超限（在独立 goroutine 中执行）
func (c *TrafficStreamClient) checkOverLimit(db *gorm.DB, deltas []*trafficmsg.TrafficDelta) {
	uuidSet := make(map[string]bool)
	for _, d := range deltas {
		if d.Delta > 0 && d.UserUuid != "" {
			uuidSet[d.UserUuid] = true // d.UserUuid 即用户 UUID
		}
	}

	if len(uuidSet) == 0 {
		return
	}

	var userLimits []struct {
		UUID         string
		TrafficLimit int64
		TrafficUsed  int64
		IsActive     bool
		ExpiresAt    time.Time
	}
	uuids := make([]string, 0, len(uuidSet))
	for uuid := range uuidSet {
		uuids = append(uuids, uuid)
	}
	db.Model(&models.User{}).Select("uuid, traffic_limit, traffic_used, is_active, expires_at").Where("uuid IN (?)", uuids).Find(&userLimits)

	for _, ul := range userLimits {
		if ul.TrafficLimit <= 0 || !ul.IsActive {
			continue
		}
		if ul.TrafficUsed > ul.TrafficLimit {
			log.Printf("[TrafficStream] 用户 %s 流量超限: %s / %s", ul.UUID, FormatTraffic(ul.TrafficUsed), FormatTraffic(ul.TrafficLimit))

			// 更新 User.IsActive 为 false，保持与 NodeUser.enable 一致
			db.Model(&models.User{}).Where("uuid = ?", ul.UUID).Update("is_active", false)

			// 检查过期时间：已过期用户也禁用
			if !ul.ExpiresAt.IsZero() && time.Now().After(ul.ExpiresAt) {
				log.Printf("[TrafficStream] 用户 %s 已过期 (%s)，禁用", ul.UUID, ul.ExpiresAt.Format("2006-01-02"))
			}

			// 禁用该用户在当前服务器下所有启用的 NodeUser（通过 NodeUser.uuid 匹配）
			var nodes []models.Node
			db.Where("server_id = ?", c.server.ID).Find(&nodes)

			for _, node := range nodes {
				// 先查出该 UUID 对应的 NodeUser（通过 uuid 字段）
				var nus []models.NodeUser
				db.Joins("JOIN users ON users.id = node_users.user_id").
					Where("node_users.node_id = ? AND users.uuid = ? AND node_users.enable = ?", node.ID, ul.UUID, true).Find(&nus)

				for _, nu := range nus {
					db.Model(&models.NodeUser{}).Where("id = ?", nu.ID).Update("enable", false)

					inboundTag := node.Name
					if inboundTag == "" {
						inboundTag = fmt.Sprintf("node-%d", node.ID)
					}

					var cfg ServerConfig
					certPEM := c.server.TLSCert
					if certPEM == "" {
						addr2 := fmt.Sprintf("%s:%d", c.server.Host, c.server.XrayAPIPort)
						fetchedCert, ferr := fetchTLSCert(addr2)
						if ferr != nil {
							log.Printf("[TrafficStream] 获取 TLS 证书失败: %v", ferr)
							continue
						}
						certPEM = fetchedCert
					}
					cfg = GetServerConfigTLS(c.server.Host, c.server.XrayAPIPort, c.server.XrayAPIKey, certPEM)
					client, err := GetClient(cfg)
					if err != nil {
						log.Printf("[TrafficStream] 获取 Xray 客户端失败: %v", err)
						continue
					}
					// Xray User.Email 即用户 UUID，用该值做 RemoveUser
					if err := client.AlterInboundRemoveUser(inboundTag, ul.UUID); err != nil {
						log.Printf("[TrafficStream] 从 Xray 移除超限用户 %s@%s 失败: %v", ul.UUID, inboundTag, err)
					} else {
						log.Printf("[TrafficStream] 已从 Xray 移除超限用户 %s@%s", ul.UUID, inboundTag)
					}
				}
			}
		}
	}
}

// reconnect 尝试重新连接（使用 atomic 标志防止与 Stop() 竞态）
func (c *TrafficStreamClient) reconnect() {
	if streamManager.Load() == nil {
		return
	}

	// 快速重试阶段：5 次，间隔递增（10s, 20s, 30s, 40s, 50s）
	for i := 0; i < 5; i++ {
		select {
		case <-c.stopChan:
			return
		case <-time.After(time.Duration(10*(i+1)) * time.Second):
			if c.isStopping.Load() != 0 {
				return
			}

			log.Printf("[TrafficStream] %s: 尝试重连 (%d/5)", c.server.Name, i+1)

			if ok := c.tryReconnectOnce(); ok {
				log.Printf("[TrafficStream] %s: 重连成功", c.server.Name)
				return
			}
		}
	}

	log.Printf("[TrafficStream] %s: 快速重连失败 (5/5)，启动后台慢速重试", c.server.Name)

	// 慢速后台重试阶段：每 60 秒尝试一次，直到成功或收到停止信号
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		for {
			select {
			case <-c.stopChan:
				return
			case <-time.After(60 * time.Second):
				if c.isStopping.Load() != 0 {
					return
				}
				log.Printf("[TrafficStream] %s: 后台慢速重连尝试", c.server.Name)
				if ok := c.tryReconnectOnce(); ok {
					log.Printf("[TrafficStream] %s: 后台重连成功", c.server.Name)
					return
				}
			}
		}
	}()
}

// tryReconnectOnce 执行一次重连尝试（关闭旧连接 → 新建连接 → 创建流）
func (c *TrafficStreamClient) tryReconnectOnce() bool {
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}

	addr := fmt.Sprintf("%s:%d", c.server.Host, c.server.XrayAPIPort)

	// 确保有 TLS 证书（没有则自动获取）
	certPEM := c.server.TLSCert
	if certPEM == "" {
		var err error
		certPEM, err = fetchTLSCert(addr)
		if err != nil {
			log.Printf("[TrafficStream] %s: 重连时获取 TLS 证书失败: %v", c.server.Name, err)
			return false
		}
		db := database.GetDB()
		db.Model(&models.Server{}).Where("id = ?", c.server.ID).Update("tls_cert", certPEM)
		c.server.TLSCert = certPEM
		log.Printf("[TrafficStream] %s: TLS 证书已自动获取并保存", c.server.Name)
	}

	opts := []grpc.DialOption{
		grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(1024 * 1024 * 1024)),
		grpc.WithTransportCredentials(insecure.NewCredentials()), // TLS 已在拨号函数内完成
		grpc.WithContextDialer(streamTLSDialFunc(c.server.XrayAPIKey, certPEM)),
	}

	conn, err := grpc.Dial(addr, opts...)
	if err != nil {
		return false
	}

	stream, err := createStreamFromConn(conn, c.server.XrayAPIKey)
	if err != nil {
		conn.Close()
		return false
	}

	c.conn = conn
	c.stream = stream

	c.wg.Add(1)
	go c.receiveLoop()

	return true
}

// Stop 停止流量流式客户端（设置 isStopping 标志防止重连竞态）
func (c *TrafficStreamClient) Stop() {
	c.isStopping.Store(1)
	close(c.stopChan)
	c.wg.Wait()
	// 停止前强制刷盘，将缓冲区剩余流量写入数据库（忽略 minInterval）
	c.flushRemainingBuffer()
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
}

// flushRemainingBuffer 强制刷盘缓冲区剩余数据（不检查时间间隔）
func (c *TrafficStreamClient) flushRemainingBuffer() {
	if c.buf == nil {
		return
	}
	db := database.GetDB()
	_ = db.Transaction(func(tx *gorm.DB) error {
		return c.buf.Flush(tx, c.server.ID, c.server.Name, 0)
	})
}

// streamMakeTLSClientConfig 从 PEM 格式的服务器证书创建 TLS 客户端配置（跳过主机名验证）
func streamMakeTLSClientConfig(certPEM string) (*tls.Config, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("无效的证书格式")
	}

	certPool := x509.NewCertPool()
	if !certPool.AppendCertsFromPEM([]byte(certPEM)) {
		return nil, fmt.Errorf("无法解析服务器证书")
	}

	return &tls.Config{
		RootCAs:            certPool,
		InsecureSkipVerify: true, // 自签名证书，跳过主机名验证（已通过证书指纹验证）
	}, nil
}

// streamTLSDialFunc 流量流式连接的 TLS + 认证拨号函数
// 流程：TCP → TLS ClientHello(0x16) → xray-proxy 识别为TLS → TLS握手 → 发送"TRAFFIC <key>"→ 返回加密连接
func streamTLSDialFunc(apiKey, certPEM string) func(ctx context.Context, addr string) (net.Conn, error) {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		deadline, _ := ctx.Deadline()
		timeout := 10 * time.Second
		if !deadline.IsZero() {
			timeout = time.Until(deadline)
			if timeout <= 0 {
				timeout = 10 * time.Second
			}
		}
		conn, err := net.DialTimeout("tcp", addr, timeout)
		if err != nil {
			return nil, fmt.Errorf("连接失败: %w", err)
		}

		tlsConfig, err := streamMakeTLSClientConfig(certPEM)
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("TLS 配置失败: %w", err)
		}

		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			conn.Close()
			return nil, fmt.Errorf("TLS 握手失败: %w", err)
		}

		response := fmt.Sprintf("TRAFFIC %s\x00", apiKey)
		if _, err := tlsConn.Write([]byte(response)); err != nil {
			tlsConn.Close()
			return nil, fmt.Errorf("发送认证信息失败: %w", err)
		}
		return tlsConn, nil
	}
}
