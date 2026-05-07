package engine

import (
	"os"
	"testing"
	"time"
)

func TestRodEngine_Name(t *testing.T) {
	cfg := DefaultRodConfig()
	cfg.Headless = true
	cfg.MaxConcurrency = 2

	// 需要真实的浏览器环境才能测试完整功能
	// 这里只测试基本配置
	t.Run("config", func(t *testing.T) {
		if cfg.Headless != true {
			t.Error("Headless should be true")
		}
		if cfg.MaxConcurrency != 2 {
			t.Error("MaxConcurrency should be 2")
		}
		if cfg.Timeout != 30*time.Second {
			t.Error("Timeout should be 30 seconds")
		}
	})
}

func TestRodEngine_Config(t *testing.T) {
	t.Run("default_config", func(t *testing.T) {
		cfg := DefaultRodConfig()

		if !cfg.Headless {
			t.Error("default Headless should be true")
		}
		if cfg.MaxConcurrency != 5 {
			t.Error("default MaxConcurrency should be 5")
		}
		if cfg.Timeout != 30*time.Second {
			t.Error("default Timeout should be 30 seconds")
		}
		if cfg.WaitTimeout != 10*time.Second {
			t.Error("default WaitTimeout should be 10 seconds")
		}
	})

	t.Run("custom_config", func(t *testing.T) {
		cfg := RodConfig{
			Headless:        false,
			Timeout:         60 * time.Second,
			WaitTimeout:     20 * time.Second,
			MaxConcurrency:  10,
			Proxy:           "http://proxy:8080",
			UserAgent:       "TestAgent/1.0",
		}

		if cfg.Headless {
			t.Error("custom Headless should be false")
		}
		if cfg.Timeout != 60*time.Second {
			t.Error("custom Timeout should be 60 seconds")
		}
		if cfg.MaxConcurrency != 10 {
			t.Error("custom MaxConcurrency should be 10")
		}
		if cfg.Proxy != "http://proxy:8080" {
			t.Error("custom Proxy should be set")
		}
		if cfg.UserAgent != "TestAgent/1.0" {
			t.Error("custom UserAgent should be set")
		}
	})
}

func TestRodEngine_RequiresBrowser(t *testing.T) {
	// Rod 需要真实的 Chrome/Chromium 环境
	// 在没有浏览器的 CI 环境中跳过
	if os.Getenv("SKIP_BROWSER_TESTS") == "1" {
		t.Skip("Skipping browser tests")
	}
}

func TestHTTPEngine_ScrapeRequest_Fields(t *testing.T) {
	req := ScrapeRequest{
		URL:             "https://example.com",
		Headers:         map[string]string{"Accept": "text/html"},
		Timeout:         30000,
		WaitForSelector: ".main-content",
		RemoveSelectors: []string{".sidebar", ".advertisement"},
	}

	if req.URL != "https://example.com" {
		t.Error("URL mismatch")
	}
	if _, ok := req.Headers["Accept"]; !ok {
		t.Error("Headers should contain Accept")
	}
	if req.Timeout != 30000 {
		t.Error("Timeout mismatch")
	}
	if req.WaitForSelector != ".main-content" {
		t.Error("WaitForSelector mismatch")
	}
	if len(req.RemoveSelectors) != 2 {
		t.Error("RemoveSelectors should have 2 elements")
	}
}
