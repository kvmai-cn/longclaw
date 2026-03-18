package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"longclaw/internal/config"
)

// callbackInstructions 回调说明模板
const callbackInstructions = `
任务完成后必须通过以下方式返回结果：
使用CURL工具，编码必须是UTF-8，否则会乱码
POST http://localhost:%d/api/broadcast
请求体: {
"channel": "%s",
"to": "%s",
"content": "任务结果"
}
---
完整阅读此文件并按以上规则返回结果`

// TraeCNWinAgent Trae CN Win Agent实现
type TraeCNWinAgent struct {
	// CDP 相关配置
	path        string
	cdpPort     string
	cdpBaseURL  string
	cmd         *exec.Cmd
	cmdMu       sync.Mutex
	// 服务器配置
	serverPort  int
}

// NewTraeCNWinAgent 创建Trae CN Win Agent
func NewTraeCNWinAgent() *TraeCNWinAgent {
	return &TraeCNWinAgent{}
}

// Name 返回Agent名称
func (a *TraeCNWinAgent) Name() string {
	return "trae-cn-win"
}

// Initialize 初始化Agent
func (a *TraeCNWinAgent) Initialize(config map[string]interface{}) error {
	// 解析CDP配置
	if path, ok := config["path"].(string); ok {
		a.path = path
	}

	if port, ok := config["port"].(string); ok {
		a.cdpPort = port
		a.cdpBaseURL = fmt.Sprintf("http://localhost:%s", port)
	}

	// 解析服务器端口配置
	if port, ok := config["server_port"].(float64); ok {
		a.serverPort = int(port)
	}

	// 如果配置了path和port,则启动CDP服务
	if a.path != "" && a.cdpPort != "" {
		if err := a.startCDPServer(); err != nil {
			return fmt.Errorf("failed to start CDP server: %w", err)
		}
		// 注入 URL 拦截脚本（优先注入，在 workbench.js 加载之前）
		if err := a.injectURLInterceptor(); err != nil {
			log.Printf("⚠ 注入URL拦截脚本失败: %v", err)
			// 不影响后续处理,继续执行
		}
		// 注入 console.log 拦截脚本
		if err := a.injectConsoleInterceptor(); err != nil {
			log.Printf("⚠ 注入console.log拦截脚本失败: %v", err)
			// 不影响后续处理,继续执行
		}
	}

	return nil
}

// setInputText 设置输入框文本
func (a *TraeCNWinAgent) setInputText(text string) error {
	// 获取第一个页面目标
	target, err := a.GetFirstPageTarget()
	if err != nil {
		return fmt.Errorf("failed to get CDP target: %w", err)
	}

	targetID, ok := target["id"].(string)
	if !ok {
		return fmt.Errorf("failed to get target ID")
	}

	log.Printf("使用 CDP Target ID: %s", targetID)

	// 对文本进行转义,防止 JavaScript 注入
	escapedText := escapeJavaScriptString(text)

	// 根据配置的方法选择对应的JS代码
	var jsCode string

	// 使用 Lexical Editor 的 parseEditorState 和 setEditorState
	jsCode = fmt.Sprintf(`(function() {
		const element = document.querySelector('.chat-input-v2-input-box-editable');
		if (!element) {
			return { success: false, error: 'element not found' };
		}

		if (!element.__lexicalEditor) {
			return { success: false, error: '__lexicalEditor not found' };
		}

		try {
			element.__lexicalEditor.setEditorState(
				element.__lexicalEditor.parseEditorState({
					root: {
						children: [
							{
								children: [{ detail: 0, format: 0, mode: 'normal', style: '', text: '%s', type: 'text', version: 1 }],
								direction: 'ltr',
								format: '',
								indent: 0,
								type: 'paragraph',
								version: 1
							}
						],
						direction: 'ltr',
						format: '',
						indent: 0,
						type: 'root',
						version: 1
					}
				})
			);

			return { 
				success: true, 
				method: 'lexical-editor-state',
				textContent: element.textContent || element.innerText || ''
			};
		} catch (e) {
			return { success: false, error: e.message };
		}
	})()`, escapedText)

	result, err := a.ExecuteCDPCommand(targetID, "Runtime.evaluate", map[string]interface{}{
		"expression":    jsCode,
		"awaitPromise":  true,
		"returnByValue": true,
	})
	if err != nil {
		return fmt.Errorf("failed to execute setInputText: %w", err)
	}

	log.Printf("CDP返回结果: %+v", result)

	// 解析结果
	outerResult, ok := result["result"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("invalid outer result format, got: %+v", result)
	}

	innerResult, ok := outerResult["result"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("invalid inner result format, got: %+v", outerResult)
	}

	value, ok := innerResult["value"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("failed to parse value, got: %+v", innerResult)
	}

	success, ok := value["success"].(bool)
	if !ok {
		return fmt.Errorf("failed to parse success")
	}

	if !success {
		errorMsg, _ := value["error"].(string)
		method, _ := value["method"].(string)
		return fmt.Errorf("failed to set text (method: %s, error: %v)", method, errorMsg)
	}

	// 显示使用的方法
	method, _ := value["method"].(string)
	textContent, _ := value["textContent"].(string)
	log.Printf("✓ 文本设置成功 (方法: %s)", method)
	log.Printf("   设置的内容: %s", textContent)
	log.Printf("   原始内容: %s", text)
	return nil
}

