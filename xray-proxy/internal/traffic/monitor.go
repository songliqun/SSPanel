package traffic

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	statsService "github.com/xtls/xray-core/app/stats/command"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

// UserTraffic 用户流量信息（从 Xray 拉取的累计值）
type UserTraffic struct {
	UserUUID string `json:"userUuid"` // 用户 UUID (对应 Xray User.Email)
	Down  int64
	Up    int64
}

// InboundTraffic 入站流量信息（从 Xray 拉取的 per-inbound 累计值）
type InboundTraffic struct {
	Tag  string
	Down int64
	Up   int64
}

// Monitor 流量监控器（运行在 xray-proxy 侧）
// 作为 gRPC 服务端，Panel 连接后持续推送流量增量
type Monitor struct {
	// Xray API 连接地址（本地）
	xrayAddr string
	// 认证密钥（与 gRPC 代理共用）
	apiKey string
	// 轮询间隔
	interval time.Duration

	// baselineMap: xrayEmail(uuid) -> 上次查询的累计流量（用于计算增量）
	mu          sync.Mutex
	baselineMap    map[string]int64   // xrayEmail(uuid) -> 上次查询的累计总流量（up+down）
	baselineUp     map[string]int64   // xrayEmail(uuid) -> 上次查询的累计上行流量
	baselineDown   map[string]int64   // xrayEmail(uuid) -> 上次查询的累计下行流量
	seen           map[string]bool    // xrayEmail(uuid) -> 是否已初始化 baseline（避免零值误判）
	// inbound 级别 baseline（用于 per-inbound 快照）
	inboundBaselineMap map[string]int64   // inbound_tag -> 累计总流量
	inboundBaselineUp  map[string]int64   // inbound_tag -> 累计上行
	inboundBaselineDown map[string]int64  // inbound_tag -> 累计下行
	inboundSeen        map[string]bool    // inbound_tag -> 是否已初始化
	// xrayRunning 标记 Xray 是否在运行（通过回调感知）
	xrayRunning bool

	// 已连接的客户端列表（Panel 侧连接）
	clients   map[TrafficService_StreamTrafficServer]struct{}
	clientsMu sync.Mutex

	stopChan chan struct{}
	wg       sync.WaitGroup

	// 长连接到 Xray（复用，避免每次新建）
	connMu   sync.Mutex
	xrayConn *grpc.ClientConn
}

// MonitorConfig 监控器配置
type MonitorConfig struct {
	XrayAddr string
	APIKey   string
	Interval time.Duration
}

// NewMonitor 创建流量监控器
func NewMonitor(cfg MonitorConfig) *Monitor {
	if cfg.Interval == 0 {
		cfg.Interval = 5 * time.Second
	}

	m := &Monitor{
		xrayAddr:    cfg.XrayAddr,
		apiKey:      cfg.APIKey,
		interval:    cfg.Interval,
		baselineMap:          make(map[string]int64),
		baselineUp:           make(map[string]int64),
		baselineDown:         make(map[string]int64),
		seen:                 make(map[string]bool),
		inboundBaselineMap:   make(map[string]int64),
		inboundBaselineUp:    make(map[string]int64),
		inboundBaselineDown:  make(map[string]int64),
		inboundSeen:          make(map[string]bool),
		clients:      make(map[TrafficService_StreamTrafficServer]struct{}),
		stopChan:     make(chan struct{}),
	}
	return m
}

// NewGRPCServer 创建流量服务的 gRPC Server（Monitor 作为服务实现注册）
func NewGRPCServer(m *Monitor) *grpc.Server {
	s := grpc.NewServer()
	RegisterTrafficServiceServer(s, m)
	return s
}

// Start 启动流量监控后台任务
func (m *Monitor) Start() {
	log.Printf("[TrafficMonitor] 已启动，轮询间隔 %v，gRPC 流式推送模式", m.interval)
	m.wg.Add(1)
	go m.runLoop()
}

