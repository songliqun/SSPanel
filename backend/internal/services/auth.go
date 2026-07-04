package services

import (
	"fmt"
	"strings"
	"time"

	"SSPanel/internal/config"
	"SSPanel/internal/database"
	"SSPanel/internal/middleware"
	"SSPanel/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type AuthService struct {
	JWTSecret string
}

func NewAuthService() *AuthService {
	return &AuthService{
		JWTSecret: config.LoadConfig().JWTSecret,
	}
}

func NewAuthServiceWithSecret(secret string) *AuthService {
	return &AuthService{
		JWTSecret: secret,
	}
}

func (s *AuthService) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "请求参数错误"})
		return
	}

	db := database.GetDB()
	var user models.User
	db.Where(&models.User{Username: req.Username, IsActive: true}).First(&user)

	if user.ID == 0 {
		c.JSON(401, gin.H{"error": "用户名或密码错误"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		c.JSON(401, gin.H{"error": "用户名或密码错误"})
		return
	}

	// 更新最后登录时间
	db.Model(&user).Update("last_login_at", time.Now())

	// 生成 JWT
	claims := &middleware.Claims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(s.JWTSecret))
	if err != nil {
		c.JSON(500, gin.H{"error": "生成令牌失败"})
		return
	}

	c.JSON(200, gin.H{
		"token": tokenString,
		"user": gin.H{
			"id":       user.ID,
			"username": user.Username,
			"role":     user.Role,
		},
	})
}

func (s *AuthService) Register(c *gin.Context) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "请求参数错误"})
		return
	}

	db := database.GetDB()

	// 检查用户名是否已存在
	var count int64
	db.Model(&models.User{}).Where("username = ?", req.Username).Count(&count)
	if count > 0 {
		c.JSON(400, gin.H{"error": "用户名已存在"})
		return
	}

	// 加密密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "密码加密失败"})
		return
	}

	// 默认角色为用户
	role := "user"
	// 第一个注册的账号且用户名为 admin 时，自动设为管理员
	if req.Username == "admin" {
		var total int64
		db.Model(&models.User{}).Count(&total)
		if total == 0 {
			role = "admin"
		}
	}

	user := models.User{
		Username: req.Username,
		Password: string(hashedPassword),
		UUID:     generateUUID(),
		Role:     role,
		IsActive: true,
	}

	db.Create(&user)

	// 注册成功后自动生成 JWT 令牌
	claims := &middleware.Claims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString([]byte(s.JWTSecret))
	if err != nil {
		c.JSON(500, gin.H{"error": "生成令牌失败"})
		return
	}

	c.JSON(201, gin.H{
		"token": tokenString,
		"user": gin.H{
			"id":       user.ID,
			"username": user.Username,
			"role":     user.Role,
		},
	})
}

func (s *AuthService) GetProfile(c *gin.Context) {
	userID, _ := c.Get("user_id")
	db := database.GetDB()

	var user models.User
	db.First(&user, userID)

	c.JSON(200, user)
}

