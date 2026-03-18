package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"
)

// FeishuChannel 飞书通道实现
type FeishuChannel struct {
	appID             string
	appSecret         string
	encryptKey        string
	verificationToken string
	eventURL          string
	client            *lark.Client
	imClient          *larkim.V1
	wsClient          *larkws.Client
	dispatcher        *dispatcher.EventDispatcher
	messageCallback   func(msg *Message)
	wsStarted         bool
	mu                sync.RWMutex
}

// NewFeishuChannel 创建飞书通道
func NewFeishuChannel() *FeishuChannel {
	return &FeishuChannel{}
}

// Name 返回通道名称
func (ch *FeishuChannel) Name() string {
	return "feishu"
}

// Initialize 初始化通道
func (ch *FeishuChannel) Initialize(config map[string]interface{}) error {
	// 解析配置
	if appID, ok := config["app_id"].(string); ok {
		ch.appID = appID
	}

	if appSecret, ok := config["app_secret"].(string); ok {
		ch.appSecret = appSecret
	}

	if encryptKey, ok := config["encrypt_key"].(string); ok {
		ch.encryptKey = encryptKey
	}

	if verificationToken, ok := config["verification_token"].(string); ok {
		ch.verificationToken = verificationToken
	}

	if eventURL, ok := config["event_url"].(string); ok {
		ch.eventURL = eventURL
	}

	// 创建飞书客户端（使用完整的 lark.Client）
	ch.client = lark.NewClient(ch.appID, ch.appSecret,
		lark.WithLogLevel(larkcore.LogLevelInfo),
		lark.WithReqTimeout(30*time.Second),
	)

	// 获取 IM 客户端
	ch.imClient = ch.client.Im.V1

	// 创建事件分发器（用于处理消息）
	// 注意：持久化连接模式下，两个参数必须是空字符串
	ch.dispatcher = dispatcher.NewEventDispatcher("", "")

	// 注册消息接收事件处理器
	ch.dispatcher.OnP2MessageReceiveV1(func(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
		log.Printf("📨 飞书收到消息事件:")

		// 获取事件数据
		if event.Event != nil {
			// 发送者信息
			if event.Event.Sender != nil {
				if event.Event.Sender.SenderId != nil {
					log.Printf("   发送者ID: %s", *event.Event.Sender.SenderId)
				}
				if event.Event.Sender.SenderType != nil {
					log.Printf("   发送者类型: %s", *event.Event.Sender.SenderType)
				}
			}

			// 消息信息
			if event.Event.Message != nil {
				if event.Event.Message.MessageType != nil {
					log.Printf("   消息类型: %s", *event.Event.Message.MessageType)
				}
				if event.Event.Message.ChatId != nil {
					log.Printf("   聊天ID: %s", *event.Event.Message.ChatId)
				}
				if event.Event.Message.ChatType != nil {
					log.Printf("   聊天类型: %s", *event.Event.Message.ChatType)
				}

				// 消息内容（v2.0版本需要解析content内容）
				if event.Event.Message.Content != nil {
					log.Printf("   消息内容: %s", *event.Event.Message.Content)

					// 构建Extra字段，包含发送者ID、聊天ID等信息
					extra := make(map[string]interface{})
					var toUserID string // 用于 To 字段，类似QQ的处理方式
					if event.Event.Sender != nil && event.Event.Sender.SenderId != nil {
						// UserId 是一个结构体，包含 OpenId, UserId, UnionId
						// 优先使用 OpenId，如果没有则使用 UserId
						if event.Event.Sender.SenderId.OpenId != nil {
							toUserID = *event.Event.Sender.SenderId.OpenId
							extra["user_id"] = toUserID
							extra["open_id"] = toUserID
						} else if event.Event.Sender.SenderId.UserId != nil {
							toUserID = *event.Event.Sender.SenderId.UserId
							extra["user_id"] = toUserID
						}
					}
					if event.Event.Message.ChatId != nil {
						extra["chat_id"] = *event.Event.Message.ChatId
					}
					if event.Event.Message.MessageId != nil {
						extra["message_id"] = *event.Event.Message.MessageId
					}

					// 解析content，获取文本内容
					contentMap := make(map[string]interface{})
					if err := json.Unmarshal([]byte(*event.Event.Message.Content), &contentMap); err == nil {
						if text, ok := contentMap["text"].(string); ok {
							log.Printf("   消息文本: %s", text)

							// 调用回调函数
							if ch.messageCallback != nil {
								ch.messageCallback(&Message{
									From:    "feishu",
									To:      toUserID, // 使用 To 字段保存接收者ID，类似QQ
									Content: text,
									Extra:   extra,
								})
							}
						}
					} else {
						// 如果解析失败，直接使用原始内容
						if ch.messageCallback != nil {
							ch.messageCallback(&Message{
								From:    "feishu",
								To:      toUserID, // 使用 To 字段保存接收者ID，类似QQ
								Content: *event.Event.Message.Content,
								Extra:   extra,
							})
						}
					}
				}

				if event.Event.Message.MessageId != nil {
					log.Printf("   消息ID: %s", *event.Event.Message.MessageId)
				}
			}
		}

		return nil
	})

	log.Printf("✓ 飞书通道初始化成功 (app_id: %s)", ch.appID)
	return nil
}

