package xray

import (
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// Manager 管理 xray 进程的生命周期
type Manager struct {
	mu          sync.Mutex
	binaryPath  string
	configPath  string
	apiPort     int
	cmd         *exec.Cmd
	isRunning   bool
	restartChan chan struct{}
	stopChan    chan struct{}
	wg          sync.WaitGroup

	// 回调：xray 状态变化时通知
	OnStatusChanged func(running bool)
}

// New 创建 xray 管理器
func New(binaryPath, configPath string, apiPort int) *Manager {
	return &Manager{
		binaryPath:  binaryPath,
		configPath:  configPath,
		apiPort:     apiPort,
		restartChan: make(chan struct{}, 1),
		stopChan:    make(chan struct{}),
	}
}

// Start 启动 xray 进程并开始守护循环
func (m *Manager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.isRunning {
		return fmt.Errorf("xray 已经在运行")
	}

	// 检查二进制文件是否存在
	if _, err := os.Stat(m.binaryPath); err != nil {
		return fmt.Errorf("xray 二进制文件不存在: %s: %w", m.binaryPath, err)
	}

	// 确保二进制文件有执行权限
	if err := os.Chmod(m.binaryPath, 0755); err != nil {
		log.Printf("[Warn] 设置 xray 执行权限失败: %v", err)
	}

	m.stopChan = make(chan struct{})
	m.wg.Add(1)
	go m.runLoop()

	return m.startXray()
}

// Stop 停止 xray 进程和守护循环
func (m *Manager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.isRunning {
		return nil
	}

	// 关闭守护循环（不发送重启信号，避免 runLoop 调用 doRestart）
	close(m.stopChan)

	// 停止当前 xray 进程
	return m.stopXray()
}

// Restart 重启 xray 进程
func (m *Manager) Restart() error {
	select {
	case m.restartChan <- struct{}{}:
		log.Println("[Info] xray 重启信号已发送")
		return nil
	default:
		return fmt.Errorf("重启信号队列已满，请稍后重试")
	}
}

// IsRunning 检查 xray 是否在运行
func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.isRunning
}

// WaitAPIReady 等待 xray API gRPC 端口就绪
func (m *Manager) WaitAPIReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	addr := fmt.Sprintf("127.0.0.1:%d", m.apiPort)

	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
		if err == nil {
			conn.Close()
			log.Printf("[Info] xray API gRPC 端口 %s 已就绪", addr)
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}

	return fmt.Errorf("等待 xray API 端口 %s 就绪超时 (%v)", addr, timeout)
}

// runLoop 守护循环：检测 xray 进程状态，处理重启信号
func (m *Manager) runLoop() {
	defer m.wg.Done()

	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()

	for {
		select {
		case <-m.stopChan:
			log.Println("[Info] xray 守护循环已停止")
			return
		case <-m.restartChan:
			log.Println("[Info] 收到 xray 重启信号")
			m.doRestart()
		case <-tick.C:
			m.checkHealth()
		}
	}
}

// doRestart 执行重启
func (m *Manager) doRestart() {
	m.mu.Lock()
	defer m.mu.Unlock()

	log.Println("[Info] 正在重启 xray...")

	// 停止当前进程
	_ = m.stopXray()

	// 等待端口释放
	m.waitForPortRelease(10 * time.Second)

	// 重新启动
	if err := m.startXray(); err != nil {
		log.Printf("[Error] xray 重启失败: %v", err)
	} else {
		log.Println("[Info] xray 重启成功")
	}
}

// checkHealth 检查 xray 进程健康状态
func (m *Manager) checkHealth() {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.isRunning || m.cmd == nil || m.cmd.Process == nil {
		return
	}

	pid := m.cmd.Process.Pid

	// 检查进程是否存活
	err := signal0(pid)
	if err != nil {
		log.Printf("[Warn] xray 进程已退出 (PID: %d, %v)，自动重启", pid, err)

		// 进程已死，不再发送信号或 kill，直接清理
		// 注意：让 startXray 启动的 Wait() goroutine 去释放进程句柄
		// 我们只标记状态并重启
		m.isRunning = false

		// 等待端口释放后再重启
		m.waitForPortRelease(10 * time.Second)
		_ = m.startXray()
	}
}

