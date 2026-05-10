package engine

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	md "github.com/JohannesKaufmann/html-to-markdown"
	"github.com/PuerkitoBio/goquery"
)

// ---------------------------------------------------------------------------
// Shared pooled transport — reused across all HTTP engines.
// ---------------------------------------------------------------------------
var httpTransport = &http.Transport{
	DialContext: (&net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext,
	MaxIdleConns:          100,
	MaxIdleConnsPerHost:   20,
	MaxConnsPerHost:       50,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
	ForceAttemptHTTP2:     true,
}

// shared markdown converter (thread-safe).
var mdConverter = md.NewConverter("", true, nil)

// ---------------------------------------------------------------------------
// HTTPEngine
// ---------------------------------------------------------------------------

// HTTPEngine is a fast HTTP scraper backed by a pooled transport.
type HTTPEngine struct {
	client *http.Client
}

// NewHTTPEngine creates a new HTTP engine with a pooled transport.
func NewHTTPEngine() *HTTPEngine {
	return &HTTPEngine{
		client: &http.Client{
			Transport: httpTransport,
			Timeout:   30 * time.Second,
		},
	}
}

// Name returns "http".
func (e *HTTPEngine) Name() string { return "http" }

// Priority returns 50.
func (e *HTTPEngine) Priority() int { return 50 }

// CanHandle returns true for http:// and https:// URLs.
func (e *HTTPEngine) CanHandle(ctx context.Context, url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

// Scrape fetches a page and extracts content using goquery + html-to-markdown.
func (e *HTTPEngine) Scrape(ctx context.Context, req *ScrapeRequest) (*ScrapeResult, error) {
	// Per-request timeout (via context, thread-safe)
	reqCtx := ctx
	var cancel context.CancelFunc
	if req.Timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, time.Duration(req.Timeout)*time.Millisecond)
		defer cancel()
	}

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("User-Agent",
		"Mozilla/5.0 (compatible; ZapSpark/1.0; +https://github.com/robinxaix/zapspark)")
	httpReq.Header.Set("Accept",
		"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	httpReq.Header.Set("Accept-Language", "en-US,en;q=0.5")

	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := e.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return nil, err
	}

	rawHTML := string(body)

	// Parse with goquery (proper CSS selector engine, not regex)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(rawHTML))
	if err != nil {
		// Fallback: still return raw data even if parsing fails
		return &ScrapeResult{
			URL:    req.URL,
			HTML:   rawHTML,
			Engine: e.Name(),
		}, nil
	}

	links := extractLinks(doc)
	images := extractImages(doc)
	metadata := extractMetadata(doc, resp.Header)

	// Remove elements by CSS selector
	html := rawHTML
	if len(req.RemoveSelectors) > 0 {
		html = removeElements(html, req.RemoveSelectors)
	}

	// Convert to Markdown using a proper converter
	markdown := html
	var mdErr error
	markdown, mdErr = mdConverter.ConvertString(html)
	if mdErr != nil {
		markdown = html // fallback
	}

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

// ---------------------------------------------------------------------------
// HTML extractors (goquery – no regex)
// ---------------------------------------------------------------------------

func extractLinks(doc *goquery.Document) []string {
	links := make([]string, 0)
	seen := make(map[string]bool)
	doc.Find("a[href]").Each(func(_ int, s *goquery.Selection) {
		href, exists := s.Attr("href")
		if exists && href != "" && !seen[href] {
			seen[href] = true
			links = append(links, href)
		}
	})
	return links
}

func extractImages(doc *goquery.Document) []string {
	images := make([]string, 0)
	seen := make(map[string]bool)
	doc.Find("img[src]").Each(func(_ int, s *goquery.Selection) {
		src, exists := s.Attr("src")
		if exists && src != "" && !seen[src] {
			seen[src] = true
			images = append(images, src)
		}
	})
	return images
}

func extractMetadata(doc *goquery.Document, headers http.Header) map[string]string {
	metadata := make(map[string]string)

	if title := doc.Find("title").First().Text(); title != "" {
		metadata["title"] = strings.TrimSpace(title)
	}

	doc.Find(`meta[name="description"]`).Each(func(_ int, s *goquery.Selection) {
		if content, ok := s.Attr("content"); ok && metadata["description"] == "" {
			metadata["description"] = content
		}
	})

	doc.Find(`meta[property="og:title"]`).Each(func(_ int, s *goquery.Selection) {
		if content, ok := s.Attr("content"); ok && metadata["og_title"] == "" {
			metadata["og_title"] = content
		}
	})

	doc.Find(`meta[property="og:description"]`).Each(func(_ int, s *goquery.Selection) {
		if content, ok := s.Attr("content"); ok && metadata["og_description"] == "" {
			metadata["og_description"] = content
		}
	})

	metadata["content_type"] = headers.Get("Content-Type")
	metadata["server"] = headers.Get("Server")

	return metadata
}

func removeElements(html string, selectors []string) string {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return html
	}
	for _, sel := range selectors {
		doc.Find(sel).Remove()
	}
	result, err := doc.Html()
	if err != nil {
		return html
	}
	return result
}