// Stop 停止流量监控
func (m *Monitor) Stop() {
	close(m.stopChan)
	m.wg.Wait()
	m.connMu.Lock()
	if m.xrayConn != nil {
		m.xrayConn.Close()
		m.xrayConn = nil
	}
	m.connMu.Unlock()
	log.Println("[TrafficMonitor] 已停止")
}

// mustEmbedUnimplementedTrafficServiceServer 满足 gRPC 生成的接口要求
func (m *Monitor) mustEmbedUnimplementedTrafficServiceServer() {}

// OnXrayStatusChanged 由 xray.Manager 调用，通知 Xray 运行状态变化
func (m *Monitor) OnXrayStatusChanged(running bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.xrayRunning = running
	if !running {
		log.Println("[TrafficMonitor] 检测到 Xray 停止，清空 baseline（计数器已归零）")
		m.baselineMap = make(map[string]int64)
		m.baselineUp = make(map[string]int64)
		m.baselineDown = make(map[string]int64)
		m.seen = make(map[string]bool)
		m.inboundBaselineMap = make(map[string]int64)
		m.inboundBaselineUp = make(map[string]int64)
		m.inboundBaselineDown = make(map[string]int64)
		m.inboundSeen = make(map[string]bool)
	}
}

// ============================================================
// gRPC 服务端实现
// ============================================================

// StreamTraffic 服务端流式 RPC：Panel 连接后持续推送流量增量
func (m *Monitor) StreamTraffic(req *StreamTrafficRequest, stream TrafficService_StreamTrafficServer) error {
	// 验证认证密钥
	if req.ApiKey != m.apiKey {
		return status.Error(codes.Unauthenticated, "无效的 API Key")
	}

	// 注册客户端
	m.clientsMu.Lock()
	m.clients[stream] = struct{}{}
	m.clientsMu.Unlock()

	// 客户端断开时自动移除
	defer func() {
		m.clientsMu.Lock()
		delete(m.clients, stream)
		m.clientsMu.Unlock()
		log.Printf("[TrafficMonitor] 客户端断开，当前连接数: %d", m.clientCount())
	}()

	log.Printf("[TrafficMonitor] 客户端已连接，当前连接数: %d", m.clientCount()+1)

	// 新客户端连接时，发送一次初始全量同步
	// 包含所有用户当前的累计流量值，用于更新数据库中的历史流量
	m.sendInitialSync(stream)

	// 等待客户端断开（流式 RPC 的生命周期由 stream 维持）
	<-stream.Context().Done()
	return stream.Context().Err()
}

// sendInitialSync 向新连接的客户端发送初始全量同步
// 使用 Delta=-1 作为特殊标记，表示 DeltaUp/DeltaDown 为累计值而非增量
// 不依赖 baseline（可能尚未初始化），直接查询 Xray 获取当前流量
func (m *Monitor) sendInitialSync(stream TrafficService_StreamTrafficServer) {
	// 直接查询 Xray 获取所有用户当前累计流量（不依赖 baseline）
	trafficList, err := m.queryXrayTraffic()
	if err != nil {
		log.Printf("[TrafficMonitor] 初始同步查询流量失败: %v", err)
		return
	}

	if len(trafficList) == 0 {
		log.Printf("[TrafficMonitor] 初始同步：Xray 无用户流量数据")
		return
	}

	deltas := make([]*TrafficDelta, 0, len(trafficList))
	for _, t := range trafficList {
		deltas = append(deltas, &TrafficDelta{
			UserUuid: t.UserUUID,
			Delta:     -1, // 特殊标记：初始全量同步
			DeltaUp:   t.Up,
			DeltaDown: t.Down,
		})
	}

	report := &TrafficReport{
		Deltas:    deltas,
		Timestamp: time.Now().Unix(),
	}

	if err := stream.Send(report); err != nil {
		log.Printf("[TrafficMonitor] 初始同步发送失败: %v", err)
		return
	}
	log.Printf("[TrafficMonitor] 初始同步已发送，%d 个用户累计流量", len(deltas))
}

// clientCount 返回当前已连接的客户端数量
func (m *Monitor) clientCount() int {
	m.clientsMu.Lock()
	defer m.clientsMu.Unlock()
	return len(m.clients)
}

