package engine

import (
	"context"
	"errors"
	"sort"
)

// ScrapeRequest 抓取请求 (Firecrawl v2 aligned)
type ScrapeRequest struct {
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers,omitempty"`
	Timeout         int               `json:"timeout,omitempty"`
	WaitForSelector string            `json:"waitForSelector,omitempty"`
	RemoveSelectors []string          `json:"removeSelectors,omitempty"`

	// Content filtering (Firecrawl v2)
	OnlyMainContent bool   `json:"onlyMainContent,omitempty"`
	MaxAge          int64  `json:"maxAge,omitempty"`
	MinAge          int64  `json:"minAge,omitempty"`
	Location        string `json:"location,omitempty"` // geo-targeting (country code)
	BlockAds        bool   `json:"blockAds,omitempty"`

	// Browser actions (Firecrawl v2)
	Actions []ScrapeAction `json:"actions,omitempty"`
}

// ScrapeAction represents a browser action to perform (Firecrawl v2).
type ScrapeAction struct {
	Type    string                 `json:"type"`
	Options map[string]interface{} `json:"options,omitempty"`
}

// ScrapeResult 抓取结果 (Firecrawl v2 aligned)
type ScrapeResult struct {
	URL      string            `json:"url"`
	HTML     string            `json:"html,omitempty"`
	Markdown string            `json:"markdown,omitempty"`
	Links    []string          `json:"links,omitempty"`
	Images   []string          `json:"images,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Engine   string            `json:"engine,omitempty"`

	// Results from browser actions (Firecrawl v2)
	ActionsResult *ActionsResult `json:"actionsResult,omitempty"`
}

// ActionsResult holds the output of browser actions (screenshots, PDFs).
type ActionsResult struct {
	Screenshots []string `json:"screenshots,omitempty"`
	Pdfs        []string `json:"pdfs,omitempty"`
}

// ScrapeEngine 抓取引擎接口
type ScrapeEngine interface {
	Name() string
	Priority() int
	CanHandle(ctx context.Context, url string) bool
	Scrape(ctx context.Context, req *ScrapeRequest) (*ScrapeResult, error)
}

// ErrNoEngineAvailable 没有可用的引擎
var ErrNoEngineAvailable = errors.New("no engine available")

// Registry 引擎注册表
type Registry struct {
	engines []ScrapeEngine
}

// NewRegistry 创建新的引擎注册表
func NewRegistry() *Registry {
	return &Registry{
		engines: make([]ScrapeEngine, 0),
	}
}

// Register 注册引擎
func (r *Registry) Register(engine ScrapeEngine) {
	r.engines = append(r.engines, engine)
	// 按优先级排序（高优先级在前）
	sort.Slice(r.engines, func(i, j int) bool {
		return r.engines[i].Priority() > r.engines[j].Priority()
	})
}

// GetEngines 获取所有已注册的引擎
func (r *Registry) GetEngines() []ScrapeEngine {
	return r.engines
}

// Scrape 使用注册的引擎抓取页面
// 按优先级尝试每个引擎，直到成功
func (r *Registry) Scrape(ctx context.Context, req *ScrapeRequest) (*ScrapeResult, error) {
	var lastErr error

	for _, e := range r.engines {
		if !e.CanHandle(ctx, req.URL) {
			continue
		}

		result, err := e.Scrape(ctx, req)
		if err == nil {
			return result, nil
		}
		lastErr = err
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ErrNoEngineAvailable
}