// waitForPortRelease 等待 API 端口被释放
func (m *Manager) waitForPortRelease(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	addr := fmt.Sprintf("127.0.0.1:%d", m.apiPort)

	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err != nil {
			// 端口不可达，说明已释放
			return
		}
		conn.Close()
		time.Sleep(300 * time.Millisecond)
	}
	log.Printf("[Warn] 等待端口 %s 释放超时 (%v)，仍将尝试重启", addr, timeout)
}

// startXray 启动 xray 进程
func (m *Manager) startXray() error {
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.stopXray()
	}

	// 解析工作目录（xray 二进制文件所在目录）
	workDir := filepath.Dir(m.binaryPath)

	m.cmd = exec.Command(m.binaryPath, "--config", m.configPath)
	m.cmd.Dir = workDir
	m.cmd.Stdout = log.Writer()
	m.cmd.Stderr = log.Writer()
	setSysProcAttr(m.cmd)

	if err := m.cmd.Start(); err != nil {
		m.cmd = nil
		return fmt.Errorf("启动 xray 失败: %w", err)
	}

	pid := m.cmd.Process.Pid
	m.isRunning = true
	log.Printf("[Info] xray 进程已启动 (PID: %d, config: %s)", pid, m.configPath)

	if m.OnStatusChanged != nil {
		m.OnStatusChanged(true)
	}

	// 异步等待进程退出（用于检测意外退出）
	go func() {
		_ = m.cmd.Wait()
		m.mu.Lock()
		defer m.mu.Unlock()

		// 只有在进程是我们当前追踪的时才更新状态
		if m.isRunning && m.cmd != nil {
			m.isRunning = false
			log.Printf("[Warn] xray 进程退出 (PID: %d)", pid)
			if m.OnStatusChanged != nil {
				m.OnStatusChanged(false)
			}
		}
	}()

	return nil
}

// stopXray 停止 xray 进程
func (m *Manager) stopXray() error {
	if m.cmd == nil || m.cmd.Process == nil {
		m.isRunning = false
		return nil
	}

	// 先检查进程是否还在
	if err := signal0(m.cmd.Process.Pid); err == nil {
		// 进程还在运行，发送 SIGTERM
		if runtime.GOOS == "windows" {
			// Windows 不支持 SIGTERM，直接 Kill
			return m.forceKill()
		}

		if err := m.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			return m.forceKill()
		}

		// 等待最多 5 秒
		done := make(chan error, 1)
		go func() {
			done <- m.cmd.Wait()
		}()

		select {
		case <-done:
			m.cmd = nil
			m.isRunning = false
			log.Println("[Info] xray 进程已停止")
			if m.OnStatusChanged != nil {
				m.OnStatusChanged(false)
			}
			return nil
		case <-time.After(5 * time.Second):
			log.Println("[Warn] xray 优雅关闭超时，发送 SIGKILL")
			return m.forceKill()
		}
	} else {
		// 进程已经退出，只清理状态，不调用 Release（让 Wait() goroutine 处理）
		m.isRunning = false
		log.Println("[Info] xray 进程已停止")
		if m.OnStatusChanged != nil {
			m.OnStatusChanged(false)
		}
		return nil
	}
}

// forceKill 强制杀死进程
func (m *Manager) forceKill() error {
	if m.cmd == nil || m.cmd.Process == nil {
		m.isRunning = false
		return nil
	}

	pid := m.cmd.Process.Pid
	_ = m.cmd.Process.Kill()

	// 等待 Kill 生效
	done := make(chan error, 1)
	go func() {
		done <- m.cmd.Wait()
	}()

	select {
	case <-done:
		m.cmd = nil
		m.isRunning = false
		log.Printf("[Info] xray 进程已强制终止 (PID: %d)", pid)
		if m.OnStatusChanged != nil {
			m.OnStatusChanged(false)
		}
		return nil
	case <-time.After(3 * time.Second):
		m.cmd = nil
		m.isRunning = false
		log.Printf("[Warn] 强制终止 xray 超时 (PID: %d)", pid)
		if m.OnStatusChanged != nil {
			m.OnStatusChanged(false)
		}
		return fmt.Errorf("强制终止 xray 超时 (PID: %d)", pid)
	}
}

// APIPort 返回 Xray API 端口号
func (m *Manager) APIPort() int {
	return m.apiPort
}

// Wait 等待守护循环结束
func (m *Manager) Wait() {
	m.wg.Wait()
}
