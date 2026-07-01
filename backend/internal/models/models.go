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
	UUID            string         `gorm:"size:100" json:"uuid"`
	Role            string         `gorm:"size:20;default:user" json:"role"`
	IsActive        bool           `gorm:"default:true" json:"isActive"`
	LastLoginAt     time.Time      `json:"lastLoginAt"`
	ExpiresAt       time.Time      `json:"expiresAt"`
	TrafficLimit    int64          `gorm:"default:0" json:"trafficLimit"`
	TrafficUsed     int64          `gorm:"default:0" json:"trafficUsed"`
	EnableFreeNode  bool           `gorm:"default:false" json:"enableFreeNode"`
	SubscriptionURL string         `gorm:"size:500" json:"subscriptionUrl"`
	Nodes           []Node         `gorm:"foreignKey:OwnerID" json:"nodes,omitempty"`
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
}

// Server Xray API服务模型（管理远程Xray API服务）
type Server struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	Name        string         `gorm:"size:100" json:"name"`
	Host        string         `gorm:"size:255" json:"host"`
	XrayAPIPort int            `gorm:"default:10086" json:"xrayApiPort"`
	XrayAPIKey  string         `gorm:"size:100" json:"xrayApiKey"`
	IsEnabled   bool           `gorm:"default:true" json:"isEnabled"`
	IsOnline    bool           `gorm:"default:false" json:"isOnline"`
	Description string         `gorm:"size:500" json:"description"`
	Nodes       []Node         `gorm:"foreignKey:ServerID" json:"nodes,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// Node 节点模型
type Node struct {
	ID           uint      `gorm:"primaryKey;column:id" json:"id"`
	ServerID     uint      `gorm:"index;column:server_id" json:"serverId"`
	OwnerID      uint      `gorm:"index;column:owner_id" json:"ownerId"`
	Name         string    `gorm:"size:100;column:name" json:"name"`
	Protocol     string    `gorm:"size:20;column:protocol" json:"protocol"`
	Flow         string    `gorm:"size:50;column:flow" json:"flow"`
	Address      string    `gorm:"size:255;column:address" json:"address"`
	Port         int       `gorm:"column:port" json:"port"`
	AlterID      int       `gorm:"default:0;column:alter_id" json:"alterId"`
	Transport    string    `gorm:"size:50;default:tcp;column:transport" json:"transport"`
	Path         string    `gorm:"size:255;column:path" json:"path"`
	Host         string    `gorm:"size:255;column:host" json:"host"`
	SNI          string    `gorm:"size:255;column:sni" json:"sni"`
	StreamSecurity string  `gorm:"size:20;column:stream_security" json:"streamSecurity"`

	// TLS 参数
	Fingerprint   string `gorm:"size:50;column:fingerprint" json:"fingerprint"`
	ALPN          string `gorm:"size:100;column:alpn" json:"alpn"`
	AllowInsecure bool   `gorm:"column:allow_insecure" json:"allowInsecure"`

	// REALITY 参数 (仅 VLESS)
	RealityDest      string `gorm:"size:255;column:reality_dest" json:"realityDest"`
	RealityXver      uint32 `gorm:"default:0;column:reality_xver" json:"realityXver"`
	RealityShortID   string `gorm:"size:500;column:reality_short_id" json:"realityShortId"`
	RealitySpiderX   string `gorm:"size:255;column:reality_spider_x" json:"realitySpiderX"`
	RealityPrivateKey string `gorm:"size:255;column:reality_private_key" json:"realityPrivateKey"`
	RealityPublicKey string `gorm:"size:255;column:reality_public_key" json:"realityPublicKey"`
	RealityServerNames string `gorm:"size:500;column:reality_server_names" json:"realityServerNames"`

	// Sniffing 设置
	SniffingEnabled      bool   `gorm:"default:true;column:sniffing_enabled" json:"sniffingEnabled"`
	SniffingDestOverride string `gorm:"size:200;column:sniffing_dest_override" json:"sniffingDestOverride"`
	SniffingRouteOnly    bool   `gorm:"default:true;column:sniffing_route_only" json:"sniffingRouteOnly"`

	// 传输层核心参数
	ServiceName    string `gorm:"size:255;column:service_name" json:"serviceName"`
	HeaderType     string `gorm:"size:50;column:header_type" json:"headerType"`
	GrpcMultiMode  bool   `gorm:"column:grpc_multi_mode" json:"grpcMultiMode"`
	HTTPUpHost     string `gorm:"size:255;column:http_up_host" json:"httpUpHost"`
	HTTPUpPath     string `gorm:"size:255;column:http_up_path" json:"httpUpPath"`
	WsHeartbeatPeriod uint32 `gorm:"column:ws_heartbeat_period" json:"wsHeartbeatPeriod"`
	KcpMtu         uint32 `gorm:"default:1350;column:kcp_mtu" json:"kcpMtu"`
	KcpTti         uint32 `gorm:"default:50;column:kcp_tti" json:"kcpTti"`
	KcpUplinkCapacity  uint32 `gorm:"default:5;column:kcp_uplink_capacity" json:"kcpUplinkCapacity"`
	KcpDownlinkCapacity uint32 `gorm:"default:20;column:kcp_downlink_capacity" json:"kcpDownlinkCapacity"`

	// Hysteria 传输参数 (仅 core)
	HysteriaUdpIdleTimeout int64 `gorm:"default:60;column:hysteria_udp_idle_timeout" json:"hysteriaUdpIdleTimeout"`
	HysteriaVersion        int   `gorm:"column:hysteria_version" json:"hysteriaVersion"`

	// SplitHTTP 核心参数
	SplitHTTPMode    string `gorm:"size:20;column:split_http_mode" json:"splitHTTPMode"`
	SplitHTTPHeaders string `gorm:"size:500;column:split_http_headers" json:"splitHTTPHeaders"`

	// 协议特定参数
	Method    string `gorm:"size:20;column:method" json:"method"`
	UserLevel uint32 `gorm:"default:0;column:user_level" json:"userLevel"`

	// 前置节点（链式代理）
	ParentNodeType string `gorm:"size:20;default:'';column:parent_node_type" json:"parentNodeType"`
	ParentNodeId   uint   `gorm:"default:0;column:parent_node_id" json:"parentId"`

	// 其他参数
	Listen    string `gorm:"size:255;column:listen" json:"listen"`
	Enable    bool   `gorm:"default:true;column:enable" json:"enable"`
	Sort      int    `gorm:"default:0;column:sort" json:"sort"`
	Remark    string `gorm:"size:255;column:remark" json:"remark"`
	Config    string `gorm:"type:text;column:config" json:"config"`
	CreatedAt time.Time
	UpdatedAt time.Time

	// 关联
	Server *Server `gorm:"foreignKey:ServerID" json:"server,omitempty"`
	Owner  *User   `gorm:"foreignKey:OwnerID" json:"owner,omitempty"`
}

// NodeUser 节点用户关联模型
type NodeUser struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	NodeID    uint      `gorm:"index" json:"nodeId"`
	UserID    uint      `gorm:"index" json:"userId"`
	Email     string    `gorm:"size:100" json:"email"`
	Sort      int       `gorm:"default:0" json:"sort"`
	Enable    bool      `gorm:"default:true" json:"enable"`
	Flow      string    `gorm:"size:20;default:''" json:"flow"`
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
	Date      string    `gorm:"size:10" json:"date"`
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

// TrafficSnapshot 流量快照（按时间序列记录）
type TrafficSnapshot struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	ServerID   uint      `gorm:"index" json:"serverId"`
	ServerName string    `gorm:"size:100" json:"serverName"`
	NodeID     uint      `gorm:"index" json:"nodeId"`
	NodeName   string    `gorm:"size:100" json:"nodeName"`
	TotalDL    int64     `json:"totalDl"`
	TotalUL    int64     `json:"totalUl"`
	Timestamp  time.Time `gorm:"index" json:"timestamp"`
	CreatedAt  time.Time `json:"createdAt"`
}
