# Xray Panel - 多服务器节点管理系统

基于 Go + Vue 实现的 Xray 面板管理系统，支持管理多台服务器的节点。

## 功能特性

- **多服务器管理**：支持添加和管理多台远程服务器
- **节点管理**：支持 VMess、VLESS、Trojan、Shadowsocks 等协议
- **用户管理**：支持多用户系统和权限控制
- **Xray 配置管理**：可视化配置和重载 Xray
- **流量统计**：用户流量和服务器统计
- **响应式前端**：基于 Vue 3 + Element Plus

## 技术栈

### 后端
- Go 1.21+
- Gin Web Framework
- GORM ORM
- SQLite 数据库
- JWT 认证

### 前端
- Vue 3
- TypeScript
- Vite
- Element Plus
- Pinia 状态管理
- Axios

## 项目结构

```
SSPanel/
├── backend/                          # Go 后端
│   ├── frontend/                     # 前端构建输出目录
│   │   └── dist/                     # Vite 构建产物
│   ├── cmd/server/main.go           # 主程序入口
│   ├── internal/
│   │   ├── config/config.go         # 配置管理
│   │   ├── database/database.go     # 数据库连接
│   │   ├── models/models.go         # 数据模型
│   │   ├── middleware/auth.go       # JWT 认证中间件
│   │   └── services/                # 业务逻辑层
│   │       ├── auth.go              # 认证服务
│   │       ├── server.go            # 服务器管理服务
│   │       ├── node.go              # 节点管理服务
│   │       ├── user.go              # 用户管理服务
│   │       ├── xray.go              # Xray 配置管理服务
│   │       └── stats.go             # 统计服务
│   └── go.mod
├── frontend/                         # Vue 3 前端（源码）
│   ├── src/
│   │   ├── api/                     # API 封装
│   │   ├── router/index.ts          # Vue Router
│   │   ├── store/user.ts            # Pinia 状态管理
│   │   ├── layouts/MainLayout.vue   # 主布局
│   │   └── views/                   # 页面组件
│   │       ├── Login.vue            # 登录页
│   │       ├── Dashboard.vue        # 仪表盘
│   │       ├── Servers.vue          # 服务器管理
│   │       ├── Nodes.vue            # 节点管理
│   │       ├── Users.vue            # 用户管理
│   │       ├── XrayConfig.vue       # Xray 配置
│   │       └── Stats.vue            # 统计信息
│   ├── package.json
│   └── vite.config.ts
├── start.bat                         # Windows 一键启动脚本
├── run.bat                           # Windows 快速启动脚本
├── start.sh                          # Linux/Mac 启动脚本
├── Makefile                          # Make 构建文件
├── Dockerfile                        # Docker 构建文件
├── docker-compose.yml               # Docker 编排
├── install.sh                        # Linux 安装脚本
└── README.md                         # 项目文档
```

## Windows 环境快速开始

### 前置要求

1. **Node.js** - 下载地址: https://nodejs.org/
2. **Go** - 下载地址: https://golang.org/dl/

### 方式一：一键启动（推荐）

双击运行 `start.bat`，脚本将自动：
1. 安装前端依赖并构建
2. 将前端构建文件复制到后端
3. 编译后端程序
4. 启动服务

访问 http://localhost:8080/frontend

### 方式二：快速启动

如果已经运行过一次 `start.bat`，可以直接运行 `run.bat` 快速启动。

### 方式三：手动构建

```cmd
:: 1. 构建前端
cd frontend
npm install
npm run build

:: 2. 复制前端文件到后端
xcopy /E /Y dist\* ..\frontend\dist\

:: 3. 构建并启动后端
cd ..\backend
go build -o ..\xray-panel.exe .\cmd\server
cd ..
xray-panel.exe
```

## Linux/Mac 环境快速开始

### 方式一：使用启动脚本

```bash
chmod +x start.sh
./start.sh
```

### 方式二：使用 Make

```bash
make build
./xray-panel
```

## Docker 部署

```bash
docker-compose up -d
```

访问 `http://localhost:8080/frontend`

## 环境变量

| 变量名 | 说明 | 默认值 |
|--------|------|--------|
| PORT | 服务端口 | 8080 |
| JWT_SECRET | JWT 密钥 | xray-panel-secret-key-change-in-production |
| DATABASE_PATH | 数据库路径 | data/xray_panel.db |
| XRAY_PATH | Xray 可执行文件路径 | /usr/bin/xray |
| LOG_LEVEL | 日志级别 | debug |

## API 文档

### 认证

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | /api/v1/auth/login | 登录 |
| POST | /api/v1/auth/register | 注册 |

### 服务器

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/servers | 获取服务器列表 |
| POST | /api/v1/servers | 创建服务器 |
| GET | /api/v1/servers/:id | 获取服务器详情 |
| PUT | /api/v1/servers/:id | 更新服务器 |
| DELETE | /api/v1/servers/:id | 删除服务器 |

### 节点

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/nodes | 获取节点列表 |
| POST | /api/v1/nodes | 创建节点 |
| GET | /api/v1/nodes/:id | 获取节点详情 |
| PUT | /api/v1/nodes/:id | 更新节点 |
| DELETE | /api/v1/nodes/:id | 删除节点 |
| POST | /api/v1/nodes/:id/toggle | 切换节点状态 |

### 用户

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/users | 获取用户列表 |
| POST | /api/v1/users | 创建用户 |
| GET | /api/v1/users/:id | 获取用户详情 |
| PUT | /api/v1/users/:id | 更新用户 |
| DELETE | /api/v1/users/:id | 删除用户 |

### Xray

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/xray/config | 获取 Xray 配置 |
| POST | /api/v1/xray/config | 更新 Xray 配置 |
| POST | /api/v1/xray/sync/:id | 同步配置到服务器 |
| POST | /api/v1/xray/sync-node/:id | 同步节点用户到Xray |
| POST | /api/v1/xray/reload/:id | 测试服务器Xray API连接 |
| GET | /api/v1/xray/traffic/:id | 获取服务器流量统计 |
| POST | /api/v1/xray/reset-traffic/:id | 重置服务器流量 |

### 统计

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/stats/overview | 获取概览统计 |
| GET | /api/v1/stats/users | 获取用户统计 |
| GET | /api/v1/stats/traffic | 获取流量统计 |

## 许可证

MIT License

## 贡献

欢迎提交 Issue 和 Pull Request！
