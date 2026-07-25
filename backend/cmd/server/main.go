package main

import (
	"SSPanel/internal/config"
	"SSPanel/internal/database"
	"SSPanel/internal/frontend"
	"SSPanel/internal/middleware"
	"SSPanel/internal/services"
	"flag"
	"io"
	"log"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func main() {
	// 解析命令行参数
	portFlag := flag.String("port", "", "服务器监听端口（覆盖配置文件和环境变量）")
	flag.Parse()

	// 加载配置
	cfg := config.LoadConfig()

	// 命令行参数优先级最高
	if *portFlag != "" {
		cfg.Port = *portFlag
	}

	// 初始化数据库
	database.InitDB(cfg.DatabasePath)

	// 初始化 Xray 长连接池
	services.InitConnectionPool()
	defer services.StopConnectionPool()

	// 初始化流量流式管理器（连接到 xray-proxy 的流量 gRPC 服务）
	services.InitTrafficStreams()
	defer services.StopTrafficStreams()

	// 初始化服务
	authService := services.NewAuthServiceWithSecret(cfg.JWTSecret)

	// 创建 Gin 引擎
	r := setupRouter(cfg, authService)

	// 启动流量监控后台任务（15秒轮询一次，利用长连接池降低延迟）
	services.StartTrafficMonitor(15 * time.Second)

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
	frontendPaths := []string{"login", "dashboard", "nodes", "servers", "users", "stats", "settings"}
	for _, path := range frontendPaths {
		r.GET("/frontend/"+path, func(p string) gin.HandlerFunc {
			return func(c *gin.Context) {
				serveEmbeddedFile(c, "index.html", "text/html; charset=utf-8")
			}
		}(path))
	}

	// 根路径下的前端路由
	rootPaths := []string{"login", "dashboard", "nodes", "servers", "users", "stats", "settings"}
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

	// 订阅路由（无需认证，通过令牌识别用户）
	subscriptionService := services.NewSubscriptionService()
	r.GET("/sub/:token", subscriptionService.GetSubscriptionByToken)
	r.GET("/api/v1/subscription/template-check", subscriptionService.CheckSubscriptionTemplate)

	// 流量上报路由已移除 - 改为 xray-proxy 通过 gRPC 流式推送流量增量

	// 需要认证的路由（普通用户只能访问个人相关接口）
	authenticated := r.Group("/api/v1")
	authenticated.Use(middleware.AuthMiddleware(cfg.JWTSecret))
	{
		// 个人信息路由（所有登录用户可访问）
		authenticated.GET("/user/profile", authService.GetProfile)
		authenticated.PUT("/user/profile", authService.UpdateProfile)
		authenticated.POST("/user/change-password", authService.ChangePassword)

		// 个人节点列表（查看自己分配的节点）
		userService := services.NewUserService()
		authenticated.GET("/user/nodes", userService.ListMyNodes)

		// 个人订阅 URL
		authenticated.GET("/user/subscription-url", subscriptionService.GetMySubscriptionURL)
	}

	// 需要管理员权限的路由
	admin := r.Group("/api/v1")
	admin.Use(middleware.AuthMiddleware(cfg.JWTSecret), middleware.RequireAdmin())
	{
		// 服务器路由
		admin.GET("/servers", services.NewServerService().ListServers)
		admin.POST("/servers", services.NewServerService().CreateServer)
		admin.GET("/servers/:id", services.NewServerService().GetServer)
		admin.PUT("/servers/:id", services.NewServerService().UpdateServer)
		admin.DELETE("/servers/:id", services.NewServerService().DeleteServer)
		admin.POST("/servers/:id/test", services.NewServerService().TestServerConnection)

		// 节点路由
		admin.GET("/nodes", services.NewNodeService().ListNodes)
		admin.POST("/nodes", services.NewNodeService().CreateNode)
		admin.GET("/nodes/:id", services.NewNodeService().GetNode)
		admin.PUT("/nodes/:id", services.NewNodeService().UpdateNode)
		admin.DELETE("/nodes/:id", services.NewNodeService().DeleteNode)
		admin.POST("/nodes/:id/toggle", services.NewNodeService().ToggleNode)
		admin.POST("/nodes/generate-reality-keys", services.NewNodeService().GenerateX25519KeyPair)
		// 证书/私钥上传（保存到 backend/ssl 目录）
		admin.POST("/nodes/upload-cert", services.UploadCert)
		admin.POST("/nodes/upload-key", services.UploadKey)

		// 用户管理路由
		admin.GET("/users", services.NewUserService().ListUsers)
		admin.POST("/users", services.NewUserService().CreateUser)
		admin.GET("/users/:id", services.NewUserService().GetUser)
		admin.PUT("/users/:id", services.NewUserService().UpdateUser)
		admin.DELETE("/users/:id", services.NewUserService().DeleteUser)
		admin.GET("/users/:id/nodes", services.NewUserService().ListUserNodes)
		admin.PUT("/users/:id/nodes", services.NewUserService().BatchSetUserNodes)
		admin.POST("/users/:id/reset-traffic", services.NewUserService().ResetUserTraffic)
		admin.POST("/users/:id/reset-uuid", services.NewUserService().ResetUserUUID)
		admin.GET("/users/:id/subscription-url", subscriptionService.GetUserSubscriptionURL)

		// Xray API服务管理路由
		xrayAPI := services.NewXrayAPIService()
		admin.GET("/xray/services", xrayAPI.ListServices)
		admin.POST("/xray/services", xrayAPI.CreateService)
		admin.GET("/xray/services/:id", xrayAPI.GetService)
		admin.PUT("/xray/services/:id", xrayAPI.UpdateService)
		admin.DELETE("/xray/services/:id", xrayAPI.DeleteService)
		admin.POST("/xray/services/:id/test", xrayAPI.TestServiceConnection)
		admin.POST("/xray/services/:id/sync", xrayAPI.SyncServiceToXray)
		admin.GET("/xray/services/:id/traffic", xrayAPI.GetServiceTraffic)
		admin.POST("/xray/services/:id/reset-traffic", xrayAPI.ResetServiceTraffic)

		// 统计路由
		statsSvc := services.NewStatsService()
		admin.GET("/stats/overview", statsSvc.GetOverview)
		admin.GET("/stats/users", statsSvc.GetUserStats)
		admin.GET("/stats/node-traffic", statsSvc.GetNodeTraffic)
		admin.GET("/stats/traffic-timeline", statsSvc.GetTrafficTimeline)
		admin.GET("/stats/server-traffic-24h", statsSvc.GetServerTraffic24h)

		// 设置路由
		admin.GET("/settings", services.GetSettings)
		admin.PUT("/settings", services.UpdateSettings)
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
