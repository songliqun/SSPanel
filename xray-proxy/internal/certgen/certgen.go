package certgen

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// Generate 生成 ECDSA (prime256v1) 自签名证书并返回 PEM 格式的公钥和私钥。
// 如果 certPath/keyPath 存在且有效，则直接加载已有文件（保证重启后证书不变）。
func Generate(certPath, keyPath string) (certPEM, keyPEM []byte, err error) {
	// 尝试加载已有证书
	if certPath != "" && keyPath != "" {
		if c, k, ok := tryLoad(certPath, keyPath); ok {
			return c, k, nil
		}
	}

	// 生成新证书
	cert, key, err := generateSelfSigned()
	if err != nil {
		return nil, nil, fmt.Errorf("生成证书失败: %w", err)
	}

	// 持久化到磁盘（保证重启后公私钥不变）
	if certPath != "" && keyPath != "" {
		dir := filepath.Dir(certPath)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, nil, fmt.Errorf("创建证书目录失败: %w", err)
		}
		if err := os.WriteFile(keyPath, key, 0600); err != nil {
			return nil, nil, fmt.Errorf("写入私钥文件失败: %w", err)
		}
		if err := os.WriteFile(certPath, cert, 0644); err != nil {
			return nil, nil, fmt.Errorf("写入证书文件失败: %w", err)
		}
	}

	return cert, key, nil
}

func tryLoad(certPath, keyPath string) ([]byte, []byte, bool) {
	certData, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, false
	}
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, false
	}
	// 验证格式
	if _, err := pem.Decode(certData); err != nil {
		return nil, nil, false
	}
	if _, err := pem.Decode(keyData); err != nil {
		return nil, nil, false
	}
	return certData, keyData, true
}

func generateSelfSigned() ([]byte, []byte, error) {
	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("生成私钥失败: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, fmt.Errorf("生成序列号失败: %w", err)
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   "xray-proxy",
			Organization: []string{"SSPanel"},
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(3650 * 24 * time.Hour), // 10年
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privKey.PublicKey, privKey)
	if err != nil {
		return nil, nil, fmt.Errorf("创建证书失败: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})

	keyBytes, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		return nil, nil, fmt.Errorf("编码私钥失败: %w", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	return certPEM, keyPEM, nil
}
