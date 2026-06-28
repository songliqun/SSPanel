# SSPanel - Xray 面板管理系统

基于 Go + Vue 3 实现的 Xray 代理面板管理系统，支持多服务器节点管理、用户订阅分发、自动流量监控等功能。

## 功能特性

### 核心功能

- **Xray API 服务管理** — 添加和管理多个远程 Xray API 服务，支持连接测试、配置同步
- **节点管理** — 支持 VMess、VLESS、Trojan、Shadowsocks 协议；传输层支持 TCP、WebSocket、gRPC、HTTPUpgrade、SplitHTTP/xHTTP；安全层支持 TLS、REALITY
- **用户管理** — 双角色系统（管理员 / 普通用户），支持流量限制、到期时间设置、节点分配
- **Clash 订阅分发** — 基于模板自动生成 Clash 订阅配置，支持链式代理（前置节点）、回环地址自动解析为公网 IP
- **后台流量监控** — 定时轮询各服务器流量，用户超量时自动禁用并从 Xray 移除
- **统计面板** — 总览统计、用户统计、流量统计、操作日志

### 用户端功能

- 个人信息查看与编辑、密码修改
- 查看已分配的节点列表及 UUID
- 获取个人订阅地址
- 流量使用进度可视化

### 管理员功能

- 服务器（Xray API 服务）的增删改查
- 节点的完整 CRUD，支持生成 X25519 密钥对
- 用户的增删改查，批量分配/调整节点
- 查看各维度统计数据与操作日志
- 系统设置（订阅模板 Free URL 配置）

## 技术栈

### 后端
- **Go 1.26** + **Gin** Web 框架
- **GORM** ORM + **SQLite** 数据库
- **JWT** 认证（`golang-jwt/jwt/v5`）
- **gRPC** 通信（与远程 Xray API 交互）
- 前端资源通过 `embed` 嵌入二进制

### 前端
- **Vue 3** + **TypeScript** + **Vite**
- **Element Plus** UI 组件库
- **Vue Router** 路由（含角色鉴权守卫）
- **Axios** HTTP 客户端

## 数据模型

```
User              — 用户（管理员/普通用户，含流量限制、到期时间、订阅令牌）
Server            — Xray API 服务（远程服务器地址、API 端口、API Key）
Node              — 节点（协议、传输层、安全层、REALITY 参数等）
NodeUser          — 节点-用户关联（UUID、流量、流控、启用状态）
TrafficStat       — 流量统计记录（按日期）
OperationLog      — 操作日志
GlobalSetting     — 全局配置（key-value）
```

## 项目结构

```
SSPanel/
├── backend/                              # Go 后端
│   ├── cmd/server/main.go                # 主程序入口（路由注册、服务器启动）
│   ├── data/config.yaml                  # 订阅模板（Clash 配置）
│   ├── internal/
│   │   ├── config/config.go              # 配置加载（YAML + 环境变量）
│   │   ├── database/database.go          # SQLite 数据库初始化
│   │   ├── frontend/                     # 嵌入的前端静态资源
│   │   ├── middleware/auth.go            # JWT 认证 + 管理员权限中间件
│   │   ├── models/models.go              # GORM 数据模型
│   │   └── services/
│   │       ├── auth.go                   # 认证服务（登录、注册、个人信息）
│   │       ├── server.go                 # 服务器管理服务
│   │       ├── node.go                   # 节点管理服务
│   │       ├── user.go                   # 用户管理服务
│   │       ├── stats.go                  # 统计服务
│   │       ├── settings.go               # 系统设置
│   │       ├── subscription.go           # Clash 订阅生成
│   │       ├── traffic_monitor.go        # 后台流量监控
│   │       ├── xray_api_client.go        # Xray API gRPC 客户端
│   │       └── xray_api_service.go       # Xray API 服务管理
│   └── go.mod
├── frontend/                             # Vue 3 前端（源码）
│   ├── src/
│   │   ├── api/                          # API 封装
│   │   ├── layouts/MainLayout.vue        # 主布局（侧边栏、角色菜单）
│   │   ├── router/index.ts               # 路由配置（含鉴权守卫）
│   │   ├── store/user.ts                 # 用户状态管理
│   │   └── views/
│   │       ├── Login.vue                 # 登录页
│   │       ├── UserDashboard.vue         # 用户端面板
│   │       ├── Dashboard.vue             # 管理员仪表盘
│   │       ├── Servers.vue               # 服务器管理
│   │       ├── Nodes.vue                 # 节点管理
│   │       ├── Users.vue                 # 用户管理
│   │       ├── Stats.vue                 # 统计信息
│   │       └── Settings.vue              # 系统设置
│   ├── package.json
│   └── vite.config.ts
└── README.md
```

## 快速开始

### 前置要求

- **Go 1.26+**
- **Node.js 18+**

### 构建步骤