// SendMessage 发送消息
func (ch *FeishuChannel) SendMessage(ctx context.Context, msg *Message) error {
	if ch.imClient == nil {
		return fmt.Errorf("feishu im client not initialized")
	}

	// 检查是否有接收者（类似QQ的处理方式）
	if msg.To == "" {
		return fmt.Errorf("receive_id (msg.To) is required for sending Feishu messages")
	}

	// 序列化消息内容为JSON字符串
	contentStr, err := json.Marshal(map[string]string{
		"text": msg.Content,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal content: %w", err)
	}

	// 构建飞书消息请求（直接使用 To 字段作为接收者）
	receiveIdType := "open_id"
	receiveID := msg.To

	log.Printf("→ 构建飞书消息请求:")
	log.Printf("   receiveID: %s", receiveID)
	log.Printf("   content: %s", string(contentStr))

	// 先构建 body
	body := larkim.NewCreateMessageReqBodyBuilder().
		Content(string(contentStr)).
		MsgType("text").
		ReceiveId(receiveID).
		Build()

	if body == nil {
		return fmt.Errorf("failed to build message body: body is nil")
	}

	log.Printf("   body 构建成功")

	// 再构建 request，传入已构建的 body
	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType(receiveIdType).
		Body(body).
		Build()

	if req == nil {
		return fmt.Errorf("failed to build message request: request is nil")
	}

	log.Printf("   request 构建成功，准备发送")

	// 使用SDK发送消息
	resp, err := ch.imClient.Message.Create(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to send message: %w", err)
	}

	if !resp.Success() {
		return fmt.Errorf("feishu api error: %s (code: %d)", resp.Msg, resp.Code)
	}

	log.Printf("✓ 飞书消息发送成功 (message_id: %s, receive_id: %s)", resp.Data.MessageId, receiveID)
	return nil
}

// ReceiveMessage 接收消息（通过回调）
func (ch *FeishuChannel) ReceiveMessage(ctx context.Context, callback func(msg *Message)) error {
	ch.messageCallback = callback
	return nil
}

// Start 启动通道 - 启动WebSocket持久化连接
func (ch *FeishuChannel) Start(ctx context.Context) error {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.wsStarted {
		return fmt.Errorf("feishu channel already started")
	}

	if ch.appID == "" || ch.appSecret == "" {
		return fmt.Errorf("feishu app_id or app_secret not configured, cannot receive messages")
	}

	log.Printf("→ 启动 [feishu] 通道...")

	// 创建WebSocket客户端（持久化连接方式）
	ch.wsClient = larkws.NewClient(ch.appID, ch.appSecret,
		larkws.WithEventHandler(ch.dispatcher),
		larkws.WithLogLevel(larkcore.LogLevelInfo),
	)

	// 启动WebSocket连接（这是阻塞的，需要在goroutine中运行）
	go func() {
		log.Printf("   正在建立飞书WebSocket持久化连接...")
		err := ch.wsClient.Start(ctx)
		if err != nil {
			log.Printf("✗ 飞书WebSocket连接失败: %v", err)
			ch.mu.Lock()
			ch.wsStarted = false
			ch.mu.Unlock()
			return
		}
		ch.mu.Lock()
		ch.wsStarted = false
		ch.mu.Unlock()
	}()

	ch.wsStarted = true
	log.Printf("✓ [feishu] 通道已启动 (app_id: %s)", ch.appID)
	log.Printf("   正在通过WebSocket持久化连接接收飞书事件...")
	return nil
}

// Stop 停止通道
func (ch *FeishuChannel) Stop() error {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.wsClient != nil && ch.wsStarted {
		log.Printf("→ 停止 [feishu] WebSocket连接...")
		// Note: larkws.Client 没有 Stop() 方法，它会随 context 取消而自动关闭
		// 这里我们只是标记状态
		ch.wsStarted = false
	}

	log.Printf("✓ [feishu] 通道已停止")
	return nil
}

// Close 关闭通道
func (ch *FeishuChannel) Close() error {
	return nil
}

// HandleEvent 处理飞书推送的事件（用于Webhook方式，持久化连接模式下不需要）
func (ch *FeishuChannel) HandleEvent(ctx context.Context, payload []byte) (interface{}, error) {
	// 持久化连接模式下不需要这个方法
	return nil, fmt.Errorf("handleEvent not supported in persistent connection mode")
}
