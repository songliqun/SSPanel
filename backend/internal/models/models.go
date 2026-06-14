package models

import (
	"time"

	"gorm.io/gorm"
)

// User 用户模型
type User struct {
	ID              uint           `gorm:"primaryKey" json:"id"`
	Username        string         `gorm:"uniqueIndex;size:50" json:"username"`
	Password        string         `gorm:"size:100" json:"-"`
	Email           string         `gorm:"size:100" json:"email"`
	Role            string         `gorm:"size:20;default:user" json:"role"` // admin, user
	IsActive        bool           `gorm:"default:true" json:"isActive"`
	LastLoginAt     time.Time      `json:"lastLoginAt"`
	ExpiresAt       time.Time      `json:"expiresAt"`
	TrafficLimit    int64          `gorm:"default:0" json:"trafficLimit"` // 流量限制(字节)，0表示无限制
	TrafficUsed     int64          `gorm:"default:0" json:"trafficUsed"`
	Nodes           []Node         `gorm:"foreignKey:OwnerID" json:"nodes,omitempty"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
}

// Server Xray API服务模型（管理远程Xray API服务）
type Server struct {
	ID            uint           `gorm:"primaryKey" json:"id"`
	Name          string         `gorm:"size:100" json:"name"`               // 服务名称
	Host          string         `gorm:"size:255" json:"host"`               // Xray API 地址
	XrayAPIPort   int            `gorm:"default:10085" json:"xrayApiPort"` // Xray API 端口
	XrayAPIKey    string         `gorm:"size:100" json:"xrayApiKey"`       // Xray API Key (可选)
	IsEnabled     bool           `gorm:"default:true" json:"isEnabled"`     // 是否启用
	IsOnline      bool           `gorm:"default:false" json:"isOnline"`     // 在线状态
	Description   string         `gorm:"size:500" json:"description"`        // 服务描述
	Nodes         []Node         `gorm:"foreignKey:ServerID" json:"nodes,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
}

// Node 节点模型
type Node struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ServerID      uint      `gorm:"index" json:"serverId"`
	OwnerID       uint      `gorm:"index" json:"ownerId"`
	Name          string    `gorm:"size:100" json:"name"`
	Protocol      string    `gorm:"size:20" json:"protocol"` // vmess, vless, trojan, shadowsocks
	Address       string    `gorm:"size:255" json:"address"`
	Port         int       `json:"port"`
	PortModified  bool      `gorm:"default:false" json:"portModified"`
	AlterID       int       `gorm:"default:0" json:"alterId"`
	Transport     string    `gorm:"size:50;default:tcp" json:"transport"` // tcp, ws, h2, grpc
	Path          string    `gorm:"size:255" json:"path"`
	Host          string    `gorm:"size:255" json:"host"`
	TLS           bool      `gorm:"default:false" json:"tls"`
	SNI           string    `gorm:"size:255" json:"sni"`
	StreamSecurity string  `gorm:"size:20" json:"streamSecurity"`
	Enable       bool      `gorm:"default:true" json:"enable"`
	Sort         int       `gorm:"default:0" json:"sort"`
	Remark       string    `gorm:"size:255" json:"remark"`
	Config       string    `gorm:"type:text" json:"config"` // JSON 配置
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`

	// 关联
	Server *Server  `gorm:"foreignKey:ServerID" json:"server,omitempty"`
	Owner  *User    `gorm:"foreignKey:OwnerID" json:"owner,omitempty"`
}

// NodeUser 节点用户关联模型
type NodeUser struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	NodeID    uint      `gorm:"index" json:"nodeId"`
	UserID    uint      `gorm:"index" json:"userId"`
	Email     string    `gorm:"size:100" json:"email"` // Xray UUID 或密码
	Sort      int       `gorm:"default:0" json:"sort"`
	Enable    bool      `gorm:"default:true" json:"enable"`
	Flow      string    `gorm:"size:20;default:''" json:"flow"` // xtcp, ws, etc.
	Reset     int       `gorm:"default:0" json:"reset"` // 0: 不重置, 1: 每日, 2: 每月
	DL        int64     `gorm:"default:0" json:"dl"` // 下载流量
	UL        int64     `gorm:"default:0" json:"ul"` // 上传流量
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`

	// 关联
	Node *Node `gorm:"foreignKey:NodeID" json:"node,omitempty"`
	User *User `gorm:"foreignKey:UserID" json:"user,omitempty"`
}

// TrafficStat 流量统计模型
type TrafficStat struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	NodeID    uint      `gorm:"index" json:"nodeId"`
	UserID    uint      `gorm:"index" json:"userId"`
	Date      string    `gorm:"size:10" json:"date"` // YYYY-MM-DD
	DL        int64     `gorm:"default:0" json:"dl"`
	UL        int64     `gorm:"default:0" json:"ul"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// OperationLog 操作日志模型
type OperationLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `json:"userId"`
	Username  string    `gorm:"size:50" json:"username"`
	Action    string    `gorm:"size:50" json:"action"`
	Target    string    `gorm:"size:100" json:"target"`
	Details   string    `gorm:"type:text" json:"details"`
	IP        string    `gorm:"size:50" json:"ip"`
	CreatedAt time.Time `json:"createdAt"`
}