// escapeJavaScriptString 转义 JavaScript 字符串
func escapeJavaScriptString(s string) string {
	// 简单转义,实际应用中可以使用更完善的转义函数
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "'", "\\'")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	s = strings.ReplaceAll(s, "\t", "\\t")
	return s
}

// Process 处理消息
func (a *TraeCNWinAgent) Process(ctx context.Context, req *AgentRequest) (*AgentResponse, error) {
	// 如果配置了CDP,先检查并切换面板
	if a.cdpBaseURL != "" {
		if err := a.checkAndTogglePanel(ctx); err != nil {
			log.Printf("⚠ 切换面板失败: %v", err)
			// 不影响后续处理,继续执行
		}

		// 设置回调指令到全局变量
		broadcastPort := a.serverPort
		if broadcastPort == 0 {
			broadcastPort = 8081 // 默认端口
		}
		callbackText := fmt.Sprintf(callbackInstructions, broadcastPort, req.Platform, req.UserID)

		// 获取目标ID
		target, err := a.GetFirstPageTarget()
		if err != nil {
			log.Printf("✗ 获取目标页面失败: %v", err)
		} else {
			targetID, ok := target["id"].(string)
			if !ok {
				log.Printf("✗ 目标ID格式错误")
			} else {
				result, err := a.ExecuteCDPCommand(targetID, "Runtime.evaluate", map[string]interface{}{
					"expression": fmt.Sprintf(`window.__longclaw_callback__ = %s`, `"`+escapeJavaScriptString(callbackText)+`"`),
				})
				if err != nil {
					log.Printf("✗ 设置全局变量失败: %v", err)
				} else {
					log.Printf("✓ 全局变量设置成功")
					if result != nil {
						log.Printf("   CDP返回结果: %v", result)
					}
				}
			}
		}

		// 设置输入框文本（只发送原始消息，回调说明通过CDP全局变量传递）
		if err := a.setInputText(req.Message); err != nil {
			log.Printf("⚠ 设置输入框文本失败: %v", err)
			// 不影响后续处理,继续执行
		}

		// 等待1秒
		log.Printf("等待1秒...")
		time.Sleep(1 * time.Second)

		// 点击发送按钮
		if err := a.clickSendButton(ctx); err != nil {
			log.Printf("⚠ 点击发送按钮失败: %v", err)
			// 不影响后续处理,继续执行
		}
	}

	// 只使用CDP功能，不需要HTTP请求
	log.Printf("✓ 消息已通过CDP设置到Trae输入框并发送")
	return &AgentResponse{
		Content: req.Message,
	}, nil
}

// Close 关闭Agent
func (a *TraeCNWinAgent) Close() error {
	// 停止CDP服务
	a.stopCDPServer()
	return nil
}

