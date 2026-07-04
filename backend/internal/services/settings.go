package services

import (
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"SSPanel/internal/database"
	"SSPanel/internal/models"
)

const subscriptionTemplatePath = "data/config.yaml"

// templateHasFreeURLPlaceholder 检查订阅模板是否包含 {{free_url}} 占位符
func templateHasFreeURLPlaceholder() bool {
	data, err := os.ReadFile(subscriptionTemplatePath)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "{{free_url}}")
}

// getSetting 从数据库获取单个设置值（不存在时返回空字符串）
func getSetting(key string) string {
	db := database.GetDB()
	var setting models.GlobalSetting
	if err := db.Where("key = ?", key).First(&setting).Error; err != nil {
		return ""
	}
	return setting.Value
}

// setSetting 向数据库写入单个设置值（不存在则创建，已存在则更新）
func setSetting(key, value string) error {
	db := database.GetDB()
	var setting models.GlobalSetting
	result := db.Where("key = ?", key).First(&setting)
	if result.Error != nil {
		// 不存在则创建
		setting = models.GlobalSetting{
			Key:   key,
			Value: value,
		}
		return db.Create(&setting).Error
	}
	// 已存在则更新
	return db.Model(&setting).Update("value", value).Error
}

// GetSettings 获取当前设置
func GetSettings(c *gin.Context) {
	freeURL := getSetting("free_url")

	c.JSON(200, gin.H{
		"free_url":                freeURL,
		"template_has_free_url":   templateHasFreeURLPlaceholder(),
	})
}

// UpdateSettings 更新设置
func UpdateSettings(c *gin.Context) {
	var req struct {
		FreeURL string `json:"free_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"error": "参数错误"})
		return
	}

	if err := setSetting("free_url", req.FreeURL); err != nil {
		c.JSON(500, gin.H{"error": "保存失败"})
		return
	}

	c.JSON(200, gin.H{"message": "保存成功"})
}

// GetFreeURL 获取当前 free_url 值（供订阅服务使用）
func GetFreeURL() string {
	return getSetting("free_url")
}
