package services

import (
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