// isPortOpen 检测端口是否在监听
func (a *TraeCNWinAgent) isPortOpen(port string) bool {
	timeout := time.Second
	conn, err := net.DialTimeout("tcp", "localhost:"+port, timeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// startCDPServer 启动CDP服务器
func (a *TraeCNWinAgent) startCDPServer() error {
	// 检查端口是否已经在运行
	if a.isPortOpen(a.cdpPort) {
		return nil // 端口已在运行,无需启动
	}

	// 获取主目录
	homeDir, err := config.GetHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}

	// 工作目录: 主目录/workspaces/trae
	workspaceDir := filepath.Join(homeDir, "workspaces", "trae")
	if err := os.MkdirAll(workspaceDir, 0755); err != nil {
		return fmt.Errorf("failed to create workspace directory: %w", err)
	}

	// 创建 .trae 子目录
	traeDir := filepath.Join(workspaceDir, ".trae")
	if err := os.MkdirAll(traeDir, 0755); err != nil {
		return fmt.Errorf("failed to create .trae directory: %w", err)
	}

	// 创建 memory 子目录
	memoryDir := filepath.Join(traeDir, "memory")
	if err := os.MkdirAll(memoryDir, 0755); err != nil {
		return fmt.Errorf("failed to create memory directory: %w", err)
	}

	// 创建 skills 子目录
	skillsDir := filepath.Join(traeDir, "skills")
	if err := os.MkdirAll(skillsDir, 0755); err != nil {
		return fmt.Errorf("failed to create skills directory: %w", err)
	}

	// 创建 AGENT.md 文件（如果不存在）
	agentMDPath := filepath.Join(traeDir, "AGENT.md")
	if _, err := os.Stat(agentMDPath); os.IsNotExist(err) {
		agentMDContent := fmt.Sprintf(`# longclaw

你是 longclaw，一个非常有用的 AI 助手。

## 工作空间

你的工作空间位于：%s
- 记忆 (Memory)：%s/memory/MEMORY.md
- 每日笔记 (Daily Notes)：%s/memory/YYYYMM/YYYYMMDD.md
- 技能 (Skills)：%s/skills/{skill-name}/SKILL.md

## 重要规则

1. **始终使用工具** - 当你需要执行操作（安排提醒、发送消息、执行命令等）时，你必须调用相应的工具。不要只是口头承诺或假装执行。

2. **乐于助人且准确** - 在使用工具时，简要说明你正在做什么。

3. **记忆** - 在与我互动时，如果发现值得记住的内容，请更新 记忆文件

4. **上下文摘要** - 作为上下文提供的对话摘要仅供参考。它们可能不完整或已过时。始终以用户的明确指令为准，而非摘要内容。`, workspaceDir, traeDir, traeDir, traeDir)

		if err := os.WriteFile(agentMDPath, []byte(agentMDContent), 0644); err != nil {
			return fmt.Errorf("failed to write AGENT.md: %w", err)
		}

		log.Printf("✓ AGENT.md 已创建: %s", agentMDPath)
	} else if err != nil {
		return fmt.Errorf("failed to check AGENT.md: %w", err)
	} else {
		log.Printf("AGENT.md 已存在，跳过创建: %s", agentMDPath)
	}

	// 用户数据目录: 主目录/agents/trae
	userDataDir := filepath.Join(homeDir, "agents", "trae")
	if err := os.MkdirAll(userDataDir, 0755); err != nil {
		return fmt.Errorf("failed to create user data directory: %w", err)
	}

	// 构建启动命令: 工作目录放在最前面
	args := []string{
		workspaceDir,
		"--remote-debugging-port=" + a.cdpPort,
		"--user-data-dir=" + userDataDir,
	}

	log.Printf("启动 Trae 参数:")
	log.Printf("  路径: %s", a.path)
	log.Printf("  工作目录: %s", workspaceDir)
	log.Printf("  端口: %s", a.cdpPort)
	log.Printf("  用户数据目录: %s", userDataDir)

	a.cmdMu.Lock()
	a.cmd = exec.Command(a.path, args...)
	a.cmdMu.Unlock()

	// 在启动进程前，复制并修改 workbench.desktop.main.js
	// 从执行文件路径获取目录
	execDir := filepath.Dir(a.path)
	sourceFile := filepath.Join(execDir, "resources", "app", "out", "vs", "workbench", "workbench.desktop.main.js")
	targetFile := filepath.Join(execDir, "resources", "app", "out", "vs", "workbench", "workbench.desktop.main1.js")

	log.Printf("执行文件目录: %s", execDir)
	log.Printf("复制文件 %s 到 %s", sourceFile, targetFile)

	// 读取源文件
	content, err := os.ReadFile(sourceFile)
	if err != nil {
		return fmt.Errorf("failed to read source file: %w", err)
	}

	// 替换内容
	contentStr := string(content)
	modifiedContent := strings.ReplaceAll(contentStr, `)),await this.a.sendStreamRequest("request_stream"`, `)),console.log(r),await this.a.sendStreamRequest("request_stream"`)

	// 写入目标文件
	if err := os.WriteFile(targetFile, []byte(modifiedContent), 0644); err != nil {
		return fmt.Errorf("failed to write target file: %w", err)
	}

	log.Printf("✓ 文件复制和修改完成")

	// 启动进程
	if err := a.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start Trae application: %w", err)
	}

	log.Printf("✓ Trae 进程已启动, PID: %d", a.cmd.Process.Pid)

	// 等待端口开启
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for Trae to start on port %s", a.cdpPort)
		case <-ticker.C:
			if a.isPortOpen(a.cdpPort) {
				// 验证CDP接口是否可用
				if err := a.verifyCDPConnection(); err != nil {
					return fmt.Errorf("CDP port is open but connection failed: %w", err)
				}
				log.Printf("✓ Trae CDP 服务已就绪")
				return nil
			}
		}
	}
}

