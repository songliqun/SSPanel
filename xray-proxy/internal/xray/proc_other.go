//go:build !unix

package xray

import (
	"fmt"
	"os/exec"
	"syscall"
)

func setSysProcAttr(_ *exec.Cmd) {
	// Windows: 不需要设置进程组
}

// signal0 在 Windows 上通过 WaitForSingleObject 检测进程是否存活
func signal0(pid int) error {
	// 打开进程句柄：PROCESS_QUERY_INFORMATION | SYNCHRONIZE
	handle, err := syscall.OpenProcess(
		syscall.PROCESS_QUERY_INFORMATION|syscall.SYNCHRONIZE,
		false,
		uint32(pid),
	)
	if err != nil {
		return err // 无法打开句柄，进程已退出
	}
	defer syscall.CloseHandle(handle)

	// WaitForSingleObject timeout=0 表示非阻塞检测
	// 返回 WAIT_OBJECT_0 (0) 表示进程已终止
	// 返回 WAIT_TIMEOUT (258) 表示进程仍在运行
	result, err := syscall.WaitForSingleObject(handle, 0)
	if err != nil {
		return err
	}
	if result == 0 {
		return fmt.Errorf("process with PID %d has exited", pid)
	}
	// WAIT_TIMEOUT 表示进程存活
	return nil
}
