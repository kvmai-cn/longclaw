package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	eventv1 "github.com/larksuite/oapi-sdk-go/v3/service/event/v1"
	"github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/core/consts"
	"github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

// FeishuChannel 飞书通道实现
type FeishuChannel struct {
	appID             string
	appSecret         string
	encryptKey        string
	verificationToken string
	eventURL          string
	client            *core.Client
	messageCallback   func(msg *Message)
	dispatcher        *dispatcher.EventDispatcher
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

	// 创建飞书客户端
	ch.client = core.NewClient(
		core.WithAppCredential(core.NewAppCredential(ch.appID, ch.appSecret)),
		core.WithLogLevel(consts.LogLevelInfo),
	)

	// 创建事件分发器
	ch.dispatcher = dispatcher.NewEventDispatcher(func(ctx context.Context, event *dispatcher.Event) error {
		// 打印收到的事件
		log.Printf("📨 飞书收到事件:")
		log.Printf("   事件ID: %s", event.EventId)
		log.Printf("   事件类型: %s", event.Type)
		log.Printf("   时间戳: %s", event.Timestamp)

		// 解析事件内容
		eventData := event.GetEvent()
		eventJSON, _ := json.MarshalIndent(eventData, "   ", "  ")
		log.Printf("   事件内容: %s", string(eventJSON))

		// 如果是消息事件，提取消息内容
		if event.EventType() == "im.message.receive_v1" {
			if msgEvent, ok := eventData.(*eventv1.MessageReceivedEvent); ok {
				content := msgEvent.Message.Content
				log.Printf("   消息内容: %s", content)

				// 尝试解析content（可能是JSON字符串）
				var contentMap map[string]interface{}
				if err := json.Unmarshal([]byte(content), &contentMap); err == nil {
					if text, ok := contentMap["text"].(string); ok {
						log.Printf("   消息文本: %s", text)

						// 调用回调函数
						if ch.messageCallback != nil {
							ch.messageCallback(&Message{
								From:    "feishu",
								Content: text,
							})
						}
					}
				}

				// 提取发送者信息
				if msgEvent.Sender != nil && msgEvent.Sender.SenderId != nil {
					log.Printf("   发送者ID: %s", msgEvent.Sender.SenderId.UserId)
					log.Printf("   发送者OpenID: %s", msgEvent.Sender.SenderId.OpenId)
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
	if ch.client == nil {
		return fmt.Errorf("feishu client not initialized")
	}

	// 序列化消息内容为JSON字符串
	contentJSON, err := json.Marshal(map[string]string{
		"text": msg.Content,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal content: %w", err)
	}

	// 构建飞书消息请求
	req := v1.NewCreateMessageReqBuilder().
		ReceiveIdType("open_id").
		MsgType("text").
		Body(v1.NewCreateMessageReqBodyBuilder().
			Content(string(contentJSON)).
			Build()).
		Build()

	// 添加接收者信息
	if msg.Extra != nil {
		if receiveID, ok := msg.Extra["receive_id"].(string); ok {
			req.ReceiveId = receiveID
		}
		if receiveIDType, ok := msg.Extra["receive_id_type"].(string); ok {
			req.ReceiveIdType = receiveIDType
		}
		if msgType, ok := msg.Extra["msg_type"].(string); ok {
			req.MsgType = msgType
		}
	}

	// 使用SDK发送消息
	imService := v1.NewMessageService(ch.client)
	resp, err := imService.CreateMessage(ctx, req)
	if err != nil {
		return fmt.Errorf("failed to send message: %w", err)
	}

	if resp.StatusCode != 0 {
		return fmt.Errorf("feishu api error: %s (code: %d)", resp.Msg, resp.StatusCode)
	}

	return nil
}

// ReceiveMessage 接收消息（通过回调）
func (ch *FeishuChannel) ReceiveMessage(ctx context.Context, callback func(msg *Message)) error {
	ch.messageCallback = callback
	return nil
}

// Start 启动通道 - 启动WebSocket监听
func (ch *FeishuChannel) Start(ctx context.Context) error {
	if ch.appID == "" || ch.appSecret == "" {
		return fmt.Errorf("feishu app_id or app_secret not configured, cannot receive messages")
	}

	// 使用SDK启动WebSocket监听
	eventService := eventv1.NewEventService(ch.client)

	// 获取WebSocket URL
	getWSURLReq := eventv1.NewGetWebSocketURLReqBuilder().
		Body(eventv1.NewGetWebSocketURLReqBodyBuilder().
			AppId(ch.appID).
			Build()).
		Build()

	wsURLResp, err := eventService.GetWebSocketURL(ctx, getWSURLReq)
	if err != nil {
		return fmt.Errorf("failed to get websocket URL: %w", err)
	}

	if wsURLResp.StatusCode != 0 {
		return fmt.Errorf("failed to get websocket URL: %s (code: %d)", wsURLResp.Msg, wsURLResp.StatusCode)
	}

	wsURL := wsURLResp.Data.Url
	log.Printf("✓ 飞书WebSocket URL获取成功: %s", wsURL)

	// 启动WebSocket连接监听消息
	if err := ch.dispatcher.StartWebSocket(ctx, wsURL, ch.verificationToken, ch.encryptKey); err != nil {
		return fmt.Errorf("failed to start websocket: %w", err)
	}

	log.Printf("✓ 飞书WebSocket监听已启动")
	return nil
}

// Stop 停止通道
func (ch *FeishuChannel) Stop() error {
	// 停止WebSocket监听
	if ch.dispatcher != nil {
		ch.dispatcher.StopWebSocket()
		log.Printf("✓ 飞书WebSocket监听已停止")
	}
	return nil
}

// Close 关闭通道
func (ch *FeishuChannel) Close() error {
	// 清理资源
	if ch.dispatcher != nil {
		ch.dispatcher.StopWebSocket()
	}
	return nil
}