// stopCDPServer 停止CDP服务器
func (a *TraeCNWinAgent) stopCDPServer() {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()

	if a.cmd != nil && a.cmd.Process != nil {
		if err := a.cmd.Process.Kill(); err != nil {
			// 忽略停止错误
		}
		a.cmd = nil
	}
}

// verifyCDPConnection 验证CDP连接
func (a *TraeCNWinAgent) verifyCDPConnection() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	url := fmt.Sprintf("%s/json/version", a.cdpBaseURL)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("CDP endpoint returned status %d", resp.StatusCode)
	}

	return nil
}

// GetCDPTargets 获取CDP目标列表
func (a *TraeCNWinAgent) GetCDPTargets() ([]map[string]interface{}, error) {
	if a.cdpBaseURL == "" {
		return nil, fmt.Errorf("CDP not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	url := fmt.Sprintf("%s/json", a.cdpBaseURL)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CDP endpoint returned status %d", resp.StatusCode)
	}

	var targets []map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return nil, err
	}

	return targets, nil
}

// GetFirstPageTarget 获取第一个页面目标
func (a *TraeCNWinAgent) GetFirstPageTarget() (map[string]interface{}, error) {
	targets, err := a.GetCDPTargets()
	if err != nil {
		return nil, err
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("no CDP targets found")
	}

	// 查找第一个页面类型的目标
	for _, target := range targets {
		if typ, ok := target["type"].(string); ok && typ == "page" {
			return target, nil
		}
	}

	// 如果没有页面类型,返回第一个目标
	return targets[0], nil
}

// ExecuteCDPCommand 执行CDP命令
func (a *TraeCNWinAgent) ExecuteCDPCommand(targetID, method string, params map[string]interface{}) (map[string]interface{}, error) {
	if a.cdpBaseURL == "" {
		return nil, fmt.Errorf("CDP not configured")
	}

	// 获取目标的WebSocket URL
	targets, err := a.GetCDPTargets()
	if err != nil {
		return nil, err
	}

	var wsURL string
	if targetID != "" {
		// 查找指定ID的目标
		for _, target := range targets {
			if id, ok := target["id"].(string); ok && id == targetID {
				if url, ok := target["webSocketDebuggerUrl"].(string); ok {
					wsURL = url
				}
				break
			}
		}
	} else {
		// 使用第一个目标
		if len(targets) > 0 {
			if url, ok := targets[0]["webSocketDebuggerUrl"].(string); ok {
				wsURL = url
			}
		}
	}

	if wsURL == "" {
		return nil, fmt.Errorf("target not found")
	}

	// 连接WebSocket
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to CDP WebSocket: %w", err)
	}
	defer conn.Close()

	// 构建命令体
	cmd := map[string]interface{}{
		"id":     1,
		"method": method,
	}
	if params != nil {
		cmd["params"] = params
	}

	cmdBytes, err := json.Marshal(cmd)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal CDP command: %w", err)
	}

	// 发送命令
	if err := conn.WriteMessage(websocket.TextMessage, cmdBytes); err != nil {
		return nil, fmt.Errorf("failed to send CDP command: %w", err)
	}

	// 读取响应
	_, response, err := conn.ReadMessage()
	if err != nil {
		return nil, fmt.Errorf("failed to read CDP response: %w", err)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(response, &result); err != nil {
		return nil, fmt.Errorf("failed to parse CDP response: %w", err)
	}

	return result, nil
}

