package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// IFlowAgent iFlow Agent实现
type IFlowAgent struct {
	apiURL      string
	apiKey      string
	workspaceID string
	timeout     time.Duration
	client      *http.Client
}

// NewIFlowAgent 创建iFlow Agent
func NewIFlowAgent() *IFlowAgent {
	return &IFlowAgent{}
}

// Name 返回Agent名称
func (a *IFlowAgent) Name() string {
	return "iflow"
}

// Initialize 初始化Agent
func (a *IFlowAgent) Initialize(config map[string]interface{}) error {
	// 解析配置
	if apiURL, ok := config["api_url"].(string); ok {
		a.apiURL = apiURL
	} else {
		a.apiURL = "https://api.iflow.com/v1"
	}

	if apiKey, ok := config["api_key"].(string); ok {
		a.apiKey = apiKey
	}

	if workspaceID, ok := config["workspace_id"].(string); ok {
		a.workspaceID = workspaceID
	}

	if timeout, ok := config["timeout"].(float64); ok {
		a.timeout = time.Duration(timeout) * time.Second
	} else {
		a.timeout = 30 * time.Second
	}

	// 创建HTTP客户端
	a.client = &http.Client{
		Timeout: a.timeout,
	}

	return nil
}

// Process 处理消息
func (a *IFlowAgent) Process(ctx context.Context, req *AgentRequest) (*AgentResponse, error) {
	// 构建请求体
	requestBody := map[string]interface{}{
		"workspace_id": a.workspaceID,
		"input": map[string]interface{}{
			"message":  req.Message,
			"context":  req.Context,
			"user_id":  req.UserID,
			"platform": req.Platform,
		},
	}

	// 添加扩展字段
	if req.Extra != nil {
		requestBody["input"].(map[string]interface{})["extra"] = req.Extra
	}

	// 序列化请求体
	jsonData, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// 创建HTTP请求
	url := fmt.Sprintf("%s/execute", a.apiURL)
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// 设置请求头
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+a.apiKey)

	// 发送请求
	resp, err := a.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	// 读取响应
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	// 检查响应状态
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("api error: %s", string(body))
	}

	// 解析响应
	var apiResp struct {
		Success bool `json:"success"`
		Data    struct {
			Output   string                 `json:"output"`
			Metadata map[string]interface{} `json:"metadata"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	if !apiResp.Success {
		return nil, fmt.Errorf("api returned unsuccessful response")
	}

	// 返回结果
	return &AgentResponse{
		Content:  apiResp.Data.Output,
		Metadata: apiResp.Data.Metadata,
	}, nil
}

// Close 关闭Agent
func (a *IFlowAgent) Close() error {
	// 清理资源
	return nil
}
