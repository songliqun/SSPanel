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
	UUID            string         `gorm:"size:100" json:"uuid"` // Xray 用户 UUID（全局唯一，所有节点共享）
	Role            string         `gorm:"size:20;default:user" json:"role"` // admin, user
	IsActive        bool           `gorm:"default:true" json:"isActive"`
	LastLoginAt     time.Time      `json:"lastLoginAt"`
	ExpiresAt       time.Time      `json:"expiresAt"`
	TrafficLimit    int64          `gorm:"default:0" json:"trafficLimit"` // 流量限制(字节)，0表示无限制
	TrafficUsed     int64          `gorm:"default:0" json:"trafficUsed"`
	EnableFreeNode  bool           `gorm:"default:false" json:"enableFreeNode"` // 是否包含免费节点
	SubscriptionURL string         `gorm:"size:500" json:"subscriptionUrl"` // 订阅令牌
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
	XrayAPIPort   int            `gorm:"default:10086" json:"xrayApiPort"` // Xray API 端口 (xray-proxy)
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
	Flow          string    `gorm:"size:50" json:"flow"`     // VLESS/Trojan flow: xtls-rprx-vision, etc.
	Address       string    `gorm:"size:255" json:"address"`
	Port          int       `json:"port"`
	PortModified  bool      `gorm:"default:false" json:"portModified"`
	AlterID       int       `gorm:"default:0" json:"alterId"`
	Transport     string    `gorm:"size:50;default:tcp" json:"transport"` // tcp, ws, h2, grpc, quic, httpupgrade, splithttp, xhttp
	Path          string    `gorm:"size:255" json:"path"`
	Host          string    `gorm:"size:255" json:"host"`
	TLS           bool      `gorm:"default:false" json:"tls"`
	SNI           string    `gorm:"size:255" json:"sni"`
	StreamSecurity string   `gorm:"size:20" json:"streamSecurity"` // tls, reality, none

	// TLS/REALITY 高级参数
	Fingerprint    string `gorm:"size:50" json:"fingerprint"`    // tls fingerprint: chrome, firefox, safari, ios, android, edge, qq
	ALPN           string `gorm:"size:100" json:"alpn"`          // alpn values, comma separated: h2,http/1.1
	AllowInsecure  bool   `json:"allowInsecure"`                 // 是否允许不安全连接
	RealityDest          string `gorm:"size:255" json:"realityDest"`           // REALITY dest
	RealityXver          uint32 `gorm:"default:0" json:"realityXver"`         // REALITY xver
	RealityShortID       string `gorm:"size:500" json:"realityShortId"`       // REALITY short ID (逗号分隔, 对应 shortIds 数组)
	RealitySpiderX       string `gorm:"size:255" json:"realitySpiderX"`       // REALITY SpiderX
	RealityPrivateKey    string `gorm:"size:255" json:"realityPrivateKey"`    // REALITY private key (服务端必需)
	RealityServerNames   string `gorm:"size:500" json:"realityServerNames"`   // REALITY server names (逗号分隔, 对应 serverNames 数组)
	RealityPublicKey     string `gorm:"size:255" json:"realityPublicKey"`     // REALITY public key (客户端订阅需要)

	// Sniffing 设置
	SniffingEnabled      bool   `gorm:"default:true" json:"sniffingEnabled"`    // 是否启用 sniffing
	SniffingDestOverride string `gorm:"size:200" json:"sniffingDestOverride"` // 逗号分隔的 destOverride (如 http,tls,quic)
	SniffingRouteOnly    bool   `gorm:"default:true" json:"sniffingRouteOnly"`  // sniffing routeOnly

	// 传输层高级参数
	ServiceName   string `gorm:"size:255" json:"serviceName"`   // gRPC serviceName
	HeaderType    string `gorm:"size:50" json:"headerType"`     // TCP header type: http
	QuicSecurity  string `gorm:"size:50" json:"quicSecurity"`   // QUIC encryption: aes-128-gcm, chacha20-poly1305, none
	QuicKey       string `gorm:"size:255" json:"quicKey"`       // QUIC encryption key
	QuicType      string `gorm:"size:50" json:"quicType"`       // QUIC header type: srtp, utp, wechat-video, dtls, wireguard
	GrpcMultiMode bool   `json:"grpcMultiMode"`                  // gRPC multi mode
	GrpcIdleTimeout int  `gorm:"default:0" json:"grpcIdleTimeout"` // gRPC idle timeout (seconds)
	GrpcHealthCheck bool `json:"grpcHealthCheck"`                // gRPC health check
	GrpcPermitWithoutStream bool `json:"grpcPermitWithoutStream"` // gRPC permit without stream
	HTTPUpHost    string `gorm:"size:255" json:"httpUpHost"`     // httpupgrade host header
	HTTPUpPath    string `gorm:"size:255" json:"httpUpPath"`     // httpupgrade path
	HTTPOptions   string `gorm:"size:500" json:"httpOptions"`    // xhttp options JSON
	XHTTPMode     string `gorm:"column:x_http_mode;size:50" json:"xhttpMode"`       // xhttp mode: stream, stream-up, stream-down, stream-one-way
	XHTTPPRName   string `gorm:"column:x_http_pr_name;size:50" json:"xhttpPrName"`     // xhttp PR name
	XHTTPExtra    string `gorm:"column:x_http_extra;size:500" json:"xhttpExtra"`     // xhttp extra JSON

	// 协议特定参数
	Method       string `gorm:"size:20" json:"method"`            // Shadowsocks cipher: aes-256-gcm, aes-128-gcm, chacha20-ietf-poly1305, 2022-blake3-aes-128-gcm, etc.
	UserLevel    uint32 `gorm:"default:0" json:"userLevel"`       // User level for routing
	TrojanFlood  bool   `json:"trojanFlood"`                      // Trojan flood (padding)
	VMessNet     string `gorm:"size:50" json:"vmessNet"`          // VMess fallback network

	// 前置节点（链式代理）
	ParentNodeType string `gorm:"size:20;default:''" json:"parentNodeType"` // node: 其他节点, group: 模板中的中间节点组
	ParentNodeId   uint   `gorm:"default:0" json:"parentId"`                 // 前置节点 ID (parentNodeType=node 时有效)

	// 其他参数
	Listen       string `gorm:"size:255" json:"listen"`           // Bind address (e.g., 127.0.0.1)
	Enable       bool   `gorm:"default:true" json:"enable"`
	Sort         int    `gorm:"default:0" json:"sort"`
	Remark       string `gorm:"size:255" json:"remark"`
	Config       string `gorm:"type:text" json:"config"` // JSON 配置
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`

	// 关联
	Server *Server `gorm:"foreignKey:ServerID" json:"server,omitempty"`
	Owner  *User   `gorm:"foreignKey:OwnerID" json:"owner,omitempty"`
}

// NodeUser 节点用户关联模型
type NodeUser struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	NodeID    uint      `gorm:"index" json:"nodeId"`
	UserID    uint      `gorm:"index" json:"userId"`
	Email     string    `gorm:"size:100" json:"email"` // 用户邮箱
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

// GlobalSetting 全局配置表
type GlobalSetting struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Key       string    `gorm:"uniqueIndex;size:100" json:"key"`
	Value     string    `gorm:"type:text" json:"value"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
