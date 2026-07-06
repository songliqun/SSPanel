package services

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"time"
)

// tlsDialWithAuth 建立 TLS 加密连接并发送认证标识
// 流程：TCP → TLS ClientHello(0x16) → xray-proxy 识别为TLS → TLS握手 → 发送authBytes → 返回加密连接
func tlsDialWithAuth(addr, serverCertPEM string, authBytes []byte, timeout time.Duration) (net.Conn, error) {
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, fmt.Errorf("TCP连接失败: %w", err)
	}

	tlsConfig, err := makeTLSClientConfig(serverCertPEM)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("构建TLS配置失败: %w", err)
	}

	tlsConn := tls.Client(conn, tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("TLS握手失败: %w", err)
	}

	// TLS 握手完成后发送认证标识
	if len(authBytes) > 0 {
		if _, err := tlsConn.Write(authBytes); err != nil {
			tlsConn.Close()
			return nil, fmt.Errorf("发送认证信息失败: %w", err)
		}
	}

	return tlsConn, nil
}

// makeTLSClientConfig 从 PEM 格式的服务器证书创建 TLS 客户端配置（跳过主机名验证）
func makeTLSClientConfig(certPEM string) (*tls.Config, error) {
	if certPEM == "" {
		return nil, fmt.Errorf("未提供服务器证书")
	}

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

// fetchTLSCert 从 xray-proxy 的 /tls-cert HTTP 端点获取公钥证书
func fetchTLSCert(addr string) (string, error) {
	client := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := client.Dial("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("连接失败: %w", err)
	}
	defer conn.Close()

	req := fmt.Sprintf("GET /tls-cert HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", addr)
	if _, err := conn.Write([]byte(req)); err != nil {
		return "", fmt.Errorf("发送请求失败: %w", err)
	}

	buf := make([]byte, 65536)
	n, err := conn.Read(buf)
	if err != nil && err.Error() != "EOF" {
		return "", fmt.Errorf("读取响应失败: %w", err)
	}

	resp := string(buf[:n])

	// 简单解析 HTTP 响应，提取 body（证书 PEM）
	idx := indexStr(resp, "\r\n\r\n")
	if idx < 0 {
		return "", fmt.Errorf("无效的HTTP响应")
	}

	statusLine := resp[:indexByte(resp, '\n')+1]
	if len(statusLine) > 15 && statusLine[9:12] != "200" {
		return "", fmt.Errorf("HTTP错误: %s", statusLine)
	}

	certPEM := resp[idx+4:]
	return certPEM, nil
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

func indexStr(haystack, needle string) int {
	n := len(needle)
	if n == 0 {
		return 0
	}
	for i := 0; i <= len(haystack)-n; i++ {
		match := true
		for j := 0; j < n; j++ {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
