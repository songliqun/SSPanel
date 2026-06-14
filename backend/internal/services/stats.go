package services

import (
	"SSPanel/internal/database"
	"SSPanel/internal/models"

	"github.com/gin-gonic/gin"
)

type StatsService struct{}

func NewStatsService() *StatsService {
	return &StatsService{}
}

func (s *StatsService) GetOverview(c *gin.Context) {
	db := database.GetDB()

	var userCount, serverCount, nodeCount int64
	db.Model(&models.User{}).Count(&userCount)
	db.Model(&models.Server{}).Count(&serverCount)
	db.Model(&models.Node{}).Count(&nodeCount)

	c.JSON(200, gin.H{
		"total_users":  userCount,
		"total_servers": serverCount,
		"total_nodes":  nodeCount,
	})
}

func (s *StatsService) GetUserStats(c *gin.Context) {
	db := database.GetDB()
	var users []models.User
	db.Find(&users)

	stats := make([]map[string]interface{}, 0)
	for _, user := range users {
		stats = append(stats, map[string]interface{}{
			"id":            user.ID,
			"username":      user.Username,
			"traffic_used":  user.TrafficUsed,
			"traffic_limit": user.TrafficLimit,
		})
	}

	c.JSON(200, stats)
}

func (s *StatsService) GetTrafficStats(c *gin.Context) {
	db := database.GetDB()
	var stats []models.TrafficStat
	db.Order("date desc").Limit(30).Find(&stats)

	c.JSON(200, stats)
}
