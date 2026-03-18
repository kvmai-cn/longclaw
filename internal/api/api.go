package api

import (
	"log"
	"net/http"
	"longclaw/internal/agent"
	"longclaw/internal/channel"
	"longclaw/internal/config"

	"github.com/gin-gonic/gin"
)

// API API处理器
type API struct {
	cfg            *config.Config
	channelManager *channel.Manager
	agentManager   *agent.Manager
}

// New 创建API处理器
func New(cfg *config.Config, cm *channel.Manager, am *agent.Manager) *API {
	return &API{
		cfg:            cfg,
		channelManager: cm,
		agentManager:   am,
	}
}

// RegisterRoutes 注册路由
func (a *API) RegisterRoutes(r *gin.Engine) {
	api := r.Group("/api")
	{
		api.POST("/broadcast", a.Broadcast)
		api.POST("/chat", a.Chat)
	}
}

// BroadcastRequest 广播请求
type BroadcastRequest struct {
	Channel string `json:"channel" binding:"required"` // 通道名称，只能传一个
	To      string `json:"to" binding:"required"`      // 接收者标识（必填）
	Content string `json:"content" binding:"required"` // 消息内容
}

// BroadcastResponse 广播响应
type BroadcastResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// Broadcast 广播消息
// @Summary 广播消息到指定通道
// @Tags API
// @Accept json
// @Produce json
// @Param request body BroadcastRequest true "广播请求"
// @Success 200 {object} BroadcastResponse
// @Router /api/broadcast [post]
func (a *API) Broadcast(c *gin.Context) {
	var req BroadcastRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("✗ 广播请求参数错误: %v", err)
		c.JSON(http.StatusBadRequest, BroadcastResponse{
			Success: false,
			Message: err.Error(),
		})
		return
	}

	// 添加调试日志
	log.Printf("收到广播请求:")
	log.Printf("  Channel: %s", req.Channel)
	log.Printf("  To: %s", req.To)
	log.Printf("  Content: %s", req.Content)
	log.Printf("  Content length: %d bytes", len(req.Content))

	msg := &channel.Message{
		Content: req.Content,
		To:      req.To,
	}

	// 获取指定通道
	ch, ok := a.channelManager.Get(req.Channel)
	if !ok {
		log.Printf("✗ 通道不存在: %s", req.Channel)
		c.JSON(http.StatusNotFound, BroadcastResponse{
			Success: false,
			Message: "channel not found: " + req.Channel,
		})
		return
	}

	// 发送消息到指定通道
	log.Printf("→ 发送消息到 [%s] 通道，接收者: %s", req.Channel, req.To)
	if err := ch.SendMessage(c.Request.Context(), msg); err != nil {
		log.Printf("✗ 发送消息失败: %v", err)
		c.JSON(http.StatusInternalServerError, BroadcastResponse{
			Success: false,
			Message: err.Error(),
		})
		return
	}

	log.Printf("✓ 消息发送成功")
	c.JSON(http.StatusOK, BroadcastResponse{
		Success: true,
		Message: "broadcast success",
	})
}

// ChatRequest 聊天请求
type ChatRequest struct {
	Message string `json:"message" binding:"required"` // 消息内容
	UserID  string `json:"user_id"`                   // 用户ID（可选）
	Context string `json:"context"`                   // 上下文（可选）
}

// ChatResponse 聊天响应
type ChatResponse struct {
	Success  bool   `json:"success"`
	Message  string `json:"message"`
	Response string `json:"response,omitempty"`
}

// Chat 调用Agent处理消息
// @Summary 调用Agent处理消息
// @Tags API
// @Accept json
// @Produce json
// @Param request body ChatRequest true "聊天请求"
// @Success 200 {object} ChatResponse
// @Router /api/chat [post]
func (a *API) Chat(c *gin.Context) {
	var req ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, ChatResponse{
			Success: false,
			Message: err.Error(),
		})
		return
	}

	// 检查是否有Agent配置
	_, ok := a.agentManager.Get()
	if !ok {
		c.JSON(http.StatusServiceUnavailable, ChatResponse{
			Success: false,
			Message: "no agent configured",
		})
		return
	}

	// 构建Agent请求
	agentReq := &agent.AgentRequest{
		Message:  req.Message,
		UserID:   req.UserID,
		Context:  req.Context,
		Platform: "web",
	}

	// 调用Agent处理
	resp, err := a.agentManager.Process(c.Request.Context(), agentReq)
	if err != nil {
		c.JSON(http.StatusInternalServerError, ChatResponse{
			Success: false,
			Message: err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, ChatResponse{
		Success:  true,
		Message:  "chat success",
		Response: resp.Content,
	})
}
