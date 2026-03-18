package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Config 全局配置结构
type Config struct {
	Server   ServerConfig              `json:"server"`
	Log      LogConfig                 `json:"log"`
	Channels map[string]ChannelConf    `json:"channels"`
	Agents   AgentsConfig              `json:"agents"`
}

// ServerConfig 服务器配置
type ServerConfig struct {
	Port         int `json:"port"`
	Mode         int `json:"mode"`
	ReadTimeout  int `json:"read_timeout"`
	WriteTimeout int `json:"write_timeout"`
}

// LogConfig 日志配置
type LogConfig struct {
	Level  string `json:"level"`
	Format string `json:"format"`
	Output string `json:"output"`
}

// ChannelConf 通道通用配置
type ChannelConf struct {
	Enabled           bool   `json:"enabled"`
	AppID             string `json:"app_id,omitempty"`
	AppSecret         string `json:"app_secret,omitempty"`
	Sandbox           bool   `json:"sandbox,omitempty"`
	EncryptKey        string `json:"encrypt_key,omitempty"`
	VerificationToken string `json:"verification_token,omitempty"`
	EventURL          string `json:"event_url,omitempty"`
}

// AgentsConfig Agents配置
type AgentsConfig struct {
	DefaultAgent string                   `json:"default_agent"`
	TraeCNWin    map[string]interface{}   `json:"trae-cn-win,omitempty"`
	IFlow        map[string]interface{}   `json:"iflow,omitempty"`
}

// GetAgentConfig 获取指定Agent的配置
func (a *AgentsConfig) GetAgentConfig(agentName string) (map[string]interface{}, error) {
	switch agentName {
	case "trae-cn-win":
		if a.TraeCNWin == nil {
			return nil, nil
		}
		return a.TraeCNWin, nil
	case "iflow":
		if a.IFlow == nil {
			return nil, nil
		}
		return a.IFlow, nil
	default:
		return nil, nil
	}
}

// GetEnabledChannels 获取启用的通道列表
func (c *Config) GetEnabledChannels() []string {
	var channels []string
	for name, conf := range c.Channels {
		if conf.Enabled {
			channels = append(channels, name)
		}
	}
	return channels
}

var (
	globalConfig *Config
	homeDir      string // longclaw 主目录
)

// GetHomeDir 获取 longclaw 主目录
func GetHomeDir() (string, error) {
	if homeDir != "" {
		return homeDir, nil
	}

	// 根据操作系统确定主目录
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get user home directory: %w", err)
	}

	switch runtime.GOOS {
	case "windows":
		// Windows: 用户目录下 .longclaw
		homeDir = filepath.Join(userHome, ".longclaw")
	case "linux", "darwin":
		// Linux 和 macOS: ~/.longclaw
		homeDir = filepath.Join(userHome, ".longclaw")
	default:
		homeDir = filepath.Join(userHome, ".longclaw")
	}

	// 确保主目录存在
	if err := os.MkdirAll(homeDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create longclaw home directory: %w", err)
	}

	return homeDir, nil
}

// GetConfigPath 获取配置文件路径
func GetConfigPath() (string, error) {
	homeDir, err := GetHomeDir()
	if err != nil {
		return "", err
	}

	configFile := filepath.Join(homeDir, "config.json")

	// 如果配置文件不存在,创建默认配置
	if _, err := os.Stat(configFile); os.IsNotExist(err) {
		if err := createDefaultConfig(configFile); err != nil {
			return "", fmt.Errorf("failed to create default config: %w", err)
		}
	}

	return configFile, nil
}

// createDefaultConfig 创建默认配置文件
func createDefaultConfig(configFile string) error {
	defaultConfig := `{
  "server": {
    "port": 8080,
    "mode": 0,
    "read_timeout": 30,
    "write_timeout": 30
  },
  "log": {
    "level": "info",
    "format": "json",
    "output": "stdout"
  },
  "channels": {
    "qq": {
      "enabled": false,
      "app_id": "",
      "app_secret": ""
    },
    "feishu": {
      "enabled": false,
      "app_id": "",
      "app_secret": "",
      "encrypt_key": "",
      "verification_token": "",
      "event_url": ""
    }
  },
  "agents": {
    "default_agent": "",
    "trae-cn-win": {
      "path": "",
      "port": "",
      "server_port": 8081
    },
    "iflow": {
      "api_url": "https://api.iflow.com/v1",
      "api_key": "",
      "timeout": 30,
      "workspace_id": ""
    }
  }
}`

	if err := os.WriteFile(configFile, []byte(defaultConfig), 0644); err != nil {
		return err
	}

	return nil
}

// Load 加载配置文件
// 如果传入的路径为空,则使用默认的用户目录配置路径
func Load(path string) (*Config, error) {
	// 如果没有指定路径,使用默认路径
	if path == "" {
		var err error
		path, err = GetConfigPath()
		if err != nil {
			return nil, err
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file %s: %w", path, err)
	}

	cfg := &Config{}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config file %s: %w", path, err)
	}

	globalConfig = cfg
	return cfg, nil
}

// GetFilePath 获取主目录下的文件路径
func GetFilePath(filename string) (string, error) {
	homeDir, err := GetHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(homeDir, filename), nil
}

// EnsureDir 确保主目录下的子目录存在
func EnsureDir(dirname string) (string, error) {
	homeDir, err := GetHomeDir()
	if err != nil {
		return "", err
	}

	dirPath := filepath.Join(homeDir, dirname)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return "", fmt.Errorf("failed to create directory %s: %w", dirPath, err)
	}

	return dirPath, nil
}

// Get 获取全局配置
func Get() *Config {
	return globalConfig
}
