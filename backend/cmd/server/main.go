package main

import (
	"SSPanel/internal/config"
	"SSPanel/internal/database"
	"SSPanel/internal/frontend"
	"SSPanel/internal/middleware"
	"SSPanel/internal/services"
	"io"
	"log"
	"mime"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

func main() {
	// 加载配置
	cfg := config.LoadConfig()

	// 初始化数据库
	database.InitDB(cfg.DatabasePath)

	// 初始化服务
	authService := services.NewAuthServiceWithSecret(cfg.JWTSecret)

	// 创建 Gin 引擎
	r := setupRouter(cfg, authService)

	// 启动服务器
	log.Printf("Server starting on port %s...", cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatal("Server failed to start:", err)
	}
}

func setupRouter(cfg *config.Config, authService *services.AuthService) *gin.Engine {
	r := gin.Default()
	r.SetTrustedProxies(nil)

	// 静态文件服务（前端）- 使用 embed
	r.GET("/frontend/static/*filepath", func(c *gin.Context) {
		fpath := c.Param("filepath")
		// 去除尾部斜杠
		fpath = strings.TrimRight(fpath, "/")
		if fpath == "" {
			fpath = "/index"
		}
		path := "static" + fpath
		file, err := frontend.Dist.Open(path)
		if err != nil {
			c.String(404, "File not found: "+path)
			c.Abort()
			return
		}
		defer file.Close()

		// 设置正确的 Content-Type
		ext := filepath.Ext(fpath)
		contentType := mime.TypeByExtension(ext)
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		c.Header("Content-Type", contentType)

		// 设置缓存头
		c.Header("Cache-Control", "public, max-age=3600")

		io.Copy(c.Writer, file)
	})

	// 根路径下的静态文件服务
	r.GET("/static/*filepath", func(c *gin.Context) {
		fpath := c.Param("filepath")
		// 去除尾部斜杠
		fpath = strings.TrimRight(fpath, "/")
		if fpath == "" {
			fpath = "/index"
		}
		path := "static" + fpath
		file, err := frontend.Dist.Open(path)
		if err != nil {
			c.String(404, "File not found: "+path)
			c.Abort()
			return
		}
		defer file.Close()

		ext := filepath.Ext(fpath)
		contentType := mime.TypeByExtension(ext)
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		c.Header("Content-Type", contentType)
		c.Header("Cache-Control", "public, max-age=3600")

		io.Copy(c.Writer, file)
	})

	// 前端索引页面
	r.GET("/frontend/", func(c *gin.Context) {
		serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
	})
	r.GET("/frontend/index.html", func(c *gin.Context) {
		serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
	})

	// SPA 路由回退 - 匹配其他 /frontend/ 下的路径
	frontendPaths := []string{"login", "dashboard", "nodes", "servers", "users", "stats"}
	for _, path := range frontendPaths {
		r.GET("/frontend/"+path, func(p string) gin.HandlerFunc {
			return func(c *gin.Context) {
				serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
			}
		}(path))
	}

	// 根路径下的前端路由
	rootPaths := []string{"login", "dashboard", "nodes", "servers", "users", "stats"}
	for _, path := range rootPaths {
		r.GET("/"+path, func(p string) gin.HandlerFunc {
			return func(c *gin.Context) {
				serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
			}
		}(path))
	}

	// 通用 SPA 回退
	r.GET("/frontend/:path", func(c *gin.Context) {
		serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
	})
	r.GET("/:path", func(c *gin.Context) {
		serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
	})

	// 健康检查
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	// 根路径重定向到登录页面
	r.GET("/", func(c *gin.Context) {
		c.Redirect(302, "/login")
	})

	// 公共路由
	public := r.Group("/api/v1")
	{
		public.POST("/auth/login", authService.Login)
		public.POST("/auth/register", authService.Register)
	}

	// 需要认证的路由
	authenticated := r.Group("/api/v1")
	authenticated.Use(middleware.AuthMiddleware(cfg.JWTSecret))
	{
		// 用户路由
		authenticated.GET("/user/profile", authService.GetProfile)
		authenticated.PUT("/user/profile", authService.UpdateProfile)
		authenticated.POST("/user/change-password", authService.ChangePassword)

	// 服务器（Xray API服务）路由
	authenticated.GET("/servers", services.NewServerService().ListServers)
	authenticated.POST("/servers", services.NewServerService().CreateServer)
	authenticated.GET("/servers/:id", services.NewServerService().GetServer)
	authenticated.PUT("/servers/:id", services.NewServerService().UpdateServer)
	authenticated.DELETE("/servers/:id", services.NewServerService().DeleteServer)
	authenticated.POST("/servers/:id/test", services.NewServerService().TestServerConnection)

	// 节点路由
	authenticated.GET("/nodes", services.NewNodeService().ListNodes)
	authenticated.POST("/nodes", services.NewNodeService().CreateNode)
	authenticated.GET("/nodes/:id", services.NewNodeService().GetNode)
	authenticated.PUT("/nodes/:id", services.NewNodeService().UpdateNode)
	authenticated.DELETE("/nodes/:id", services.NewNodeService().DeleteNode)
	authenticated.POST("/nodes/:id/toggle", services.NewNodeService().ToggleNode)

	// 用户路由（管理）
	authenticated.GET("/users", services.NewUserService().ListUsers)
	authenticated.POST("/users", services.NewUserService().CreateUser)
	authenticated.GET("/users/:id", services.NewUserService().GetUser)
	authenticated.PUT("/users/:id", services.NewUserService().UpdateUser)
	authenticated.DELETE("/users/:id", services.NewUserService().DeleteUser)

	// Xray API服务管理路由
	xrayAPI := services.NewXrayAPIService()
	authenticated.GET("/xray/services", xrayAPI.ListServices)
	authenticated.POST("/xray/services", xrayAPI.CreateService)
	authenticated.GET("/xray/services/:id", xrayAPI.GetService)
	authenticated.PUT("/xray/services/:id", xrayAPI.UpdateService)
	authenticated.DELETE("/xray/services/:id", xrayAPI.DeleteService)
	authenticated.POST("/xray/services/:id/test", xrayAPI.TestServiceConnection)
	authenticated.POST("/xray/services/:id/sync", xrayAPI.SyncServiceToXray)
	authenticated.GET("/xray/services/:id/traffic", xrayAPI.GetServiceTraffic)
	authenticated.POST("/xray/services/:id/reset-traffic", xrayAPI.ResetServiceTraffic)

	// 统计路由
		authenticated.GET("/stats/overview", services.NewStatsService().GetOverview)
		authenticated.GET("/stats/users", services.NewStatsService().GetUserStats)
		authenticated.GET("/stats/traffic", services.NewStatsService().GetTrafficStats)
	}

	return r
}

// serveEmbeddedFile 从嵌入的文件系统中提供文件
func serveEmbeddedFile(c *gin.Context, path string, contentType string) {
	data, err := frontend.ReadFile(path)
	if err != nil {
		c.String(500, "Failed to read file: "+err.Error())
		return
	}
	c.Data(200, contentType, data)
}
