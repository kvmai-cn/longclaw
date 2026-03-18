package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

// QQChannel QQ通道实现
type QQChannel struct {
	appID            string
	appSecret        string
	client           *http.Client
	messageCallback  func(msg *Message)
	accessToken      string
	wsConn           *websocket.Conn
	wsURL            string
	sessionID        string
	lastSeq          int
	heartbeatInterval time.Duration
	stopChan         chan struct{}
	wg               sync.WaitGroup
	connected        bool
	mu               sync.RWMutex
	reconnecting     bool
	tokenExpiresAt   time.Time
	ctx              context.Context
	heartbeatStarted bool
}

// NewQQChannel 创建QQ通道
func NewQQChannel() *QQChannel {
	return &QQChannel{}
}

// Name 返回通道名称
func (ch *QQChannel) Name() string {
	return "qq"
}

// Initialize 初始化通道
func (ch *QQChannel) Initialize(config map[string]interface{}) error {
	// 解析配置
	if appID, ok := config["app_id"].(string); ok {
		ch.appID = appID
	}

	if appSecret, ok := config["app_secret"].(string); ok {
		ch.appSecret = appSecret
	}

	// 创建HTTP客户端
	ch.client = &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DisableCompression: true,
			MaxIdleConns:        0,
		},
	}

	// 获取访问令牌
	if err := ch.getAccessToken(); err != nil {
		return fmt.Errorf("failed to get access token: %w", err)
	}

	log.Printf("初始化完成 - QQ通道实例地址: %p, accessToken长度: %d", ch, len(ch.accessToken))
	return nil
}

