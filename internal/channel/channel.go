package channel

import (
	"context"
	"log"
)

// Message 消息结构
type Message struct {
	From    string                 `json:"from"`    // 来源通道
	To      string                 `json:"to"`      // 目标通道/用户
	Content string                 `json:"content"` // 消息内容
	Extra   map[string]interface{} `json:"extra"`   // 扩展字段
}

// Channel 通道接口
type Channel interface {
	// Name 返回通道名称
	Name() string

	// Initialize 初始化通道
	Initialize(config map[string]interface{}) error

	// SendMessage 发送消息
	SendMessage(ctx context.Context, msg *Message) error

	// ReceiveMessage 接收消息（通过回调）
	ReceiveMessage(ctx context.Context, callback func(msg *Message)) error

	// Start 启动通道
	Start(ctx context.Context) error

	// Stop 停止通道
	Stop() error

	// Close 关闭通道
	Close() error
}

// Manager 通道管理器
type Manager struct {
	channels map[string]Channel
	onMessage func(msg *Message) // 消息回调
}

// NewManager 创建通道管理器
func NewManager() *Manager {
	return &Manager{
		channels: make(map[string]Channel),
	}
}

// OnMessage 设置消息回调
func (m *Manager) OnMessage(callback func(msg *Message)) {
	m.onMessage = callback
}

// Register 注册通道
func (m *Manager) Register(name string, ch Channel) {
	m.channels[name] = ch
}

// Get 获取通道
func (m *Manager) Get(name string) (Channel, bool) {
	ch, ok := m.channels[name]
	return ch, ok
}

// GetAll 获取所有通道
func (m *Manager) GetAll() map[string]Channel {
	return m.channels
}

// SendMessage 发送消息到指定通道
func (m *Manager) SendMessage(ctx context.Context, channelName string, msg *Message) error {
	ch, ok := m.channels[channelName]
	if !ok {
		return ErrChannelNotFound
	}

	log.Printf("📤 发送消息到 [%s] 通道: %s", channelName, msg.Content)
	err := ch.SendMessage(ctx, msg)
	if err != nil {
		log.Printf("✗ 发送消息到 [%s] 失败: %v", channelName, err)
		return err
	}
	log.Printf("✓ 发送消息到 [%s] 成功", channelName)
	return nil
}

// Broadcast 广播消息到多个通道
func (m *Manager) Broadcast(ctx context.Context, channelNames []string, msg *Message) error {
	log.Printf("📢 开始广播消息: %s", msg.Content)

	if len(channelNames) == 0 {
		// 发送到所有通道
		log.Printf("📤 广播到所有通道，共 %d 个", len(m.channels))
		for name, ch := range m.channels {
			msg.To = name
			if err := ch.SendMessage(ctx, msg); err != nil {
				log.Printf("✗ 发送到 [%s] 失败: %v", name, err)
				return err
			}
			log.Printf("✓ 发送到 [%s] 成功", name)
		}
		log.Printf("✓ 广播完成，共发送到 %d 个通道", len(m.channels))
		return nil
	}

	// 发送到指定通道
	log.Printf("📤 广播到指定通道: %v", channelNames)
	for _, name := range channelNames {
		msg.To = name
		if err := m.SendMessage(ctx, name, msg); err != nil {
			log.Printf("✗ 发送到 [%s] 失败: %v", name, err)
			return err
		}
	}
	log.Printf("✓ 广播完成，共发送到 %d 个通道", len(channelNames))
	return nil
}

// handleReceivedMessage 处理接收到的消息
func (m *Manager) handleReceivedMessage(msg *Message) {
	if m.onMessage != nil {
		m.onMessage(msg)
	}
}

// StartAll 启动所有通道
func (m *Manager) StartAll(ctx context.Context) error {
	log.Printf("🚀 正在启动 %d 个消息通道...", len(m.channels))

	for name, ch := range m.channels {
		log.Printf("  → 启动 [%s] 通道...", name)
		if err := ch.Start(ctx); err != nil {
			log.Printf("  ✗ 启动 [%s] 失败: %v", name, err)
			return err
		}
		log.Printf("  ✓ [%s] 通道已启动", name)

		// 设置接收消息的回调
		ch.ReceiveMessage(ctx, func(msg *Message) {
			m.handleReceivedMessage(msg)
		})
	}

	log.Printf("✓ 所有通道启动完成")
	return nil
}

// StopAll 停止所有通道
func (m *Manager) StopAll() error {
	log.Printf("🛑 正在停止所有通道...")
	for name, ch := range m.channels {
		log.Printf("  → 停止 [%s] 通道...", name)
		if err := ch.Stop(); err != nil {
			log.Printf("  ✗ 停止 [%s] 失败: %v", name, err)
			return err
		}
		log.Printf("  ✓ [%s] 通道已停止", name)
	}
	log.Printf("✓ 所有通道已停止")
	return nil
}

var (
	ErrChannelNotFound = &ChannelError{Code: "CHANNEL_NOT_FOUND", Message: "channel not found"}
	ErrSendFailed      = &ChannelError{Code: "SEND_FAILED", Message: "send message failed"}
	ErrReceiveFailed   = &ChannelError{Code: "RECEIVE_FAILED", Message: "receive message failed"}
)

// ChannelError 通道错误
type ChannelError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *ChannelError) Error() string {
	return e.Message
}
