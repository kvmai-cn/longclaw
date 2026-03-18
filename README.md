# Longclaw - 多通道智能体消息聚合系统

![Project Icon](https://img.shields.io/badge/Longclaw-Go-blue.svg)

## 项目简介
Longclaw是一个用Go语言开发的多通道智能体消息聚合系统，致力于打通消息渠道与AI智能体之间的壁垒。

### 项目名称由来
**Longclaw（长爪）**之所以得此名字，是因为它的"爪子特别长"——能够深入不同的消息通道，同时伸向各种智能体服务，实现跨平台的消息流转与智能处理。

## 核心能力

### 1. 消息通道支持
- **QQ** - 支持QQ机器人消息收发
- **飞书** - 支持飞书机器人消息收发
- 扩展性强，可轻松接入更多消息平台

### 2. 智能体支持
- **trae-cn-win** - 支持 Trae 中国版智能体集成
- 统一的智能体调用接口
- 支持智能体消息转发和处理

## 核心功能

### 1. 消息通道（Message Channels）
- 支持对接QQ机器人
- 支持对接飞书机器人
- 可扩展其他消息平台
- 统一的消息接收和发送接口

### 3. Web API
- `POST /api/broadcast` - 广播消息到指定通道
  - 参数：`channel` - 通道名称（如：qq、feishu），可选
  - 参数：`to` - 接收者标识（如QQ用户ID、飞书用户ID等），可选
  - 参数：`content` - 消息内容，必填
- `POST /api/chat` - 调用智能体进行对话
  - 参数：`message` - 对话消息内容
  - 参数：`user_id` - 用户标识（可选）
  - 参数：`context` - 上下文信息（可选）
- `GET /health` - 健康检查接口

## 项目结构
```
longclaw/
├── cmd/
│   └── main.go              # 程序入口
├── config/
│   └── config.json          # 配置文件
├── internal/
│   ├── config/              # 配置加载
│   ├── channel/             # 消息通道接口和实现
│   ├── agent/               # Agent通道接口和实现
│   ├── api/                 # Web API
│   └── router/              # 路由配置
├── pkg/
│   └── logger/              # 日志工具
├── go.mod
├── go.sum
└── README.md
```

## 配置文件说明

配置文件位于 `config/config.json`，支持以下配置项：

### 服务器配置
```json
{
  "server": {
    "port": 8080,
    "mode": 0
  }
}
```
- `port` - 服务监听端口
- `mode` - 运行模式：0=调试模式，1=生产模式

### 通道配置

#### QQ通道
```json
{
  "channels": {
    "qq": {
      "enabled": true,
      "bot_token": "your_qq_bot_token",
      "app_id": "your_app_id",
      "app_secret": "your_app_secret",
      "sandbox": false
    }
  }
}
```

#### 飞书通道
```json
{
  "channels": {
    "feishu": {
      "enabled": true,
      "app_id": "cli_xxxxx",
      "app_secret": "your_feishu_app_secret",
      "encrypt_key": "your_encrypt_key",
      "verification_token": "your_verification_token"
    }
  }
}
```

### 智能体配置

#### Trae CN Win 智能体
```json
{
  "agents": {
    "default_agent": "trae-cn-win",
    "trae-cn-win": {
      "path": "C:\\path\\to\\trae.exe",
      "port": "9222",
      "server_port": 8081
    }
  }
}
```

**注意**：当前支持的智能体为 **trae-cn-win**，通过 CDP 协议与 Trae 中国版桌面应用集成。

## 快速开始

### 1. 环境准备
- Go 1.21+
- Git

### 2. 安装依赖
```bash
go mod download
```

### 3. 配置文件
编辑 `config/config.json`，配置所需的通道和智能体信息。

### 4. 启动服务
```bash
# 直接运行
go run cmd/main.go

# 或编译后运行
go build -o longclaw.exe cmd/main.go
./longclaw.exe
```

### 5. API调用示例

#### 健康检查
```bash
curl http://localhost:8080/health
```

#### 广播消息到所有通道
```bash
curl -X POST http://localhost:8080/api/broadcast \
  -H "Content-Type: application/json" \
  -d '{"content": "Hello Longclaw!"}'
```

#### 发送到指定通道（QQ）
```bash
curl -X POST http://localhost:8080/api/broadcast \
  -H "Content-Type: application/json" \
  -d '{"channel": "qq", "to": "123456", "content": "Hello QQ!"}'
```

#### 调用智能体对话
```bash
curl -X POST http://localhost:8080/api/chat \
  -H "Content-Type: application/json" \
  -d '{"message": "你好，介绍一下自己"}'
```

#### 带用户上下文的智能体对话
```bash
curl -X POST http://localhost:8080/api/chat \
  -H "Content-Type: application/json" \
  -d '{
    "message": "介绍一下自己",
    "user_id": "user123",
    "context": "我是新用户"
  }'
```

## 技术栈
- **Go 1.21+** - 高性能开发语言
- **Gin** - 轻量级Web框架
- **JSON** - 配置文件格式
- **原生HTTP** - 简洁的HTTP处理

## 项目架构

```
longclaw/
├── cmd/
│   └── main.go              # 程序入口
├── config/
│   └── config.json          # 配置文件
├── internal/
│   ├── config/              # 配置管理
│   ├── channel/             # 消息通道接口与实现
│   ├── agent/               # 智能体接口与实现
│   ├── api/                 # Web API处理
│   └── router/              # 路由配置
├── pkg/
│   └── logger/              # 日志工具
├── go.mod
├── go.sum
├── README.md
└── QUICKSTART.md
```

## 扩展性设计

Longclaw采用接口抽象设计，支持灵活扩展：

- **消息通道扩展** - 实现 `Channel` 接口即可接入新的消息平台
- **智能体扩展** - 实现 `Agent` 接口即可集成新的AI服务
- **自定义处理器** - 支持自定义消息处理逻辑

## 当前支持

### 消息通道
✅ QQ
✅ 飞书

### 智能体
✅ trae-cn-win

## 常见问题

详见快速启动指南 [QUICKSTART.md](QUICKSTART.md)

## 开发路线

- [ ] 支持更多消息通道（微信、钉钉等）
- [ ] 支持更多智能体（Claude、GPT等）
- [ ] 消息历史记录功能
- [ ] 对话上下文管理
- [ ] WebSocket实时推送
- [ ] 权限管理系统

## License

MIT License