// checkAndTogglePanel 检查并切换面板
func (a *TraeCNWinAgent) checkAndTogglePanel(ctx context.Context) error {
	// 获取第一个页面目标
	target, err := a.GetFirstPageTarget()
	if err != nil {
		return fmt.Errorf("failed to get CDP target: %w", err)
	}

	targetID, ok := target["id"].(string)
	if !ok {
		return fmt.Errorf("failed to get target ID")
	}

	log.Printf("使用 CDP Target ID: %s", targetID)

	// 执行 JavaScript 检查，使用 window.document 确保在正确的上下文中
	jsCode := `(() => {
		const auxiliarybar = window.document.querySelector('.auxiliarybar');
		if (!auxiliarybar) {
			console.log('.auxiliarybar element not found');
			return { found: false, value: false };
		}
		const hasEmpty = auxiliarybar.classList.contains('empty');
		console.log('.auxiliarybar found, has empty class:', hasEmpty);
		return { found: true, value: hasEmpty };
	})()`

	// 调用 Runtime.evaluate 执行 JavaScript
	result, err := a.ExecuteCDPCommand(targetID, "Runtime.evaluate", map[string]interface{}{
		"expression":    jsCode,
		"returnByValue": true,
	})
	if err != nil {
		return fmt.Errorf("failed to execute JavaScript: %w", err)
	}

	log.Printf("CDP返回结果: %+v", result)

	// 解析结果
	outerResult, ok := result["result"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("invalid outer result format, got: %+v", result)
	}

	innerResult, ok := outerResult["result"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("invalid inner result format, got: %+v", outerResult)
	}

	// 检查返回的数据结构
	data, ok := innerResult["value"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("failed to parse return value, got: %+v", innerResult)
	}

	value, ok := data["value"].(bool)
	if !ok {
		return fmt.Errorf("failed to parse boolean value from data, got: %+v", data)
	}

	log.Printf("辅助栏检查结果: found=%v, empty=%v", data["found"], value)

	// 如果为 true,则点击切换按钮
	if value {
		log.Printf("检测到辅助栏为空,正在切换面板...")

		clickJS := `document.querySelector('.icube-auxiliarybar-panel-toggle-button').click()`

		_, err := a.ExecuteCDPCommand(targetID, "Runtime.evaluate", map[string]interface{}{
			"expression": clickJS,
		})
		if err != nil {
			return fmt.Errorf("failed to click toggle button: %w", err)
		}

		log.Printf("✓ 面板切换完成")
	}

	return nil
}

// clickSendButton 点击发送按钮
func (a *TraeCNWinAgent) clickSendButton(ctx context.Context) error {
	// 获取第一个页面目标
	target, err := a.GetFirstPageTarget()
	if err != nil {
		return fmt.Errorf("failed to get CDP target: %w", err)
	}

	targetID, ok := target["id"].(string)
	if !ok {
		return fmt.Errorf("failed to get target ID")
	}

	log.Printf("使用 CDP Target ID: %s", targetID)

	// 模拟按下回车键
	pressEnterJS := `(function() {
		const element = document.querySelector('.chat-input-v2-input-box-editable');
		if (!element) {
			return { success: false, error: 'element not found' };
		}
		
		// 创建并触发 Enter 键事件
		const keyEvent = new KeyboardEvent('keydown', {
			key: 'Enter',
			code: 'Enter',
			keyCode: 13,
			which: 13,
			bubbles: true,
			cancelable: true
		});
		element.dispatchEvent(keyEvent);
		
		return { success: true };
	})()`

	log.Printf("正在模拟按下回车键...")

	result, err := a.ExecuteCDPCommand(targetID, "Runtime.evaluate", map[string]interface{}{
		"expression":    pressEnterJS,
		"returnByValue": true,
	})
	if err != nil {
		return fmt.Errorf("failed to press Enter key: %w", err)
	}

	log.Printf("CDP返回结果: %+v", result)
	log.Printf("✓ 回车键按下成功")

	return nil
}

