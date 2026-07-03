# SSPanel

轻量级 Xray 面板管理系统，一套二进制，多节点统一管理。

## 项目亮点

- **轻量单文件部署** — 后端编译为单个可执行文件，SQLite 存储，无外部依赖，拷贝即用
- **分布式节点管理** — 通过 xray-proxy 支持远程节点独立部署，一个面板集中管理多个地理位置的节点
- **协议全面** — 支持 VMess、VLESS、Trojan、Shadowsocks；传输层支持 TCP / WebSocket / gRPC / HTTPUpgrade / SplitHTTP(xHTTP)；安全层支持 TLS / REALITY
- **实时流量流式推送** — xray-proxy 通过 gRPC 服务端流式推送用户流量增量到面板，低延迟、实时累加，超限用户自动禁用并从 Xray 中移除
- **Clash 订阅分发** — 基于模板自动生成 Clash 配置，支持链式代理（前置节点）和免费订阅接入
- **双角色权限** — 管理员完整管理面板，普通用户自助查看节点、订阅地址和流量使用情况

## 功能概览

| 模块 | 功能 |
|------|------|
| 节点管理 | 全协议支持，节点增删改查，REALITY 密钥一键生成 |
| 用户管理 | 流量限制、到期时间、节点分配，批量操作 |
| 订阅分发 | Clash 订阅自动生成，支持链式代理和回环地址自动解析 |
| 流量监控 | gRPC 流式推送，实时增量累加，超限自动禁用，断线自动重连 |
| 统计面板 | 总览统计、流量趋势、操作日志 |
| Xray 代理 | 远程节点通过 xray-proxy 接入，gRPC 代理 + HTTP 管理统一管理（统一端口） |

## 架构说明

```
┌──────────────┐     gRPC 流式连接      ┌──────────────────┐
│              │  ← 流量增量推送 ←       │                  │
│  SS-Panel    │  ← 管理指令下发 ←       │  xray-proxy #1   │──→ Xray-core ──→ 用户
│  (主面板)     │                         │  (统一端口 10086) │
│              │  ← 管理指令下发 ←       │                  │
└──────────────┘                         └──────────────────┘
                                              │
                                              │
                                     ┌──────────────────┐
                                     │                  │
                                     │  xray-proxy #N   │──→ Xray-core ──→ 用户
                                     │  (统一端口 10086) │
                                     └──────────────────┘
```

xray-proxy 在单个端口上同时提供三种服务：
- **gRPC 代理** — 转发 Xray API 调用（添加/删除用户等）
- **HTTP 管理** — 健康检查、节点状态查询
- **流量流式推送** — 定时轮询 Xray 统计信息，通过 gRPC 服务端流式推送流量增量给面板

## 编译

### 前置要求

- Go 1.22+
- Node.js 18+（仅首次构建前端需要）

### 编译步骤

```bash
# 1. 构建前端
cd frontend && npm install && npm run build

# 2. 将前端产物复制到后端嵌入目录
cp -r dist/* ../backend/internal/frontend/dist/

# 3. 编译主面板
cd ../backend && go build -o ../publish/ss-panel -trimpath -ldflags="-s -w" ./cmd/server

# 4. 编译 xray-proxy（可选，远程节点使用）
cd ../xray-proxy && go build -o ../publish/xray-proxy -trimpath -ldflags="-s -w" ./cmd/server
```

编译完成后 `publish/` 目录下会有两个可执行文件：
- **ss-panel** — 主面板，包含 Web 管理界面
- **xray-proxy** — 远程代理，部署在远程服务器上用于集中管理

> **注意**：使用前需将 `backend/data/config.yaml`（Clash 订阅模板）复制到主面板同级目录下的 `data/` 文件夹中。

## 快速使用

### 启动主面板

```bash
# 启动主面板
./ss-panel
# 访问 http://localhost:8080
```

> **注意**：只有用户名为 `admin` 且为第一个注册的账号才会成为管理员（`admin` 角色），拥有完整的面板管理权限。后续注册的账号默认为普通用户。

### 部署 xray-proxy

```bash
# 1. 将 xray-proxy 可执行文件和 config.yaml 放到远程服务器
# 2. 在 data/ 目录下放置 xray 二进制文件
# 3. 启动
./xray-proxy
# 默认监听 0.0.0.0:10086
```

xray-proxy 运行时需要以下文件：
- 将 `xray-proxy/config.yaml` 复制到运行目录，用于配置监听端口和 API Key
- 将 `xray-proxy/data/` 目录复制到运行目录
- `data/` 下的 **xray** 二进制文件需要自行前往 [Xray-core 官网](https://github.com/XTLS/Xray-core/releases) 下载对应平台版本，或自行编译后放入

### xray-proxy 环境变量配置

xray-proxy 支持通过环境变量覆盖配置：

| 环境变量 | 说明 | 默认值 |
|----------|------|--------|
| `XRAY_PROXY_LISTEN` | 统一监听地址 | `0.0.0.0:10086` |
| `XRAY_API_PORT` | Xray API gRPC 端口 | `10085` |
| `XRAY_API_KEY` | 认证 API Key | `xray-proxy-secret-key` |
| `XRAY_BINARY` | Xray 二进制路径（留空使用嵌入） | - |
| `XRAY_CONFIG` | Xray 配置文件路径（留空使用嵌入） | - |

## 技术栈

- **后端**: Go + Gin + GORM + SQLite
- **前端**: Vue 3 + TypeScript + Element Plus + Vite
- **通信**: gRPC（与 Xray API 交互）+ gRPC 服务端流式（实时流量推送）

## License

MIT