```bash
# 1. 构建前端
cd frontend
npm install
npm run build

# 2. 复制前端构建产物到后端嵌入目录
cp -r dist/* ../backend/internal/frontend/dist/

# 3. 构建并启动后端
cd ../backend
go build -o ../ss-panel ./cmd/server
cd ..
./ss-panel
```

启动后访问 `http://localhost:<port>/login`（默认端口见配置）。

### 订阅模板

后端 `data/config.yaml` 为 Clash 订阅模板，支持以下占位符：

| 占位符 | 说明 |
|--------|------|
| `{{node_info}}` | 用户节点的代理配置（YAML 流式格式） |
| `{{node_name}}` | 节点名称列表（用于 proxy-groups） |
| `{{free_url}}` | 代理提供商订阅地址（可在系统设置中配置） |

模板中若包含 `中间节点` 节点组，启用"前置节点 → 组"模式的节点会自动生成链式代理配置。

## API 端点

### 认证（无需登录）

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/auth/login` | 登录 |
| POST | `/api/v1/auth/register` | 注册 |

### 订阅（公开路由，通过令牌识别用户）

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/sub/:token` | 获取 Clash 订阅配置 |

### 用户个人接口（需登录）

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/user/profile` | 获取个人信息 |
| PUT | `/api/v1/user/profile` | 更新个人信息 |
| POST | `/api/v1/user/change-password` | 修改密码 |
| GET | `/api/v1/user/nodes` | 查看已分配节点 |
| GET | `/api/v1/user/subscription-url` | 获取订阅地址 |

### 管理员接口（需管理员权限）

| 模块 | 方法 | 路径 | 说明 |
|------|------|------|------|
| **服务器** | GET | `/api/v1/servers` | 服务器列表 |
| | POST | `/api/v1/servers` | 创建服务器 |
| | GET | `/api/v1/servers/:id` | 服务器详情 |
| | PUT | `/api/v1/servers/:id` | 更新服务器 |
| | DELETE | `/api/v1/servers/:id` | 删除服务器 |
| | POST | `/api/v1/servers/:id/test` | 测试连接 |
| **节点** | GET | `/api/v1/nodes` | 节点列表 |
| | POST | `/api/v1/nodes` | 创建节点 |
| | GET | `/api/v1/nodes/:id` | 节点详情 |
| | PUT | `/api/v1/nodes/:id` | 更新节点 |
| | DELETE | `/api/v1/nodes/:id` | 删除节点 |
| | POST | `/api/v1/nodes/:id/toggle` | 切换启用状态 |
| | POST | `/api/v1/nodes/generate-reality-keys` | 生成 X25519 密钥对 |
| **用户** | GET | `/api/v1/users` | 用户列表 |
| | POST | `/api/v1/users` | 创建用户 |
| | GET | `/api/v1/users/:id` | 用户详情 |
| | PUT | `/api/v1/users/:id` | 更新用户 |
| | DELETE | `/api/v1/users/:id` | 删除用户 |
| | GET | `/api/v1/users/:id/nodes` | 用户已分配节点 |
| | PUT | `/api/v1/users/:id/nodes` | 批量设置节点 |
| | GET | `/api/v1/users/:id/subscription-url` | 获取用户订阅地址 |
| **Xray API 服务** | GET | `/api/v1/xray/services` | 服务列表 |
| | POST | `/api/v1/xray/services` | 创建服务 |
| | POST | `/api/v1/xray/services/:id/sync` | 同步配置到 Xray |
| | GET | `/api/v1/xray/services/:id/traffic` | 获取流量统计 |
| | POST | `/api/v1/xray/services/:id/reset-traffic` | 重置流量 |
| **统计** | GET | `/api/v1/stats/overview` | 概览统计 |
| | GET | `/api/v1/stats/users` | 用户统计 |
| | GET | `/api/v1/stats/traffic` | 流量统计 |
| | GET | `/api/v1/stats/logs` | 操作日志 |
| **设置** | GET | `/api/v1/settings` | 获取设置 |
| | PUT | `/api/v1/settings` | 更新设置 |

## 配置

### 环境变量

| 变量名 | 说明 | 默认值 |
|--------|------|--------|
| `PORT` | 服务监听端口 | `8080` |
| `JWT_SECRET` | JWT 签名密钥 | *(需自行设置)* |
| `DATABASE_PATH` | SQLite 数据库路径 | `data/xray_panel.db` |
| `LOG_LEVEL` | 日志级别 | `debug` |

### 命令行参数

```bash
./ss-panel -port 7890
```

### 订阅模板配置

`data/config.yaml` 为 Clash 配置模板，系统会根据用户分配的节点自动填充占位符。Free URL 可通过管理后台的"系统设置"页面配置。

## 后台任务

### 流量监控

服务启动后自动启动后台流量监控协程，默认每 **60 秒**轮询一次：

1. 连接所有已启用的服务器，通过 Xray API 获取用户流量
2. 汇总各用户跨节点的总流量
3. 与用户的流量限制对比
4. 对超限用户：禁用对应的 NodeUser 记录，并从 Xray 中移除

## 许可证

MIT License
