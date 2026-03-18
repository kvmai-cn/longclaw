package agent

import (
	"context"
	"longclaw/internal/config"
)

// AgentRequest Agent请求
type AgentRequest struct {
	Message  string                 `json:"message"`
	Context  string                 `json:"context"`
	Extra    map[string]interface{} `json:"extra"`
	From     string                 `json:"from"`    // 来源通道
	UserID   string                 `json:"user_id"` // 用户ID
	Platform string                 `json:"platform"` // 平台
}

// AgentResponse Agent响应
type AgentResponse struct {
	Content  string                 `json:"content"`
	Extra    map[string]interface{} `json:"extra"`
	Metadata map[string]interface{} `json:"metadata"`
}

// Agent Agent接口
type Agent interface {
	// Name 返回Agent名称
	Name() string

	// Initialize 初始化Agent
	Initialize(config map[string]interface{}) error

	// Process 处理消息
	Process(ctx context.Context, req *AgentRequest) (*AgentResponse, error)

	// Close 关闭Agent
	Close() error
}

// Manager Agent管理器
type Manager struct {
	cfg     *config.Config
	agent   Agent
}

// NewManager 创建Agent管理器
func NewManager(cfg *config.Config) *Manager {
	return &Manager{
		cfg: cfg,
	}
}

// Initialize 初始化Agent
func (m *Manager) Initialize() error {
	agentName := m.cfg.Agents.DefaultAgent
	if agentName == "" {
		return nil // 未配置默认Agent
	}

	var agent Agent
	switch agentName {
	case "trae-cn-win":
		agent = NewTraeCNWinAgent()
	case "iflow":
		agent = NewIFlowAgent()
	default:
		return nil // 未知的Agent类型
	}

	agentConfig, err := m.cfg.Agents.GetAgentConfig(agentName)
	if err != nil {
		return err
	}

	if err := agent.Initialize(agentConfig); err != nil {
		return err
	}

	m.agent = agent
	return nil
}

// Get 获取当前Agent
func (m *Manager) Get() (Agent, bool) {
	if m.agent == nil {
		return nil, false
	}
	return m.agent, true
}

// Process 处理消息到当前Agent
func (m *Manager) Process(ctx context.Context, req *AgentRequest) (*AgentResponse, error) {
	if m.agent == nil {
		return nil, ErrAgentNotFound
	}

	return m.agent.Process(ctx, req)
}

// Close 关闭Agent
func (m *Manager) Close() error {
	if m.agent != nil {
		return m.agent.Close()
	}
	return nil
}

var (
	ErrAgentNotFound = &AgentError{Code: "AGENT_NOT_FOUND", Message: "agent not found"}
	ErrProcessFailed = &AgentError{Code: "PROCESS_FAILED", Message: "process message failed"}
)

// AgentError Agent错误
type AgentError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *AgentError) Error() string {
	return e.Message
}