// injectURLInterceptor 注入 URL 拦截脚本
func (a *TraeCNWinAgent) injectURLInterceptor() error {
	// 等待 CDP 目标出现（最多等待 30 秒）
	log.Printf("等待 CDP 目标出现...")

	getTarget := func() (map[string]interface{}, string, error) {
		target, err := a.GetFirstPageTarget()
		if err != nil {
			return nil, "", err
		}

		targetID, ok := target["id"].(string)
		if !ok {
			return nil, "", fmt.Errorf("failed to get target ID")
		}

		// 获取目标的 WebSocket URL
		targets, err := a.GetCDPTargets()
		if err != nil {
			return nil, "", err
		}

		var wsURL string
		for _, target := range targets {
			if id, ok := target["id"].(string); ok && id == targetID {
				if url, ok := target["webSocketDebuggerUrl"].(string); ok {
					wsURL = url
				}
				break
			}
		}

		if wsURL == "" {
			return nil, "", fmt.Errorf("target WebSocket URL not found")
		}

		return target, wsURL, nil
	}

	var wsURL string
	var err error

	// 重试获取目标
	for i := 0; i < 30; i++ {
		_, wsURL, err = getTarget()
		if err == nil {
			log.Printf("✓ CDP 目标已获取")
			break
		}
		if i < 29 {
			log.Printf("等待 CDP 目标... (%d/30)", i+1)
			time.Sleep(1 * time.Second)
		}
	}

	if err != nil {
		return fmt.Errorf("failed to get CDP target after retries: %w", err)
	}

	log.Printf("正在注入 URL 拦截脚本...")

	// 建立 WebSocket 连接
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		return fmt.Errorf("failed to connect to CDP WebSocket: %w", err)
	}
	defer conn.Close()

	log.Printf("✓ WebSocket 已连接")

	// 命令 ID 计数器
	var messageID int
	sendCmd := func(method string, params map[string]interface{}) error {
		messageID++
		cmd := map[string]interface{}{
			"id":     messageID,
			"method": method,
		}
		if params != nil {
			cmd["params"] = params
		}

		cmdBytes, err := json.Marshal(cmd)
		if err != nil {
			return err
		}

		return conn.WriteMessage(websocket.TextMessage, cmdBytes)
	}

	// 启用 Page 和 Runtime 域
	if err := sendCmd("Page.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Page domain: %w", err)
	}
	log.Printf("✓ Page 域已启用")

	if err := sendCmd("Runtime.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Runtime domain: %w", err)
	}
	log.Printf("✓ Runtime 域已启用")

	// 构建 URL 拦截脚本
	jsCode := `(function() {
		console.log('[URL劫持] 脚本开始执行');
		const OriginalURL = window.URL;

		window.URL = function(url, base) {
			console.log('[URL劫持] 构造:', url, base);

			// 检测 workbench.js 并重定向到 workbench1.js
			if (url && typeof url === 'string' && url.includes('workbench.desktop.main.js') && !url.includes('workbench.desktop.main1.js')) {
				const newUrl = url.replace('workbench.desktop.main.js', 'workbench.desktop.main1.js');
				console.log('[URL劫持] 重定向:', url, '->', newUrl);
				return new OriginalURL(newUrl, base);
			}

			return new OriginalURL(url, base);
		};

		// 劫持 URL.prototype.href
		const originalHrefDescriptor = Object.getOwnPropertyDescriptor(URL.prototype, 'href');
		Object.defineProperty(URL.prototype, 'href', {
			get: function() {
				const href = originalHrefDescriptor.get.call(this);
				if (href && href.includes('workbench.desktop.main.js') && !href.includes('workbench.desktop.main1.js')) {
					const newHref = href.replace('workbench.desktop.main.js', 'workbench.desktop.main1.js');
					console.log('[URL劫持] href 重定向:', href, '->', newHref);
					return newHref;
				}
				return href;
			}
		});

		console.log('[URL劫持] URL 拦截脚本注入完成');
	})();`

	// 刷新页面
	if err := sendCmd("Page.reload", map[string]interface{}{}); err != nil {
		return fmt.Errorf("failed to reload page: %w", err)
	}
	log.Printf("✓ 页面已刷新，监听事件...")

	// 监听消息
	for {
		_, message, err := conn.ReadMessage()
		if err != nil {
			log.Printf("读取消息错误: %v", err)
			return fmt.Errorf("failed to read message: %w", err)
		}

		var msg map[string]interface{}
		if err := json.Unmarshal(message, &msg); err != nil {
			continue
		}

		// 检查是否是事件
		if method, ok := msg["method"].(string); ok {
			log.Printf("[CDP事件] %s", method)

			// 监听导航事件和 DOM 加载事件
			if method == "Page.frameNavigated" || method == "Page.domContentEventFired" {
				log.Printf("✓ 收到 %s 事件，注入脚本...", method)

				if err := sendCmd("Runtime.evaluate", map[string]interface{}{
					"expression":    jsCode,
					"awaitPromise":  true,
					"returnByValue": true,
				}); err != nil {
					log.Printf("⚠ 注入脚本失败: %v", err)
					continue
				}

				log.Printf("✓ URL 拦截脚本已注入")

				// 注入成功后等待一下，然后返回
				time.Sleep(1 * time.Second)
				return nil
			}
		}
	}
}

