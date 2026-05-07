package engine

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// HTTPEngine HTTP 抓取引擎
type HTTPEngine struct {
	client *http.Client
}

// NewHTTPEngine 创建新的 HTTP 引擎
func NewHTTPEngine() *HTTPEngine {
	return &HTTPEngine{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// Name 返回引擎名称
func (e *HTTPEngine) Name() string { return "http" }

// Priority 返回引擎优先级
func (e *HTTPEngine) Priority() int { return 50 }

// CanHandle 检查是否支持该 URL
func (e *HTTPEngine) CanHandle(ctx context.Context, url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

// Scrape 抓取页面
func (e *HTTPEngine) Scrape(ctx context.Context, req *ScrapeRequest) (*ScrapeResult, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, err
	}

	// 设置默认 headers
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Zapfetch/1.0; +https://github.com/robinxaix/zapspark)")
	httpReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	httpReq.Header.Set("Accept-Language", "en-US,en;q=0.5")

	// 设置自定义 headers
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	// 设置超时
	if req.Timeout > 0 {
		e.client.Timeout = time.Duration(req.Timeout) * time.Millisecond
	}

	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// 读取响应体
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024)) // 10MB limit
	if err != nil {
		return nil, err
	}

	html := string(body)

	// 提取链接
	links := extractLinks(html)

	// 提取图片
	images := extractImages(html)

	// 提取元数据
	metadata := extractMetadata(html, resp.Header)

	// 移除指定元素
	for _, selector := range req.RemoveSelectors {
		html = removeElements(html, selector)
	}

	// 转换为 Markdown
	markdown := htmlToMarkdown(html)

	return &ScrapeResult{
		URL:      req.URL,
		HTML:     html,
		Markdown: markdown,
		Links:    links,
		Images:   images,
		Metadata: metadata,
		Engine:   e.Name(),
	}, nil
}

// extractLinks 从 HTML 中提取链接
func extractLinks(html string) []string {
	re := regexp.MustCompile(`<a[^>]+href=["']([^"']+)["'][^>]*>`)
	matches := re.FindAllStringSubmatch(html, -1)
	
	links := make([]string, 0, len(matches))
	seen := make(map[string]bool)
	
	for _, match := range matches {
		if len(match) > 1 && match[1] != "" && !seen[match[1]] {
			seen[match[1]] = true
			links = append(links, match[1])
		}
	}
	
	return links
}

// extractImages 从 HTML 中提取图片链接
func extractImages(html string) []string {
	re := regexp.MustCompile(`<img[^>]+src=["']([^"']+)["'][^>]*>`)
	matches := re.FindAllStringSubmatch(html, -1)
	
	images := make([]string, 0, len(matches))
	seen := make(map[string]bool)
	
	for _, match := range matches {
		if len(match) > 1 && match[1] != "" && !seen[match[1]] {
			seen[match[1]] = true
			images = append(images, match[1])
		}
	}
	
	return images
}

// extractMetadata 提取元数据
func extractMetadata(html string, headers http.Header) map[string]string {
	metadata := make(map[string]string)

	// 从 HTML 中提取 meta 标签
	titleRe := regexp.MustCompile(`<title[^>]*>([^<]+)</title>`)
	if match := titleRe.FindStringSubmatch(html); len(match) > 1 {
		metadata["title"] = strings.TrimSpace(match[1])
	}

	descRe := regexp.MustCompile(`<meta[^>]+name=["']description["'][^>]+content=["']([^"']+)["']`)
	if match := descRe.FindStringSubmatch(html); len(match) > 1 {
		metadata["description"] = match[1]
	}

	ogTitleRe := regexp.MustCompile(`<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`)
	if match := ogTitleRe.FindStringSubmatch(html); len(match) > 1 {
		metadata["og_title"] = match[1]
	}

	// 从响应头提取
	metadata["content_type"] = headers.Get("Content-Type")
	metadata["server"] = headers.Get("Server")

	return metadata
}

