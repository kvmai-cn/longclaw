# 快速启动指南

## 1. 环境准备

确保已安装：
- Go 1.21+
- Git

## 2. 初始化依赖

```bash
# 进入项目目录
cd d:/golang/longclaw

# 下载依赖
go mod download
```

## 3. 配置文件

编辑 `config/config.json` 文件：

### 基础配置（必须）
```json
{
  "server": {
    "port": 8080,
    "mode": 0
  }
}
```

### 通道配置（可选）

#### 配置QQ机器人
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

#### 配置飞书机器人
```json
{
  "channels": {
    "feishu": {
      "enabled": true,
      "app_id": "cli_xxxxx",
      "app_secret": "your_app_secret",
      "encrypt_key": "your_encrypt_key",
      "verification_token": "your_verification_token"
    }
  }
}
```

### Agent配置（可选）

#### 配置Trae CN Win Agent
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

#### 配置iFlow Agent
```json
{
  "agents": {
    "default_agent": "iflow",
    "iflow": {
      "api_url": "https://api.iflow.com/v1",
      "api_key": "your_iflow_api_key",
      "timeout": 30,
      "workspace_id": "your_workspace_id"
    }
  }
}
```

## 4. 启动服务

```bash
# 编译并运行
go run cmd/main.go
```

输出示例：
```
2024/01/15 10:00:00 Server starting on :8080
```

## 5. 测试接口

### 5.1 健康检查

```bash
curl http://localhost:8080/health
```

响应：
```json
{"status":"ok"}
```

### 5.2 广播消息到所有通道

```bash
curl -X POST http://localhost:8080/api/broadcast \
  -H "Content-Type: application/json" \
  -d '{"channel": [], "content": "Hello Longclaw!"}'
```

### 5.3 广播消息到指定通道（QQ）

```bash
curl -X POST http://localhost:8080/api/broadcast \
  -H "Content-Type: application/json" \
  -d '{"channel": ["qq"], "content": "Hello QQ!"}'
```

### 5.4 广播消息到指定通道（飞书）

```bash
curl -X POST http://localhost:8080/api/broadcast \
  -H "Content-Type: application/json" \
  -d '{"channel": ["feishu"], "content": "Hello Feishu!"}'
```

### 5.5 调用Agent处理消息

```bash
curl -X POST http://localhost:8080/api/chat \
  -H "Content-Type: application/json" \
  -d '{"message": "你好"}'
```

响应：
```json
{
  "success": true,
  "message": "chat success",
  "response": "你好！有什么我可以帮助你的吗？"
}
```

### 5.6 使用带用户ID的聊天

```bash
curl -X POST http://localhost:8080/api/chat \
  -H "Content-Type: application/json" \
  -d '{
    "message": "介绍一下自己",
    "user_id": "user123",
    "context": "我是新用户"
  }'
```

## 6. 使用PowerShell测试（Windows）

### 健康检查
```powershell
Invoke-WebRequest -Uri "http://localhost:8080/health"
```

### 广播消息
```powershell
$body = @{
    channel = @()
    content = "Hello from PowerShell!"
} | ConvertTo-Json

Invoke-WebRequest -Uri "http://localhost:8080/api/broadcast" `
  -Method POST `
  -ContentType "application/json" `
  -Body $body
```

### 调用Agent
```powershell
$body = @{
    message = "你好"
} | ConvertTo-Json

Invoke-WebRequest -Uri "http://localhost:8080/api/chat" `
  -Method POST `
  -ContentType "application/json" `
  -Body $body
```

## 7. 编译为可执行文件

```bash
# Windows
go build -o longclaw.exe cmd/main.go

# Linux/Mac
go build -o longclaw cmd/main.go

# 运行编译后的文件
./longclaw.exe
```

## 8. 调试模式

修改配置文件中的 `server.mode` 为 `0` 即可开启调试模式（默认已开启）：

```json
{
  "server": {
    "port": 8080,
    "mode": 0
  }
}
```

生产环境设置为 `1`：

```json
{
  "server": {
    "port": 8080,
    "mode": 1
  }
}
```

## 9. 常见问题

### 9.1 端口被占用
修改配置文件中的端口号：
```json
{
  "server": {
    "port": 8081
  }
}
```

### 9.2 依赖下载失败
```bash
# 设置Go代理（国内）
go env -w GOPROXY=https://goproxy.cn,direct

# 重新下载依赖
go mod download
```

### 9.3 配置文件找不到
确保在项目根目录下运行命令：
```bash
cd d:/golang/longclaw
go run cmd/main.go
```

## 10. 日志查看

服务启动后，日志会直接输出到控制台，包括：
- 服务启动信息
- 通道初始化状态
- Agent初始化状态
- 请求处理日志

## 11. 停止服务

按 `Ctrl + C` 优雅停止服务。