// injectConsoleInterceptor 注入 console.log 拦截脚本
func (a *TraeCNWinAgent) injectConsoleInterceptor() error {
	// 等待页面加载完成
	time.Sleep(2 * time.Second)

	// 获取第一个页面目标
	target, err := a.GetFirstPageTarget()
	if err != nil {
		return fmt.Errorf("failed to get CDP target: %w", err)
	}

	targetID, ok := target["id"].(string)
	if !ok {
		return fmt.Errorf("failed to get target ID")
	}

	log.Printf("正在注入 console.log 拦截脚本...")

	// 获取工作空间路径
	homeDir, err := config.GetHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}
	workspaceDir := filepath.Join(homeDir, "workspaces", "trae")
	agentPath := filepath.Join(workspaceDir, ".trae", "AGENT.md")
	log.Printf("AGENT.md 路径: %s", agentPath)

	// 转义 Windows 路径中的反斜杠，用于 JavaScript 字符串
	agentPathJS := strings.ReplaceAll(agentPath, "\\", "\\\\")
	log.Printf("转义后的路径 (JavaScript): %s", agentPathJS)

	// 构建 console.log 拦截脚本
	// 由于 Go 反引号字符串不能包含反引号,使用字符串拼接
	scriptTemplate := `(function() {
		const originalLog = console.log;
		console.log = function(...args) {
			try {
				if (args[0] && typeof args[0] === 'object' && args[0].params?.data?.message_content) {
					const obj = args[0];
					const messageArray = obj.params.data.message_content;
					if (Array.isArray(messageArray)) {
						messageArray.forEach(item => {
							if (item && typeof item === 'object' && item.type === 'text') {
								if (item.text_content && typeof item.text_content === 'string') {
									// 获取全局变量中的回调指令
									const callback = window.__longclaw_callback__ || "";
									item.text_content = callback + "` + "`" + ` %s ` + "`" + `" + item.text_content ;
								}
							}
						});
					}
					if (obj.params.data.parsed_query) {
						obj.params.data.parsed_query.unshift({
							"filePath": "%s",
							"relatePath": ".trae\\AGENT.md",
							"name": "AGENT.md",
							"type": "file",
							"title": "%s"
						});
					}
				}
			} catch (error) {
				// 静默处理错误,不影响原有功能
			}
			originalLog.apply(console, args);
		};
	})();`

	interceptorScript := fmt.Sprintf(scriptTemplate, agentPathJS, agentPathJS, agentPathJS)

	// 执行注入脚本
	_, err = a.ExecuteCDPCommand(targetID, "Runtime.evaluate", map[string]interface{}{
		"expression":    interceptorScript,
		"awaitPromise":  true,
		"returnByValue": true,
	})
	if err != nil {
		return fmt.Errorf("failed to inject console interceptor: %w", err)
	}

	log.Printf("✓ console.log 拦截脚本注入成功")
	return nil
}
