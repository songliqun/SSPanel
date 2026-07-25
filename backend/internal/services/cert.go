package services

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// sslDir 上传证书/私钥保存目录（相对 backend 进程工作目录，与 data/ 约定一致）
const sslDir = "ssl"

// UploadCert 接收上传的证书文件，保存到 ssl 目录并返回绝对路径与证书域名
func UploadCert(c *gin.Context) {
	path, err := saveUploadedCertFile(c, "证书")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// 尝试从证书中提取域名（SNI），供前端自动回填，避免 Hysteria 用 IP 连接时证书验证失败
	domain := extractCertDomain(path)
	result := gin.H{"path": path}
	if domain != "" {
		result["domain"] = domain
	}
	c.JSON(http.StatusOK, result)
}

// UploadKey 接收上传的私钥文件，保存到 ssl 目录并返回绝对路径
func UploadKey(c *gin.Context) {
	path, err := saveUploadedCertFile(c, "私钥")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"path": path})
}

// extractCertDomain 从证书文件解析出域名（优先 SAN 的 DNSNames，其次 CommonName），用于自动填充 SNI
func extractCertDomain(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}

	var leaf *x509.Certificate
	// 优先按 PEM 解析（证书链文件只取第一个 block，即叶子证书）
	if block, _ := pem.Decode(data); block != nil {
		if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
			leaf = cert
		}
	} else if cert, err := x509.ParseCertificate(data); err == nil {
		// 退化为 DER 裸证书
		leaf = cert
	}

	if leaf == nil {
		return ""
	}
	if len(leaf.DNSNames) > 0 {
		return leaf.DNSNames[0]
	}
	return leaf.Subject.CommonName
}

// saveUploadedCertFile 校验并保存上传文件到 ssl 目录，返回绝对路径
func saveUploadedCertFile(c *gin.Context, label string) (string, error) {
	file, err := c.FormFile("file")
	if err != nil {
		return "", fmt.Errorf("未检测到上传的%s文件", label)
	}

	// 仅保留文件名，避免路径穿越
	name := filepath.Base(file.Filename)
	if !isAllowedCertExt(name) {
		return "", fmt.Errorf("%s文件类型不被允许，仅支持 .crt/.pem/.key/.cert/.cer/.ca-bundle", label)
	}

	if err := os.MkdirAll(sslDir, 0755); err != nil {
		return "", fmt.Errorf("创建 ssl 目录失败: %v", err)
	}

	dst := filepath.Join(sslDir, name)
	if err := c.SaveUploadedFile(file, dst); err != nil {
		return "", fmt.Errorf("保存%s失败: %v", label, err)
	}

	abs, err := filepath.Abs(dst)
	if err != nil {
		abs = dst
	}
	log.Printf("[UploadCert] 已保存%s到 %s", label, abs)
	return abs, nil
}

// isAllowedCertExt 校验证书/私钥文件扩展名白名单
func isAllowedCertExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".crt", ".pem", ".key", ".cert", ".cer", ".ca-bundle":
		return true
	}
	return false
}