func (s *AuthService) UpdateProfile(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req struct {
		UUID string `json:"uuid"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "请求参数错误"})
		return
	}

	db := database.GetDB()
	updates := map[string]interface{}{}
	if req.UUID != "" {
		updates["uuid"] = req.UUID
	}
	if len(updates) > 0 {
		db.Model(&models.User{}).Where("id = ?", userID).Updates(updates)
	}

	c.JSON(200, gin.H{"message": "资料更新成功"})
}

func (s *AuthService) ChangePassword(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "请求参数错误"})
		return
	}

	db := database.GetDB()
	var user models.User
	db.First(&user, userID)

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.OldPassword)); err != nil {
		c.JSON(401, gin.H{"error": "原密码不正确"})
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "密码加密失败"})
		return
	}

	db.Model(&user).Update("password", string(hashedPassword))
	c.JSON(200, gin.H{"message": "密码修改成功"})
}

// GenerateXrayConfig 生成 Xray 配置
func GenerateXrayConfig(nodes []models.Node) (map[string]interface{}, error) {
	config := map[string]interface{}{
		"log": map[string]interface{}{
			"access":   "/var/log/xray/access.log",
			"error":    "/var/log/xray/error.log",
			"loglevel": "warning",
		},
		"inbounds":  []map[string]interface{}{},
		"outbounds": []map[string]interface{}{
			{
				"protocol": "freedom",
				"settings": map[string]interface{}{},
			},
		},
		"dns": map[string]interface{}{},
		"routing": map[string]interface{}{
			"rules": []map[string]interface{}{
				{
					"type":     "field",
					"ip":       []string{"geoip:private"},
					"outbound": "block",
				},
			},
		},
	}

	for _, node := range nodes {
		if !node.Enable {
			continue
		}

		inbound := map[string]interface{}{
			"tag":          fmt.Sprintf("xray-node-%d", node.ID),
			"port":         node.Port,
			"listen":       node.Listen,
			"protocol":     node.Protocol,
			"settings":     map[string]interface{}{},
			"streamSettings": map[string]interface{}{},
		}

		// 根据协议设置不同的配置
		switch node.Protocol {
		case "vmess":
			inbound["settings"] = map[string]interface{}{
				"clients": []map[string]interface{}{},
			}
		case "vless":
			inbound["settings"] = map[string]interface{}{
				"clients":    []map[string]interface{}{},
				"decryption": "none",
			}
		case "shadowsocks":
			ssSettings := map[string]interface{}{
				"users": []map[string]interface{}{},
			}
			if node.Method != "" {
				ssSettings["method"] = node.Method
			}
			inbound["settings"] = ssSettings
		case "hysteria":
			inbound["settings"] = map[string]interface{}{
				"users": []map[string]interface{}{},
			}
		}

		// 传输设置
		stream := map[string]interface{}{
			"network": node.Transport,
		}

		// TCP 设置
		if node.Transport == "tcp" {
			if node.Host != "" || node.HeaderType != "" {
				tcpSettings := map[string]interface{}{}
				if node.HeaderType != "" {
					tcpSettings["header"] = map[string]interface{}{
						"type": node.HeaderType,
					}
					if node.HeaderType == "http" && node.Host != "" {
						tcpSettings["header"].(map[string]interface{})["request"] = map[string]interface{}{
							"headers": map[string]interface{}{
								"Host": []string{node.Host},
							},
						}
					}
				}
				stream["tcpSettings"] = tcpSettings
			}
		}

		// WebSocket 设置
		if node.Transport == "ws" {
			wsSettings := map[string]interface{}{
				"path": node.Path,
			}
			if node.Host != "" {
				wsSettings["headers"] = map[string]interface{}{
					"Host": node.Host,
				}
			}
			stream["wsSettings"] = wsSettings
		}

		// MKCP 设置
		if node.Transport == "mkcp" {
			kcpSettings := map[string]interface{}{
				"mtu":              node.KcpMtu,
				"tti":              node.KcpTti,
				"uplinkCapacity":   node.KcpUplinkCapacity,
				"downlinkCapacity": node.KcpDownlinkCapacity,
			}
			stream["kcpSettings"] = kcpSettings
		}

		// gRPC 设置
		if node.Transport == "grpc" {
			grpcSettings := map[string]interface{}{}
			if node.ServiceName != "" {
				grpcSettings["serviceName"] = node.ServiceName
			}
			if node.GrpcMultiMode {
				grpcSettings["multiMode"] = true
			}
			stream["grpcSettings"] = grpcSettings
		}

		// HTTPUpgrade 设置
		if node.Transport == "httpupgrade" {
			httpUpSettings := map[string]interface{}{}
			if node.HTTPUpHost != "" {
				httpUpSettings["host"] = node.HTTPUpHost
			}
			if node.HTTPUpPath != "" {
				httpUpSettings["path"] = node.HTTPUpPath
			}
			stream["httpupgradeSettings"] = httpUpSettings
		}

		// SplitHTTP 设置
		if node.Transport == "splithttp" {
			splitSettings := map[string]interface{}{}
			if node.Host != "" {
				splitSettings["host"] = node.Host
			}
			if node.Path != "" {
				splitSettings["path"] = node.Path
			}
			stream["splithttpSettings"] = splitSettings
		}

		// Hysteria 设置
		if node.Transport == "hysteria" {
			hysteriaSettings := map[string]interface{}{}
			if node.HysteriaUdpIdleTimeout > 0 {
				hysteriaSettings["udpIdleTimeout"] = node.HysteriaUdpIdleTimeout
			}
			stream["hysteriaSettings"] = hysteriaSettings
		}

		// TLS/REALITY 设置
		if node.StreamSecurity == "tls" {
			stream["security"] = "tls"
			tlsSettings := map[string]interface{}{
				"alpn": []string{"h2", "http/1.1"},
			}
			if node.SNI != "" {
				tlsSettings["serverName"] = node.SNI
			}
			if node.Fingerprint != "" {
				tlsSettings["fingerprint"] = node.Fingerprint
			}
			stream["tlsSettings"] = tlsSettings
		} else if node.StreamSecurity == "reality" {
			stream["security"] = "reality"
			realitySettings := map[string]interface{}{}
			if node.RealityServerNames != "" {
				names := strings.Split(node.RealityServerNames, ",")
				serverName := strings.TrimSpace(names[0])
				if serverName != "" {
					realitySettings["serverName"] = serverName
				}
			}
			if node.RealityDest != "" {
				realitySettings["dest"] = node.RealityDest
			}
			if node.RealityXver > 0 {
				realitySettings["xver"] = node.RealityXver
			}
			if node.RealityShortID != "" {
				realitySettings["shortId"] = node.RealityShortID
			}
			if node.RealitySpiderX != "" {
				realitySettings["spiderX"] = node.RealitySpiderX
			}
			stream["realitySettings"] = realitySettings
		}

		inbound["streamSettings"] = stream

		config["inbounds"] = append(config["inbounds"].([]map[string]interface{}), inbound)
	}

	return config, nil
}