// refreshAccessToken 刷新QQ机器人访问令牌
func (ch *QQChannel) refreshAccessToken() error {
	log.Printf("正在刷新QQ机器人访问令牌...")

	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.appID == "" || ch.appSecret == "" {
		return fmt.Errorf("appID or appSecret not configured")
	}

	requestBody := map[string]string{
		"appId":       ch.appID,
		"clientSecret": ch.appSecret,
	}

	jsonData, err := json.Marshal(requestBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	apiURL := "https://bots.qq.com/app/getAppAccessToken"

	req, err := http.NewRequest("POST", apiURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := ch.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn  string `json:"expires_in"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if result.AccessToken == "" {
		return fmt.Errorf("failed to get access token from response")
	}

	ch.accessToken = result.AccessToken

	// 解析有效期并设置过期时间
	var expiresIn int
	if _, err := fmt.Sscanf(result.ExpiresIn, "%d", &expiresIn); err == nil {
		ch.tokenExpiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second)
		log.Printf("  AccessToken刷新成功，新token长度: %d, 过期时间: %v", len(ch.accessToken), ch.tokenExpiresAt.Format("2006-01-02 15:04:05"))
	} else {
		log.Printf("  警告：无法解析expires_in，设置默认过期时间（1小时）")
		ch.tokenExpiresAt = time.Now().Add(1 * time.Hour)
	}

	return nil
}

// getAccessToken 获取QQ机器人访问令牌
func (ch *QQChannel) getAccessToken() error {
	if ch.appID == "" || ch.appSecret == "" {
		return fmt.Errorf("qq app_id or app_secret not configured")
	}

	log.Printf("正在获取QQ机器人访问令牌...")
	log.Printf("  AppID: %s", ch.appID)
	if len(ch.appSecret) > 8 {
		log.Printf("  AppSecret: %s***", ch.appSecret[:8])
	} else {
		log.Printf("  AppSecret: %s***", ch.appSecret)
	}

	requestBody := map[string]string{
		"appId":       ch.appID,
		"clientSecret": ch.appSecret,
	}

	jsonData, err := json.Marshal(requestBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	apiURL := "https://bots.qq.com/app/getAppAccessToken"
	log.Printf("  请求API: %s", apiURL)
	log.Printf("  请求体: %s", string(jsonData))

	req, err := http.NewRequest("POST", apiURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	log.Printf("  开始发送HTTP请求...")

	// 创建带超时的context
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req = req.WithContext(ctx)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	log.Printf("  HTTP请求完成")
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	log.Printf("  响应状态: %d", resp.StatusCode)
	log.Printf("  响应内容: %s", string(body))

	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn  string `json:"expires_in"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	log.Printf("  解析结果 - AccessToken长度: %d, 值: %s", len(result.AccessToken), result.AccessToken[:min(20, len(result.AccessToken))])
	ch.accessToken = result.AccessToken

	// 解析有效期并设置过期时间
	var expiresIn int
	if _, err := fmt.Sscanf(result.ExpiresIn, "%d", &expiresIn); err == nil {
		ch.tokenExpiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second)
		log.Printf("  设置后 - ch.accessToken长度: %d, 过期时间: %v", len(ch.accessToken), ch.tokenExpiresAt.Format("2006-01-02 15:04:05"))
	} else {
		log.Printf("  警告：无法解析expires_in，设置默认过期时间（1小时）")
		ch.tokenExpiresAt = time.Now().Add(1 * time.Hour)
	}

	log.Printf("✓ QQ机器人访问令牌获取成功，有效期: %s秒", result.ExpiresIn)
	return nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// getWebSocketURL 获取WebSocket URL
func (ch *QQChannel) getWebSocketURL() error {
	ch.mu.RLock()
	token := ch.accessToken
	ch.mu.RUnlock()

	if token == "" {
		return fmt.Errorf("access token not available")
	}

	// 检查token是否即将过期（提前5分钟刷新）
	ch.mu.RLock()
	expiresAt := ch.tokenExpiresAt
	ch.mu.RUnlock()

	if time.Until(expiresAt) < 5*time.Minute {
		log.Printf("AccessToken即将过期，正在刷新...")
		if err := ch.refreshAccessToken(); err != nil {
			log.Printf("✗ 刷新AccessToken失败: %v", err)
			return fmt.Errorf("access token expired and refresh failed: %w", err)
		}
	}

	log.Printf("正在获取WebSocket URL...")

	ch.mu.RLock()
	token = ch.accessToken
	ch.mu.RUnlock()

	req, err := http.NewRequest("GET", "https://api.sgroup.qq.com/gateway", nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "QQBot "+ch.accessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := ch.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	log.Printf("  响应状态: %d", resp.StatusCode)
	log.Printf("  响应内容: %s", string(body))

	var result struct {
		URL     string `json:"url"`
		Shards  int    `json:"shards"`
		Remains struct {
			Total        int `json:"total"`
			Remaining    int `json:"remaining"`
			ResetAfter   int `json:"reset_after"`
			MaxConcurrency int `json:"max_concurrency"`
		} `json:"session_start_limit"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if result.URL == "" {
		return fmt.Errorf("failed to get websocket URL from response")
	}

	ch.wsURL = result.URL
	log.Printf("✓ WebSocket URL获取成功: %s", ch.wsURL)
	log.Printf("  分片数: %d, 剩余连接: %d/%d", result.Shards, result.Remains.Remaining, result.Remains.Total)

	return nil
}

// connectWebSocket 建立WebSocket连接
func (ch *QQChannel) connectWebSocket(ctx context.Context) error {
	log.Printf("正在建立WebSocket连接...")

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, _, err := dialer.DialContext(ctx, ch.wsURL, nil)
	if err != nil {
		return fmt.Errorf("failed to dial websocket: %w", err)
	}

	ch.mu.Lock()
	ch.wsConn = conn
	ch.connected = true
	ch.mu.Unlock()

	log.Printf("✓ WebSocket连接建立成功")

	// 启动消息接收协程
	ch.wg.Add(1)
	go ch.handleWebSocketMessages(ctx)

	return nil
}

// reconnectWebSocket 重连WebSocket
func (ch *QQChannel) reconnectWebSocket() {
	// 避免重复重连
	ch.mu.Lock()
	if ch.reconnecting {
		ch.mu.Unlock()
		return
	}
	ch.reconnecting = true
	ch.mu.Unlock()

	defer func() {
		ch.mu.Lock()
		ch.reconnecting = false
		ch.mu.Unlock()
	}()

	for i := 0; i < 5; i++ { // 最多重试5次
		log.Printf("尝试重连 WebSocket (第 %d/5 次)...", i+1)

		// 等待一段时间再重连
		waitTime := time.Duration(i+1) * 5 * time.Second
		time.Sleep(waitTime)

		// 关闭旧连接
		ch.mu.Lock()
		if ch.wsConn != nil {
			ch.wsConn.Close()
			ch.wsConn = nil
		}
		ch.connected = false
		ch.mu.Unlock()

		// 重新获取WebSocket URL
		if err := ch.getWebSocketURL(); err != nil {
			log.Printf("✗ 获取WebSocket URL失败: %v", err)
			continue
		}

		// 重新建立连接
		ch.mu.RLock()
		ctx := ch.ctx
		ch.mu.RUnlock()

		if ctx == nil {
			log.Printf("✗ context未初始化，无法重连")
			return
		}

		err := ch.connectWebSocket(ctx)

		if err == nil {
			log.Printf("✓ WebSocket重连成功")
			return
		}

		log.Printf("✗ WebSocket重连失败: %v", err)
	}

	log.Printf("✗ WebSocket重连失败，已达到最大重试次数")
}

// handleWebSocketMessages 处理WebSocket消息
func (ch *QQChannel) handleWebSocketMessages(ctx context.Context) {
	defer ch.wg.Done()

	for {
		select {
		case <-ctx.Done():
			log.Printf("WebSocket消息处理协程退出")
			return
		case <-ch.stopChan:
			log.Printf("WebSocket消息处理协程停止")
			return
		default:
			// 读取消息
			ch.mu.RLock()
			conn := ch.wsConn
			ch.mu.RUnlock()

			if conn == nil {
				time.Sleep(100 * time.Millisecond)
				continue
			}

			_, message, err := conn.ReadMessage()
			if err != nil {
				log.Printf("✗ WebSocket读取消息失败: %v", err)
				// 尝试重连
				go ch.reconnectWebSocket()
				return
			}

			// 解析消息
			var payload struct {
				OpCode int             `json:"op"`
				Data   json.RawMessage `json:"d"`
				Seq    int             `json:"s"`
				Type   string          `json:"t"`
				ID     string          `json:"id"`
			}

			if err := json.Unmarshal(message, &payload); err != nil {
				log.Printf("✗ 解析WebSocket消息失败: %v", err)
				continue
			}

			// 更新序列号
			if payload.Seq > 0 {
				ch.lastSeq = payload.Seq
			}

			// 根据opCode处理不同的消息类型
			switch payload.OpCode {
			case 10: // Hello
				ch.handleHello(payload.Data)
			case 0: // Dispatch
				ch.handleDispatch(payload.Type, payload.Data)
			case 11: // Heartbeat ACK
				log.Printf("收到心跳ACK")
			case 7: // Reconnect
				log.Printf("收到重连消息，开始重连...")
				go ch.reconnectWebSocket()
			case 9: // Invalid Session
				log.Printf("收到无效会话消息，开始重连...")
				go ch.reconnectWebSocket()
			default:
				log.Printf("收到未知的opCode: %d", payload.OpCode)
			}
		}
	}
}

// handleHello 处理Hello消息
func (ch *QQChannel) handleHello(data json.RawMessage) {
	var helloData struct {
		HeartbeatInterval int `json:"heartbeat_interval"`
	}

	if err := json.Unmarshal(data, &helloData); err != nil {
		log.Printf("✗ 解析Hello消息失败: %v", err)
		return
	}

	ch.heartbeatInterval = time.Duration(helloData.HeartbeatInterval) * time.Millisecond
	log.Printf("✓ 收到Hello消息，心跳间隔: %v", ch.heartbeatInterval)

	// 防止重复启动心跳协程
	ch.mu.Lock()
	if !ch.heartbeatStarted {
		ch.heartbeatStarted = true
		ch.mu.Unlock()

		// 启动心跳协程
		ch.wg.Add(1)
		go ch.startHeartbeat()
	} else {
		ch.mu.Unlock()
		log.Printf("心跳协程已在运行中，跳过重复启动")
	}

	// 判断是首次连接还是重连，选择Identify或Resume
	if ch.sessionID != "" && ch.lastSeq > 0 {
		// 有有效的session，尝试恢复连接
		if err := ch.sendResume(); err != nil {
			log.Printf("✗ 发送Resume消息失败: %v，改用Identify: %v", err, err)
			// Resume失败则降级使用Identify
			if err := ch.sendIdentify(); err != nil {
				log.Printf("✗ 发送Identify消息失败: %v", err)
			}
		}
	} else {
		// 首次连接，使用Identify
		if err := ch.sendIdentify(); err != nil {
			log.Printf("✗ 发送Identify消息失败: %v", err)
		}
	}
}

// handleDispatch 处理Dispatch消息
func (ch *QQChannel) handleDispatch(eventType string, data json.RawMessage) {
	log.Printf("收到事件: %s", eventType)

	switch eventType {
	case "READY":
		ch.handleReady(data)
	case "RESUMED":
		log.Printf("✓ 连接恢复成功，Resume成功")
	case "AT_MESSAGE_CREATE":
		ch.handleAtMessageCreate(data)
	case "C2C_MESSAGE_CREATE":
		ch.handleC2CMessageCreate(data)
	case "GROUP_AT_MESSAGE_CREATE":
		ch.handleGroupAtMessageCreate(data)
	default:
		log.Printf("未处理的事件类型: %s", eventType)
	}
}

// handleReady 处理Ready事件
func (ch *QQChannel) handleReady(data json.RawMessage) {
	var readyData struct {
		SessionID string `json:"session_id"`
		User      struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			Bot      bool   `json:"bot"`
		} `json:"user"`
	}

	if err := json.Unmarshal(data, &readyData); err != nil {
		log.Printf("✗ 解析Ready事件失败: %v", err)
		return
	}

	ch.sessionID = readyData.SessionID
	log.Printf("✓ 收到Ready事件")
	log.Printf("  会话ID: %s", ch.sessionID)
	log.Printf("  机器人ID: %s", readyData.User.ID)
	log.Printf("  机器人名称: %s", readyData.User.Username)
}

// handleAtMessageCreate 处理@机器人消息事件
func (ch *QQChannel) handleAtMessageCreate(data json.RawMessage) {
	var messageData struct {
		Author struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"author"`
		Content   string `json:"content"`
		ChannelID string `json:"channel_id"`
		GuildID   string `json:"guild_id"`
	}

	if err := json.Unmarshal(data, &messageData); err != nil {
		log.Printf("✗ 解析@消息事件失败: %v", err)
		return
	}

	log.Printf("📥 收到@机器人消息")
	log.Printf("   发送者: %s(%s)", messageData.Author.Username, messageData.Author.ID)
	log.Printf("   消息内容: %s", messageData.Content)
	log.Printf("   频道ID: %s", messageData.ChannelID)
	log.Printf("   群组ID: %s", messageData.GuildID)

	// 调用回调函数
	if ch.messageCallback != nil {
		msg := &Message{
			From:    "qq",
			To:      "",
			Content: messageData.Content,
			Extra: map[string]interface{}{
				"user_id":     messageData.Author.ID,
				"username":    messageData.Author.Username,
				"channel_id":  messageData.ChannelID,
				"guild_id":    messageData.GuildID,
				"message_type": "at_message",
			},
		}
		ch.messageCallback(msg)
	}
}

// handleC2CMessageCreate 处理私信消息事件
func (ch *QQChannel) handleC2CMessageCreate(data json.RawMessage) {
	var messageData struct {
		Author struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			OpenID   string `json:"openid"`
		} `json:"author"`
		Content string `json:"content"`
	}

	if err := json.Unmarshal(data, &messageData); err != nil {
		log.Printf("✗ 解析私信消息事件失败: %v", err)
		// 打印原始数据用于调试
		log.Printf("原始数据: %s", string(data))
		return
	}

	log.Printf("📥 收到私信消息")
	log.Printf("   发送者: %s(%s)", messageData.Author.Username, messageData.Author.ID)
	if messageData.Author.OpenID != "" {
		log.Printf("   用户OpenID: %s", messageData.Author.OpenID)
	}
	log.Printf("   消息内容: %s", messageData.Content)

	// 调用回调函数
	if ch.messageCallback != nil {
		msg := &Message{
			From:    "qq",
			To:      messageData.Author.OpenID, // 使用 OpenID
			Content: messageData.Content,
			Extra: map[string]interface{}{
				"user_id":      messageData.Author.ID,
				"username":     messageData.Author.Username,
				"openid":       messageData.Author.OpenID,
				"message_type": "c2c_message",
			},
		}
		ch.messageCallback(msg)
	}
}

// handleGroupAtMessageCreate 处理群@消息事件
func (ch *QQChannel) handleGroupAtMessageCreate(data json.RawMessage) {
	var messageData struct {
		Author struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"author"`
		Content string `json:"content"`
		GroupID string `json:"group_id"`
	}

	if err := json.Unmarshal(data, &messageData); err != nil {
		log.Printf("✗ 解析群@消息事件失败: %v", err)
		return
	}

	log.Printf("📥 收到群@消息")
	log.Printf("   发送者: %s(%s)", messageData.Author.Username, messageData.Author.ID)
	log.Printf("   消息内容: %s", messageData.Content)
	log.Printf("   群组ID: %s", messageData.GroupID)

	// 调用回调函数
	if ch.messageCallback != nil {
		msg := &Message{
			From:    "qq",
			To:      "",
			Content: messageData.Content,
			Extra: map[string]interface{}{
				"user_id":      messageData.Author.ID,
				"username":     messageData.Author.Username,
				"group_id":     messageData.GroupID,
				"message_type": "group_at_message",
			},
		}
		ch.messageCallback(msg)
	}
}

// sendIdentify 发送Identify消息
func (ch *QQChannel) sendIdentify() error {
	identifyMsg := map[string]interface{}{
		"op": 2,
		"d": map[string]interface{}{
			"token":   "QQBot " + ch.accessToken,
			"intents": (1 << 30) | (1 << 25), // PUBLIC_GUILD_MESSAGES | GROUP_AND_C2C_EVENT
			"shard":   []int{0, 1},
			"properties": map[string]string{
				"$os":      "windows",
				"$browser": "longclaw",
				"$device":  "longclaw",
			},
		},
	}

	msgBytes, err := json.Marshal(identifyMsg)
	if err != nil {
		return fmt.Errorf("failed to marshal identify message: %w", err)
	}

	ch.mu.RLock()
	conn := ch.wsConn
	ch.mu.RUnlock()

	if conn == nil {
		return fmt.Errorf("websocket connection not established")
	}

	if err := conn.WriteMessage(websocket.TextMessage, msgBytes); err != nil {
		return fmt.Errorf("failed to send identify message: %w", err)
	}

	log.Printf("✓ 发送Identify消息成功")
	return nil
}

// sendResume 发送Resume消息，用于恢复连接
func (ch *QQChannel) sendResume() error {
	resumeMsg := map[string]interface{}{
		"op": 6,
		"d": map[string]interface{}{
			"token":      "QQBot " + ch.accessToken,
			"session_id": ch.sessionID,
			"seq":        ch.lastSeq,
		},
	}

	msgBytes, err := json.Marshal(resumeMsg)
	if err != nil {
		return fmt.Errorf("failed to marshal resume message: %w", err)
	}

	ch.mu.RLock()
	conn := ch.wsConn
	ch.mu.RUnlock()

	if conn == nil {
		return fmt.Errorf("websocket connection not established")
	}

	if err := conn.WriteMessage(websocket.TextMessage, msgBytes); err != nil {
		return fmt.Errorf("failed to send resume message: %w", err)
	}

	log.Printf("✓ 发送Resume消息成功 (session_id: %s, seq: %d)", ch.sessionID, ch.lastSeq)
	return nil
}

// startHeartbeat 启动心跳
func (ch *QQChannel) startHeartbeat() {
	defer func() {
		ch.mu.Lock()
		ch.heartbeatStarted = false
		ch.mu.Unlock()
		ch.wg.Done()
	}()

	ticker := time.NewTicker(ch.heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ch.stopChan:
			log.Printf("心跳协程停止")
			return
		case <-ticker.C:
			ch.sendHeartbeat()
		}
	}
}

// sendHeartbeat 发送心跳
func (ch *QQChannel) sendHeartbeat() {
	var seq interface{} = nil
	if ch.lastSeq > 0 {
		seq = ch.lastSeq
	}

	heartbeatMsg := map[string]interface{}{
		"op": 1,
		"d":  seq,
	}

	msgBytes, err := json.Marshal(heartbeatMsg)
	if err != nil {
		log.Printf("✗ 编码心跳消息失败: %v", err)
		return
	}

	ch.mu.RLock()
	conn := ch.wsConn
	ch.mu.RUnlock()

	if conn == nil {
		return
	}

	if err := conn.WriteMessage(websocket.TextMessage, msgBytes); err != nil {
		log.Printf("✗ 发送心跳失败: %v", err)
		// 心跳失败说明连接已断开，触发重连
		go ch.reconnectWebSocket()
		return
	}

	log.Printf("发送心跳")
}

// SendMessage 发送消息
func (ch *QQChannel) SendMessage(ctx context.Context, msg *Message) error {
	if ch.accessToken == "" {
		return fmt.Errorf("qq access token not available")
	}

	// 检查是否提供了 channel_id（频道消息）
	channelID := ""

	if msg.Extra != nil {
		if id, ok := msg.Extra["channel_id"].(string); ok && id != "" {
			channelID = id
		}
	}

	var apiURL string
	var requestBody map[string]interface{}

	// 根据消息类型构建不同的请求
	if channelID != "" {
		// 频道消息
		requestBody = map[string]interface{}{
			"content": msg.Content,
		}
		if msg.To != "" {
			requestBody["to_user_id"] = msg.To
		}
		apiURL = fmt.Sprintf("https://api.sgroup.qq.com/v2/channels/%s/messages", channelID)
		log.Printf("发送QQ频道消息到 %s: %s", channelID, msg.Content)
	} else if msg.To != "" {
		// 单聊（C2C）消息 - 根据QQ机器人API文档
		// API: POST /v2/users/{openid}/messages
		// 文档: https://bot.q.qq.com/wiki/develop/api-v2/server-inter/message/send-receive/send.html

		requestBody = map[string]interface{}{
			"content":  msg.Content,
			"msg_type": 0, // 0: 文本消息
		}

		// 检查是否有事件ID或消息ID用于被动回复
		if msg.Extra != nil {
			if eventID, ok := msg.Extra["event_id"].(string); ok {
				requestBody["event_id"] = eventID
			}
			if msgID, ok := msg.Extra["msg_id"].(string); ok {
				requestBody["msg_id"] = msgID
			}
		}

		apiURL = fmt.Sprintf("https://api.sgroup.qq.com/v2/users/%s/messages", msg.To)

		// 输出调试信息（使用安全的日志格式）
		log.Printf("发送QQ单聊消息到用户 %s", msg.To)
		log.Printf("消息内容长度: %d 字节", len(msg.Content))
	} else {
		return fmt.Errorf("channel_id or to_user_id is required for sending QQ messages")
	}

	// 序列化请求体
	jsonData, err := json.Marshal(requestBody)
	if err != nil {
		return fmt.Errorf("failed to marshal request: %w", err)
	}

	// 验证 JSON 数据是有效的 UTF-8
	if !utf8.Valid(jsonData) {
		return fmt.Errorf("JSON data is not valid UTF-8")
	}

	log.Printf("请求URL: %s", apiURL)
	log.Printf("请求体: %s", string(jsonData))
	log.Printf("请求体长度: %d 字节", len(jsonData))

	// 创建HTTP请求
	req, err := http.NewRequestWithContext(ctx, "POST", apiURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	// 设置请求头
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "QQBot "+ch.accessToken)

	// 发送请求
	resp, err := ch.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	// 读取响应
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	log.Printf("响应状态码: %d", resp.StatusCode)
	log.Printf("响应内容: %s", string(body))

	// 检查响应状态
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("api error: %s", string(body))
	}

	// 解析响应
	var apiResp struct {
		ID      string `json:"id"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	}

	if err := json.Unmarshal(body, &apiResp); err != nil {
		return fmt.Errorf("failed to parse response: %w", err)
	}

	if apiResp.Code != 0 {
		return fmt.Errorf("qq api error: %s (code: %d)", apiResp.Message, apiResp.Code)
	}

	log.Printf("QQ消息发送成功, 消息ID: %s", apiResp.ID)
	return nil
}

// ReceiveMessage 接收消息（通过回调）
func (ch *QQChannel) ReceiveMessage(ctx context.Context, callback func(msg *Message)) error {
	ch.messageCallback = callback
	return nil
}

// Start 启动通道 - 建立WebSocket连接接收消息
func (ch *QQChannel) Start(ctx context.Context) error {
	ch.mu.Lock()
	token := ch.accessToken
	connected := ch.connected
	ch.ctx = ctx  // 保存context供重连使用
	ch.mu.Unlock()

	log.Printf("QQ通道启动检查 - 实例地址: %p, accessToken长度: %d, connected: %v", ch, len(token), connected)

	if token == "" {
		return fmt.Errorf("qq access token not configured, cannot receive messages")
	}

	// 获取WebSocket URL
	if err := ch.getWebSocketURL(); err != nil {
		return fmt.Errorf("failed to get websocket URL: %w", err)
	}

	// 建立WebSocket连接
	if err := ch.connectWebSocket(ctx); err != nil {
		return fmt.Errorf("failed to connect websocket: %w", err)
	}

	ch.stopChan = make(chan struct{})
	log.Printf("✓ QQ通道消息接收已启动")
	return nil
}

// Stop 停止通道
func (ch *QQChannel) Stop() error {
	log.Printf("正在停止QQ通道...")

	ch.mu.Lock()
	// 重置心跳启动标志
	ch.heartbeatStarted = false
	if ch.stopChan != nil {
		close(ch.stopChan)
	}
	ch.mu.Unlock()

	// 使用带超时的Wait,避免长时间阻塞
	done := make(chan struct{})
	go func() {
		ch.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		// 协程正常退出
	case <-time.After(5 * time.Second):
		log.Printf("⚠ 等待协程退出超时,强制关闭连接")
	}

	ch.mu.Lock()
	if ch.wsConn != nil {
		ch.wsConn.Close()
		ch.wsConn = nil
	}
	ch.connected = false
	ch.mu.Unlock()

	log.Printf("✓ QQ通道已停止")
	return nil
}

// Close 关闭通道
func (ch *QQChannel) Close() error {
	return ch.Stop()
}
