package services

import (
	"log"
	"time"
)

// TrafficMonitor 后台流量监控器
// 注意：流量差值计算和上报已完全迁移到 xray-proxy 侧。
// xray-proxy 通过 gRPC 服务端流式推送流量增量到 Panel。
// 超限检查也已迁移到 traffic_stream.go 中，仅对收到推送的用户进行检查。
// 此文件仅保留 start/stop 接口，保持向后兼容。
type TrafficMonitor struct{}

// StartTrafficMonitor 启动后台流量监控
// 超限检查已迁移至流式推送侧（traffic_stream.go），此处仅保留日志记录
func StartTrafficMonitor(interval time.Duration) {
	log.Println("[TrafficMonitor] 已启动（超限检查已迁移至流式推送侧）")
}

// StopTrafficMonitor 停止监控（空操作，仅保留接口兼容）
func StopTrafficMonitor(monitor *TrafficMonitor) {
}
