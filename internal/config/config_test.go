package config_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/robinxaix/zapspark/internal/config"
)

func TestLoad_FromFile(t *testing.T) {
	// 创建临时配置文件
	content := `
server:
  host: "127.0.0.1"
  port: 3002
database:
  url: "postgres://user:pass@localhost:5432/zapfetch"
redis:
  url: "redis://localhost:6379"
`
	tmpfile, err := os.CreateTemp("", "config-*.yaml")
	assert.NoError(t, err)
	defer os.Remove(tmpfile.Name())

	_, err = tmpfile.WriteString(content)
	assert.NoError(t, err)
	tmpfile.Close()

	// 测试加载
	cfg, err := config.Load(tmpfile.Name())
	assert.NoError(t, err)
	assert.Equal(t, "127.0.0.1", cfg.Server.Host)
	assert.Equal(t, 3002, cfg.Server.Port)
	assert.Contains(t, cfg.Database.URL, "postgres")
	assert.Contains(t, cfg.Redis.URL, "redis")
}

func TestLoad_FromEnv(t *testing.T) {
	// 设置环境变量
	os.Setenv("ZAPFETCH_SERVER_HOST", "0.0.0.0")
	os.Setenv("ZAPFETCH_SERVER_PORT", "8080")
	defer os.Unsetenv("ZAPFETCH_SERVER_HOST")
	defer os.Unsetenv("ZAPFETCH_SERVER_PORT")

	cfg, err := config.Load("")
	assert.NoError(t, err)
	assert.Equal(t, "0.0.0.0", cfg.Server.Host)
	assert.Equal(t, 8080, cfg.Server.Port)
}

func TestLoad_DefaultValues(t *testing.T) {
	// 不设置任何配置，应该使用默认值
	cfg, err := config.Load("")
	assert.NoError(t, err)
	
	// 检查默认值
	assert.Equal(t, "0.0.0.0", cfg.Server.Host)
	assert.Equal(t, 3002, cfg.Server.Port)
	assert.Equal(t, 100, cfg.Redis.PoolSize)
}
