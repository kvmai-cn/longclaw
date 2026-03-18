package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"longclaw/internal/api"
	"longclaw/internal/agent"
	"longclaw/internal/channel"
	"longclaw/internal/config"
	"longclaw/internal/router"
	"time"
)

func main() {
	log.Println("========================================")
	log.Println("Longclaw 消息聚合分发系统")
	log.Println("========================================")

	// 显示主目录
	homeDir, err := config.GetHomeDir()
	if err != nil {
		log.Fatalf("✗ 获取主目录失败: %v", err)
	}
	log.Printf("📁 主目录: %s", homeDir)

	// 加载配置
	log.Println("[1/6] 正在加载配置文件...")
	configPath, err := config.GetConfigPath()
	if err != nil {
		log.Fatalf("✗ 获取配置路径失败: %v", err)
	}
	log.Printf("配置文件路径: %s", configPath)
	cfg, err := config.Load("")
	if err != nil {
		log.Fatalf("✗ 配置加载失败: %v", err)
	}
	log.Println("✓ 配置文件加载成功")

	// 创建通道管理器
	channelManager := channel.NewManager()

	// 创建Agent管理器
	agentManager := agent.NewManager(cfg)

	// 设置消息接收回调 - 将通道消息传递给Agent处理
	channelManager.OnMessage(func(msg *channel.Message) {
		log.Printf("📥 收到消息")
		log.Printf("   来源通道: %s", msg.From)
		log.Printf("   目标通道: %s", msg.To)
		log.Printf("   消息内容: %s", msg.Content)
		if msg.Extra != nil {
			log.Printf("   扩展信息: %v", msg.Extra)
		}

		// 将消息发送给Agent处理
		if ag, ok := agentManager.Get(); ok {
			log.Printf("🤖 正在转发消息给Agent处理...")
			req := &agent.AgentRequest{
				Message:  msg.Content,
				From:     msg.From,
				Extra:    msg.Extra,
				Platform: msg.From,
			}

			// 从Extra中提取用户ID
			if msg.Extra != nil {
				if userID, ok := msg.Extra["user_id"].(string); ok {
					req.UserID = userID
				}
			}

			ctx := context.Background()
			resp, err := ag.Process(ctx, req)
			if err != nil {
				log.Printf("✗ Agent处理失败: %v", err)
				return
			}

			log.Printf("✓ Agent处理成功: %s", resp.Content)
		} else {
			log.Printf("○ 未配置Agent，消息未被处理")
		}
	})

	// 初始化Agent
	log.Println("[2/6] 正在初始化Agent...")
	if err := agentManager.Initialize(); err != nil {
		log.Printf("✗ Agent初始化失败: %v", err)
	} else if ag, ok := agentManager.Get(); ok {
		log.Printf("✓ Agent初始化成功: %s", ag.Name())
	} else {
		log.Println("○ 未配置默认Agent")
	}

	// 初始化通道（根据配置）
	log.Println("[3/6] 正在初始化消息通道...")
	enabledChannels := cfg.GetEnabledChannels()
	if len(enabledChannels) == 0 {
		log.Println("○ 没有启用的消息通道")
	} else {
		log.Printf("发现 %d 个启用的通道: %v", len(enabledChannels), enabledChannels)
	}

	for name, chConf := range cfg.Channels {
		if !chConf.Enabled {
			continue
		}

		log.Printf("  → 正在初始化 %s 通道...", name)

		// 根据名称创建对应的通道实例
		var ch channel.Channel
		switch name {
		case "qq":
			ch = channel.NewQQChannel()
		case "feishu":
			ch = channel.NewFeishuChannel()
		default:
			log.Printf("  ✗ 未知的通道类型: %s", name)
			continue
		}

		if err := ch.Initialize(map[string]interface{}{
			"app_id":             chConf.AppID,
			"app_secret":         chConf.AppSecret,
			"sandbox":            chConf.Sandbox,
			"encrypt_key":        chConf.EncryptKey,
			"verification_token": chConf.VerificationToken,
			"event_url":          chConf.EventURL,
		}); err != nil {
			log.Printf("  ✗ %s 通道初始化失败: %v", name, err)
			continue
		}

		channelManager.Register(name, ch)
		log.Printf("  ✓ %s 通道初始化成功", name)
	}

	// 创建API处理器
	apiHandler := api.New(cfg, channelManager, agentManager)

	// 设置路由
	r := router.SetupRouter(cfg, apiHandler)

	// 启动HTTP服务器
	log.Println("[4/6] 正在启动HTTP服务器...")
	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      r,
		ReadTimeout:  time.Duration(cfg.Server.ReadTimeout) * time.Second,
		WriteTimeout: time.Duration(cfg.Server.WriteTimeout) * time.Second,
	}

	// 在goroutine中启动服务器
	go func() {
		log.Printf("✓ HTTP服务器已启动，监听地址: %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("✗ HTTP服务器启动失败: %v", err)
		}
	}()

	// 启动消息通道接收
	log.Println("[5/6] 正在启动消息通道接收...")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		if err := channelManager.StartAll(ctx); err != nil {
			log.Printf("✗ 消息通道接收启动失败: %v", err)
		} else {
			log.Println("✓ 消息通道接收已启动")
		}
	}()

	// 显示启动信息
	log.Println("[6/6] 系统启动完成")
	log.Println("========================================")
	log.Printf("📡 HTTP服务器: http://localhost:%d", cfg.Server.Port)
	log.Printf("🏥 健康检查: http://localhost:%d/health", cfg.Server.Port)
	log.Printf("📢 广播接口: http://localhost:%d/api/broadcast", cfg.Server.Port)
	log.Printf("💬 聊天接口: http://localhost:%d/api/chat", cfg.Server.Port)
	log.Printf("📊 已注册通道数: %d", len(channelManager.GetAll()))
	log.Printf("🤖 Agent状态: %s", func() string {
		if _, ok := agentManager.Get(); ok {
			return "已启用"
		}
		return "未启用"
	}())
	log.Println("========================================")
	log.Println("✅ 系统运行中，按 Ctrl+C 停止服务")
	log.Println("========================================")

	// 优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("\n========================================")
	log.Println("正在停止服务...")

	// 关闭HTTP服务器
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("✗ HTTP服务器关闭失败: %v", err)
	} else {
		log.Println("✓ HTTP服务器已关闭")
	}

	// 停止所有通道
	if err := channelManager.StopAll(); err != nil {
		log.Printf("✗ 停止通道失败: %v", err)
	} else {
		log.Println("✓ 所有通道已停止")
	}

	// 关闭Agent
	if err := agentManager.Close(); err != nil {
		log.Printf("✗ 关闭Agent失败: %v", err)
	} else {
		log.Println("✓ Agent已关闭")
	}

	log.Println("========================================")
	log.Println("👋 服务已退出")
	log.Println("========================================")
}
