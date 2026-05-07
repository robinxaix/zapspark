package engine

import (
	"context"
	"errors"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

// ErrBrowserLaunchFailed 浏览器启动失败
var ErrBrowserLaunchFailed = errors.New("failed to launch browser")

// ErrPageNavigationFailed 页面导航失败
var ErrPageNavigationFailed = errors.New("page navigation failed")

// RodConfig Rod 浏览器引擎配置
type RodConfig struct {
	// Headless 是否无头模式
	Headless bool
	// Timeout 页面加载超时
	Timeout time.Duration
	// WaitTimeout 等待选择器超时
	WaitTimeout time.Duration
	// Proxy 代理地址
	Proxy string
	// UserAgent 用户代理
	UserAgent string
	// MaxConcurrency 最大并发数
	MaxConcurrency int
}

// DefaultRodConfig 返回默认配置
func DefaultRodConfig() RodConfig {
	return RodConfig{
		Headless:        true,
		Timeout:         30 * time.Second,
		WaitTimeout:     10 * time.Second,
		MaxConcurrency: 5,
	}
}

// RodEngine Rod 浏览器引擎实现
type RodEngine struct {
	browser *rod.Browser
	pool    chan *rod.Page
	config  RodConfig
	name    string
}

// NewRodEngine 创建新的 Rod 引擎
func NewRodEngine(config RodConfig) (*RodEngine, error) {
	return NewRodEngineWithLauncher(config, launcher.New())
}

// NewRodEngineWithLauncher 使用自定义 launcher 创建 Rod 引擎
func NewRodEngineWithLauncher(config RodConfig, l *launcher.Launcher) (*RodEngine, error) {
	// 配置 launcher
	l = l.Headless(config.Headless).
		NoSandbox(true).
		Delete("disable-gpu").
		Delete("disable-dev-shm-usage")

	if config.Proxy != "" {
		l = l.Proxy(config.Proxy)
	}

	// 启动浏览器
	url, err := l.Launch()
	if err != nil {
		return nil, errors.Join(ErrBrowserLaunchFailed, err)
	}

	// 连接浏览器
	browser := rod.New().ControlURL(url)
	if err := browser.Connect(); err != nil {
		return nil, errors.Join(ErrBrowserLaunchFailed, err)
	}

	// 创建页面池
	pool := make(chan *rod.Page, config.MaxConcurrency)
	for i := 0; i < config.MaxConcurrency; i++ {
		page := browser.MustPage()
		if config.UserAgent != "" {
			_ = page.MustSetUserAgent(&proto.NetworkSetUserAgentOverride{
				UserAgent: config.UserAgent,
			})
		}
		pool <- page
	}

	return &RodEngine{
		browser: browser,
		pool:    pool,
		config:  config,
		name:    "rod",
	}, nil
}

// Name 返回引擎名称
func (e *RodEngine) Name() string {
	return e.name
}

// Priority 返回引擎优先级（浏览器引擎优先级较高）
func (e *RodEngine) Priority() int {
	return 50
}

// CanHandle 检查引擎是否可以处理该 URL
// Rod 引擎可以处理所有 HTTP/HTTPS URL
func (e *RodEngine) CanHandle(ctx context.Context, url string) bool {
	return isHTTPURL(url)
}

// Scrape 使用 Rod 浏览器抓取页面
func (e *RodEngine) Scrape(ctx context.Context, req *ScrapeRequest) (*ScrapeResult, error) {
	// 从池中获取页面
	var page *rod.Page
	select {
	case page = <-e.pool:
		// 成功从池中获取
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// 确保页面归还到池中
	defer func() {
		// 重置页面状态
		page.MustResetNavigationHistory()
		// 归还到池中
		select {
		case e.pool <- page:
		default:
			// 池已满，关闭页面
			page.MustClose()
		}
	}()

	// 设置超时时间
	timeout := e.config.Timeout
	if req.Timeout > 0 {
		timeout = time.Duration(req.Timeout) * time.Millisecond
	}

	// 导航到目标 URL
	page.Timeout(timeout).MustNavigate(req.URL)

	// 等待加载
	if req.WaitForSelector != "" {
		// 等待指定选择器出现
		page.Timeout(e.config.WaitTimeout).MustElementsByJS(req.WaitForSelector)
	} else {
		// 等待页面加载完成
		page.MustWaitLoad()
	}

	// 移除不需要的元素
	for _, selector := range req.RemoveSelectors {
		js := "() => { document.querySelectorAll(arguments[0]).forEach(el => el.remove()); }"
		page.MustEvaluate(&rod.EvalOptions{JS: js, JSArgs: []interface{}{selector}})
	}

	// 获取 HTML
	html := page.MustHTML()

	// 获取元数据
	metadata := make(map[string]string)

	// 获取标题
	js := "() => document.title"
	result := page.MustEvaluate(&rod.EvalOptions{JS: js})
	if result != nil && result.Type == proto.RuntimeRemoteObjectTypeString {
		metadata["title"] = result.Value.Get("value").String()
	}

	return &ScrapeResult{
		URL:      req.URL,
		HTML:     html,
		Metadata: metadata,
		Engine:   e.Name(),
	}, nil
}

// Close 关闭浏览器
func (e *RodEngine) Close() error {
	// 关闭所有池中的页面
	close(e.pool)
	for page := range e.pool {
		page.MustClose()
	}

	// 关闭浏览器
	e.browser.MustClose()
	return nil
}

// PoolSize 返回页面池大小
func (e *RodEngine) PoolSize() int {
	return len(e.pool)
}

// isHTTPURL 检查 URL 是否是 HTTP/HTTPS URL
func isHTTPURL(url string) bool {
	return len(url) > 7 && (url[:7] == "http://" || url[:8] == "https://")
}
