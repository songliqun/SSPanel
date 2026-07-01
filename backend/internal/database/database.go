package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"SSPanel/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	_ "modernc.org/sqlite"
)

var DB *gorm.DB

func InitDB(dbPath string) {
	// 确保目录存在
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		panic(fmt.Sprintf("Failed to create database directory: %v", err))
	}

	var err error
	// 使用纯 Go 实现的 SQLite 驱动 (modernc.org/sqlite)，不需要 cgo
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		panic(fmt.Sprintf("Failed to open database with modernc/sqlite: %v", err))
	}

	// 设置连接池
	db.SetMaxOpenConns(1)

	DB, err = gorm.Open(sqlite.New(sqlite.Config{
		Conn: db,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Info),
	})

	if err != nil {
		panic(fmt.Sprintf("Failed to connect to database: %v", err))
	}

	// 自动迁移数据库表
	DB.AutoMigrate(
		&models.User{},
		&models.Server{},
		&models.Node{},
		&models.NodeUser{},
		&models.TrafficStat{},
		&models.TrafficSnapshot{},
		&models.OperationLog{},
		&models.GlobalSetting{},
	)

	fmt.Println("Database migrated successfully")
}

func GetDB() *gorm.DB {
	return DB
}

// GetSQLDB returns the underlying sql.DB instance
func GetSQLDB() (*sql.DB, error) {
	return DB.DB()
}