// removeElements 移除匹配的元素
func removeElements(html, selector string) string {
	// 简化实现：移除指定标签
	// 实际应该使用 CSS 选择器
	if strings.HasPrefix(selector, "#") {
		// ID 选择器
		id := strings.TrimPrefix(selector, "#")
		re := regexp.MustCompile(`<[^>]+id=["']` + id + `["'][^>]*>.*?</[^>]+>`)
		html = re.ReplaceAllString(html, "")
	} else if strings.HasPrefix(selector, ".") {
		// Class 选择器
		class := strings.TrimPrefix(selector, ".")
		re := regexp.MustCompile(`<[^>]+class=["'][^"']*` + class + `[^"']*["'][^>]*>.*?</[^>]+>`)
		html = re.ReplaceAllString(html, "")
	} else {
		// 标签选择器
		re := regexp.MustCompile(`<` + selector + `[^>]*>.*?</` + selector + `>`)
		html = re.ReplaceAllString(html, "")
	}
	return html
}

// htmlToMarkdown 将 HTML 转换为简化的 Markdown
func htmlToMarkdown(html string) string {
	// 移除 script 和 style 标签及其内容
	scriptRe := regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`)
	html = scriptRe.ReplaceAllString(html, "")

	styleRe := regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`)
	html = styleRe.ReplaceAllString(html, "")

	// 转换换行标签
	html = strings.ReplaceAll(html, "<br>", "\n")
	html = strings.ReplaceAll(html, "<br/>", "\n")
	html = strings.ReplaceAll(html, "<br />", "\n")

	// 转换段落
	html = strings.ReplaceAll(html, "<p>", "\n\n")
	html = strings.ReplaceAll(html, "</p>", "")

	// 转换标题
	html = strings.ReplaceAll(html, "<h1>", "\n\n# ")
	html = strings.ReplaceAll(html, "</h1>", "\n\n")
	html = strings.ReplaceAll(html, "<h2>", "\n\n## ")
	html = strings.ReplaceAll(html, "</h2>", "\n\n")
	html = strings.ReplaceAll(html, "<h3>", "\n\n### ")
	html = strings.ReplaceAll(html, "</h3>", "\n\n")
	html = strings.ReplaceAll(html, "<h4>", "\n\n#### ")
	html = strings.ReplaceAll(html, "</h4>", "\n\n")

	// 转换列表
	html = strings.ReplaceAll(html, "<ul>", "\n")
	html = strings.ReplaceAll(html, "</ul>", "\n")
	html = strings.ReplaceAll(html, "<li>", "- ")
	html = strings.ReplaceAll(html, "</li>", "\n")

	// 转换链接
	linkRe := regexp.MustCompile(`<a[^>]+href=["']([^"']+)["'][^>]*>([^<]+)</a>`)
	html = linkRe.ReplaceAllString(html, "[$2]($1)")

	// 转换图片
	imgRe := regexp.MustCompile(`<img[^>]+src=["']([^"']+)["'][^>]*alt=["']([^"']+)["'][^>]*>`)
	html = imgRe.ReplaceAllString(html, "![$2]($1)")

	// 转换加粗和斜体
	html = strings.ReplaceAll(html, "<strong>", "**")
	html = strings.ReplaceAll(html, "</strong>", "**")
	html = strings.ReplaceAll(html, "<b>", "**")
	html = strings.ReplaceAll(html, "</b>", "**")
	html = strings.ReplaceAll(html, "<em>", "*")
	html = strings.ReplaceAll(html, "</em>", "*")
	html = strings.ReplaceAll(html, "<i>", "*")
	html = strings.ReplaceAll(html, "</i>", "*")

	// 移除剩余的 HTML 标签
	tagRe := regexp.MustCompile(`<[^>]+>`)
	html = tagRe.ReplaceAllString(html, "")

	// 清理实体
	html = strings.ReplaceAll(html, "&nbsp;", " ")
	html = strings.ReplaceAll(html, "&lt;", "<")
	html = strings.ReplaceAll(html, "&gt;", ">")
	html = strings.ReplaceAll(html, "&amp;", "&")
	html = strings.ReplaceAll(html, "&quot;", `"`)
	html = strings.ReplaceAll(html, "&#39;", "'")
	html = strings.ReplaceAll(html, "&apos;", "'")

	// 清理多余的空白
	lines := strings.Split(html, "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			result = append(result, line)
		}
	}

	return strings.Join(result, "\n\n")
}