// broadcast 向所有已连接的客户端推送流量报告
func (m *Monitor) broadcast(report *TrafficReport) {
	m.clientsMu.Lock()
	deadClients := []TrafficService_StreamTrafficServer{}
	for client := range m.clients {
		if err := client.Send(report); err != nil {
			log.Printf("[TrafficMonitor] 推送失败，标记断开: %v", err)
			deadClients = append(deadClients, client)
		}
	}
	m.clientsMu.Unlock()

	// 清理断开的客户端
	if len(deadClients) > 0 {
		m.clientsMu.Lock()
		for _, c := range deadClients {
			delete(m.clients, c)
		}
		m.clientsMu.Unlock()
	}
}

// ============================================================
// 后台轮询
// ============================================================

// runLoop 后台轮询主循环
func (m *Monitor) runLoop() {
	defer m.wg.Done()

	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopChan:
			return
		case <-ticker.C:
			m.checkOnce()
		}
	}
}

// checkOnce 执行一次流量检查并推送给所有客户端
func (m *Monitor) checkOnce() {
	// 1. 快速检查 Xray 运行状态（短暂持锁）
	m.mu.Lock()
	if !m.xrayRunning {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	// 2. 在锁外查询 Xray 流量（避免阻塞 OnXrayStatusChanged 回调）
	trafficList, err := m.queryXrayTraffic()
	if err != nil {
		// gRPC 长连接可能因 Xray 重启而断开，用独立锁清理连接
		m.connMu.Lock()
		if m.xrayConn != nil {
			m.xrayConn.Close()
			m.xrayConn = nil
		}
		m.connMu.Unlock()
		log.Printf("[TrafficMonitor] 查询 Xray 流量失败: %v，下次将重建连接", err)
		return
	}

	if len(trafficList) == 0 {
		return
	}

	// 3. 计算 per-user 增量 delta（持锁计算并更新 baseline）
	// 再次检查 xrayRunning：如果 Xray 在查询期间重启，放弃本次结果
	m.mu.Lock()
	if !m.xrayRunning {
		m.mu.Unlock()
		return
	}

	deltas := make([]*TrafficDelta, 0)
	// 检测 Xray 是否整体重启：如果大部分用户的计数器都归零（低于 baseline），
	// 说明是 Xray 重启而非个别用户异常。
	resetCount := 0
	for _, t := range trafficList {
		total := t.Up + t.Down
		prevUp := m.baselineUp[t.UserUUID]
		prevDown := m.baselineDown[t.UserUUID]
		isFirst := !m.seen[t.UserUUID]

		if isFirst {
			// 首次查询：用当前值初始化 baseline，不产生增量推送
			m.seen[t.UserUUID] = true
			m.baselineMap[t.UserUUID] = total
			m.baselineUp[t.UserUUID] = t.Up
			m.baselineDown[t.UserUUID] = t.Down
			continue
		}

		deltaUp := t.Up - prevUp
		deltaDown := t.Down - prevDown

		if deltaUp < 0 || deltaDown < 0 {
			resetCount++
			// 计数器归零（Xray 重启），直接用当前值重置 baseline
			// 注意：不推送负 delta，Xray 重启前后的小部分流量可能丢失
			m.baselineMap[t.UserUUID] = total
			m.baselineUp[t.UserUUID] = t.Up
			m.baselineDown[t.UserUUID] = t.Down
			continue
		}

		delta := deltaUp + deltaDown
		if delta > 0 {
			deltas = append(deltas, &TrafficDelta{
				UserUuid:  t.UserUUID,
				Delta:     delta,
				DeltaUp:   deltaUp,
				DeltaDown: deltaDown,
			})
		}
		m.baselineMap[t.UserUUID] = total
		m.baselineUp[t.UserUUID] = t.Up
		m.baselineDown[t.UserUUID] = t.Down
	}

	// 如果大量用户计数器归零（超过一半），判定为 Xray 重启事件，记录日志
	if resetCount > len(trafficList)/2 && resetCount > 0 {
		log.Printf("[TrafficMonitor] 检测到 Xray 重启，%d/%d 用户计数器归零，已自动重置 baseline", resetCount, len(trafficList))
	}

	// ⚠️ 释放 m.mu 锁后再调用 computeInboundDeltas()！
	// computeInboundDeltas() 内部需要获取 m.mu 锁，
	// 如果不先释放会导致死锁（sync.Mutex 不可重入）
	m.mu.Unlock()

	// 4. 计算 per-inbound 增量（用于精确的节点级流量快照）
	// 在无 m.mu 锁的状态下调用，由其内部自行加锁
	inboundDeltas, err := m.computeInboundDeltas()
	if err != nil {
		log.Printf("[TrafficMonitor] 查询 inbound 流量失败: %v", err)
	}

	// 5. 重新获取锁进行合并与广播
	m.mu.Lock()
	if !m.xrayRunning {
		m.mu.Unlock()
		return
	}
	// clientCount() 使用 clientsMu，不与 m.mu 冲突
	if m.clientCount() == 0 {
		m.mu.Unlock()
		return
	}

	// 合并 per-user deltas 和 per-inbound deltas
	allDeltas := deltas
	if len(inboundDeltas) > 0 {
		allDeltas = append(allDeltas, inboundDeltas...)
	}

	// 如果没有增量，跳过推送
	if len(allDeltas) == 0 {
		m.mu.Unlock()
		return
	}

	// 推送增量到所有已连接的客户端
	report := &TrafficReport{
		Deltas:    allDeltas,
		Timestamp: time.Now().Unix(),
	}

	m.broadcast(report)
	log.Printf("[TrafficMonitor] 推送成功，%d 个用户增量 + %d 个 inbound 增量到 %d 个客户端", len(deltas), len(inboundDeltas), m.clientCount())
	m.mu.Unlock()
}

// computeInboundDeltas 计算 per-inbound 流量增量（用于精确的节点级快照）
func (m *Monitor) computeInboundDeltas() ([]*TrafficDelta, error) {
	// 查询 Xray 的 per-inbound 累计流量
	inboundList, err := m.queryInboundTraffic()
	if err != nil {
		return nil, err
	}

	if len(inboundList) == 0 {
		return nil, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.xrayRunning {
		return nil, nil
	}

	deltas := make([]*TrafficDelta, 0)
	resetCount := 0
	for _, ib := range inboundList {
		total := ib.Up + ib.Down
		prevUp := m.inboundBaselineUp[ib.Tag]
		prevDown := m.inboundBaselineDown[ib.Tag]
		isFirst := !m.inboundSeen[ib.Tag]

		if isFirst {
			m.inboundSeen[ib.Tag] = true
			m.inboundBaselineMap[ib.Tag] = total
			m.inboundBaselineUp[ib.Tag] = ib.Up
			m.inboundBaselineDown[ib.Tag] = ib.Down
			continue
		}

		deltaUp := ib.Up - prevUp
		deltaDown := ib.Down - prevDown

		if deltaUp < 0 || deltaDown < 0 {
			resetCount++
			m.inboundBaselineMap[ib.Tag] = total
			m.inboundBaselineUp[ib.Tag] = ib.Up
			m.inboundBaselineDown[ib.Tag] = ib.Down
			continue
		}

		delta := deltaUp + deltaDown
		if delta > 0 {
			deltas = append(deltas, &TrafficDelta{
				InboundTag: ib.Tag,
				Delta:      delta,
				DeltaUp:    deltaUp,
				DeltaDown:  deltaDown,
			})
		}
		m.inboundBaselineMap[ib.Tag] = total
		m.inboundBaselineUp[ib.Tag] = ib.Up
		m.inboundBaselineDown[ib.Tag] = ib.Down
	}

	if resetCount > len(inboundList)/2 && resetCount > 0 {
		log.Printf("[TrafficMonitor] 检测到 Xray inbound 计数器重置，%d/%d 归零", resetCount, len(inboundList))
	}

	return deltas, nil
}

// ============================================================
// Xray 流量查询
// ============================================================

// queryInboundTraffic 查询 Xray 的 per-inbound 流量（按入站/节点维度）
func (m *Monitor) queryInboundTraffic() ([]*InboundTraffic, error) {
	m.connMu.Lock()
	if m.xrayConn == nil {
		conn, err := grpc.Dial(m.xrayAddr, []grpc.DialOption{
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		}...)
		if err != nil {
			m.connMu.Unlock()
			return nil, fmt.Errorf("连接 Xray API 失败: %w", err)
		}
		m.xrayConn = conn
	}
	conn := m.xrayConn
	m.connMu.Unlock()

	client := statsService.NewStatsServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := client.QueryStats(ctx, &statsService.QueryStatsRequest{Reset_: false})
	if err != nil {
		return nil, fmt.Errorf("查询 Xray stats 失败: %w", err)
	}

	inboundMap := make(map[string]*InboundTraffic)
	var inbounds []*InboundTraffic

	for _, stat := range resp.GetStat() {
		name := stat.GetName()
		value := stat.GetValue()

		parts := splitStatName(name)
		if len(parts) >= 4 && parts[0] == "inbound" && parts[2] == "traffic" {
			tag := parts[1]
			if _, ok := inboundMap[tag]; !ok {
				inboundMap[tag] = &InboundTraffic{Tag: tag}
			}
			if parts[3] == "uplink" {
				inboundMap[tag].Up = value
			} else if parts[3] == "downlink" {
				inboundMap[tag].Down = value
			}
		}
	}

	for _, ib := range inboundMap {
		inbounds = append(inbounds, ib)
	}

	if inbounds == nil {
		inbounds = []*InboundTraffic{}
	}
	return inbounds, nil
}

// queryXrayTraffic 通过 gRPC 查询 Xray 的所有用户流量（使用持久连接）
func (m *Monitor) queryXrayTraffic() ([]*UserTraffic, error) {
	// 建立或复用 gRPC 长连接（使用独立锁，不阻塞 baseline 计算）
	m.connMu.Lock()
	if m.xrayConn == nil {
		conn, err := grpc.Dial(m.xrayAddr, []grpc.DialOption{
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		}...)
		if err != nil {
			m.connMu.Unlock()
			return nil, fmt.Errorf("连接 Xray API 失败: %w", err)
		}
		m.xrayConn = conn
	}
	conn := m.xrayConn
	m.connMu.Unlock()

	client := statsService.NewStatsServiceClient(conn)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := client.QueryStats(ctx, &statsService.QueryStatsRequest{Reset_: false})
	if err != nil {
		return nil, fmt.Errorf("查询 Xray stats 失败: %w", err)
	}

	trafficMap := make(map[string]*UserTraffic)
	var users []*UserTraffic

	for _, stat := range resp.GetStat() {
		name := stat.GetName()
		value := stat.GetValue()

		parts := splitStatName(name)
		if len(parts) >= 4 && parts[0] == "user" && parts[2] == "traffic" {
			userUUID := parts[1] // Xray stats 中的 user identifier，实际存储用户 UUID
			if _, ok := trafficMap[userUUID]; !ok {
				trafficMap[userUUID] = &UserTraffic{UserUUID: userUUID}
			}
			if parts[3] == "uplink" {
				trafficMap[userUUID].Up = value
			} else if parts[3] == "downlink" {
				trafficMap[userUUID].Down = value
			}
		}
	}

	for _, u := range trafficMap {
		users = append(users, u)
	}

	if users == nil {
		users = []*UserTraffic{}
	}
	return users, nil
}

// splitStatName 分割 Xray stat 名称（分隔符为 ">>>"）
func splitStatName(name string) []string {
	result := []string{}
	start := 0
	for i := 0; i+3 <= len(name); i++ {
		if name[i:i+3] == ">>>" {
			result = append(result, name[start:i])
			start = i + 3
		}
	}
	if start < len(name) {
		result = append(result, name[start:])
	}
	return result
}
