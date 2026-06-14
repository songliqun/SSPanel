package services

import (
	"fmt"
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
		c.JSON(400, gin.H{"error": "Invalid request"})
		return
	}

	db := database.GetDB()
	var user models.User
	db.Where(&models.User{Username: req.Username, IsActive: true}).First(&user)

	if user.ID == 0 {
		c.JSON(401, gin.H{"error": "Invalid credentials"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.Password)); err != nil {
		c.JSON(401, gin.H{"error": "Invalid credentials"})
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
		c.JSON(500, gin.H{"error": "Failed to generate token"})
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
		Email    string `json:"email"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request"})
		return
	}

	db := database.GetDB()

	// 检查用户名是否已存在
	var count int64
	db.Model(&models.User{}).Where("username = ?", req.Username).Count(&count)
	if count > 0 {
		c.JSON(400, gin.H{"error": "Username already exists"})
		return
	}

	// 加密密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to hash password"})
		return
	}

	user := models.User{
		Username: req.Username,
		Password: string(hashedPassword),
		Email:    req.Email,
		Role:     "user",
		IsActive: true,
	}

	db.Create(&user)
	c.JSON(201, gin.H{"message": "User created successfully", "user_id": user.ID})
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
		Email string `json:"email"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request"})
		return
	}

	db := database.GetDB()
	db.Model(&models.User{}).Where("id = ?", userID).Update("email", req.Email)

	c.JSON(200, gin.H{"message": "Profile updated successfully"})
}

func (s *AuthService) ChangePassword(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "Invalid request"})
		return
	}

	db := database.GetDB()
	var user models.User
	db.First(&user, userID)

	if err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(req.OldPassword)); err != nil {
		c.JSON(401, gin.H{"error": "Invalid old password"})
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "Failed to hash password"})
		return
	}

	db.Model(&user).Update("password", string(hashedPassword))
	c.JSON(200, gin.H{"message": "Password changed successfully"})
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
			"listen":       "0.0.0.0",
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
		case "trojan":
			inbound["settings"] = map[string]interface{}{
				"clients": []map[string]interface{}{},
			}
		case "shadowsocks":
			inbound["settings"] = map[string]interface{}{
				"users": []map[string]interface{}{},
			}
		}

		// 传输设置
		if node.Transport != "tcp" {
			stream := map[string]interface{}{
				"network": node.Transport,
			}

			if node.Transport == "ws" {
				pathSettings := map[string]interface{}{
					"path": node.Path,
				}
				if node.Host != "" {
					pathSettings["headers"] = map[string]interface{}{
						"Host": node.Host,
					}
				}
				stream["wsSettings"] = pathSettings
			}

			if node.TLS || node.StreamSecurity == "tls" {
				stream["security"] = "tls"
				tlsSettings := map[string]interface{}{
					"alpn": []string{"http/1.1"},
				}
				if node.SNI != "" {
					tlsSettings["serverName"] = node.SNI
				}
				stream["tlsSettings"] = tlsSettings
			}

			inbound["streamSettings"] = stream
		}

		config["inbounds"] = append(config["inbounds"].([]map[string]interface{}), inbound)
	}

	return config, nil
}
