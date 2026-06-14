package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UserService struct{}

func NewUserService() *UserService {
	return &UserService{}
}

func (s *UserService) ListUsers(c *gin.Context) {
	db := database.GetDB()
	var users []models.User

	db.Find(&users)
	c.JSON(200, users)
}

func (s *UserService) CreateUser(c *gin.Context) {
	var user models.User
	if err := c.ShouldBindJSON(&user); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()
	db.Create(&user)
	c.JSON(201, user)
}

func (s *UserService) GetUser(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	var user models.User
	db.First(&user, id)

	if user.ID == 0 {
		c.JSON(404, gin.H{"error": "User not found"})
		return
	}

	c.JSON(200, user)
}

func (s *UserService) UpdateUser(c *gin.Context) {
	id := c.Param("id")
	var req models.User
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}

	db := database.GetDB()
	db.Model(&models.User{}).Where("id = ?", id).Updates(map[string]interface{}{
		"email":         req.Email,
		"role":          req.Role,
		"is_active":     req.IsActive,
		"expires_at":    req.ExpiresAt,
		"traffic_limit": req.TrafficLimit,
	})

	c.JSON(200, gin.H{"message": "User updated successfully"})
}

func (s *UserService) DeleteUser(c *gin.Context) {
	id := c.Param("id")
	db := database.GetDB()

	db.Transaction(func(tx *gorm.DB) error {
		tx.Where("owner_id = ?", id).Delete(&models.Node{})
		tx.Where("user_id = ?", id).Delete(&models.NodeUser{})
		tx.Delete(&models.User{}, id)
		return nil
	})

	c.JSON(200, gin.H{"message": "User deleted successfully"})
}
