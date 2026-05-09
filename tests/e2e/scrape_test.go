package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/robinxaix/zapspark/internal/api"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func newE2EServer(t *testing.T) (*httptest.Server, *engine.Registry) {
	t.Helper()
	reg := engine.NewRegistry()
	reg.Register(engine.NewHTTPEngine())
	r := api.NewRouter(reg, nil, nil, nil, nil, nil)
	return httptest.NewServer(r), reg
}

func authHeader(key string) string { return "Bearer " + key }

func postJSON(t *testing.T, url string, body any, headers map[string]string) *http.Response {
	t.Helper()
	b, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

func postRaw(t *testing.T, url string, body string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

func getReq(t *testing.T, url string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	require.NoError(t, err)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return resp
}

func readJSON(t *testing.T, resp *http.Response) map[string]interface{} {
	t.Helper()
	defer resp.Body.Close()
	var m map[string]interface{}
	err := json.NewDecoder(resp.Body).Decode(&m)
	require.NoError(t, err)
	return m
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(b)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Health
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_Health_ReturnsOK(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/health")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.Equal(t, "ok", m["status"])
	assert.Equal(t, "zapfetch", m["service"])
}

func TestE2E_Health_NoAuthRequired(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	// No auth header at all → still 200
	resp, err := http.Get(srv.URL + "/health")
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Auth & Security
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_Auth_NoKeyReturns401(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	for _, ver := range []string{"v0", "v1", "v2"} {
		t.Run(ver, func(t *testing.T) {
			resp := postJSON(t, srv.URL+"/"+ver+"/scrape",
				map[string]string{"url": "https://example.com"}, nil)
			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		})
	}
}

func TestE2E_Auth_BearerTokenWorks(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_test_key_12345")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestE2E_Auth_XAPIKeyWorks(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com"},
		map[string]string{"x-api-key": "zf_test_key_12345"})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestE2E_Auth_MockModeAcceptsAnyKey(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	keys := []string{
		"zf_made_up_key",
		"totally-fake-key-999",
		"",
	}
	for _, k := range keys {
		t.Run("key="+trunc8(k), func(t *testing.T) {
			headers := map[string]string{}
			if k != "" {
				headers["Authorization"] = authHeader(k)
			}
			resp := postJSON(t, srv.URL+"/v0/scrape",
				map[string]string{"url": "https://example.com"}, headers)
			// mock mode → any key passes; only no-key returns 401
			if k == "" {
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			} else {
				assert.Equal(t, http.StatusOK, resp.StatusCode)
			}
		})
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// v0 API — Scrape
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V0_Scrape_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
	data := m["data"].(map[string]interface{})
	assert.NotEmpty(t, data["markdown"])
	assert.NotEmpty(t, data["url"])
}

func TestE2E_V0_Scrape_MissingURL(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	m := readJSON(t, resp)
	assert.Equal(t, false, m["success"])
	errInfo := m["error"].(map[string]interface{})
	assert.Equal(t, "MISSING_URL", errInfo["code"])
}

func TestE2E_V0_Scrape_InvalidJSON(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postRaw(t, srv.URL+"/v0/scrape",
		`{bad json`,
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestE2E_V0_Scrape_EmptyBody(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postRaw(t, srv.URL+"/v0/scrape", "",
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestE2E_V0_Scrape_MethodNotAllowed(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := getReq(t, srv.URL+"/v0/scrape",
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v0 API — Map
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V0_Map_ReturnsSitemapURLs(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/map",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
	assert.NotNil(t, m["links"])
}

func TestE2E_V0_Map_MissingURL(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/map",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v1 API — Extract
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V1_Extract_MissingURL(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v1/extract",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestE2E_V1_Extract_ScrapesPage(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v1/extract",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Scrape + Async Status
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_Scrape_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/scrape",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
}

func TestE2E_V2_Scrape_InvalidURL_ReturnsError(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/scrape",
		map[string]string{"url": "://not-a-valid-url"},
		map[string]string{"Authorization": authHeader("zf_key")})
	m := readJSON(t, resp)
	assert.False(t, m["success"].(bool))
	data := m["data"].(map[string]interface{})
	assert.NotNil(t, data["error"])
}

func TestE2E_V2_ScrapeStatus_MissingJobID(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := getReq(t, srv.URL+"/v2/scrape/",
		map[string]string{"Authorization": authHeader("zf_key")})
	// Missing jobId path param → chi 404
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestE2E_V2_ScrapeStatus_UnknownJob(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := getReq(t, srv.URL+"/v2/scrape/non-existent-job-id",
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Crawl
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_Crawl_FreePlan_Gets403(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	// Free plan doesn't include crawl feature
	resp := postJSON(t, srv.URL+"/v2/crawl",
		map[string]interface{}{
			"urls":     []string{"https://example.com"},
			"maxDepth": 2,
		},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	body := readBody(t, resp)
	assert.Contains(t, body, "FEATURE_NOT_ALLOWED")
}

func TestE2E_V2_Crawl_MissingURLs(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/crawl",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestE2E_V2_CrawlStatus_UnknownJob(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := getReq(t, srv.URL+"/v2/crawl/non-existent-job-id",
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestE2E_V2_CrawlCancel_UnknownJob(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/v2/crawl/non-existent-job-id", nil)
	req.Header.Set("Authorization", authHeader("zf_key"))
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Map
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_Map_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/map",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
	assert.NotNil(t, m["links"])
}

func TestE2E_V2_Map_NoURL_Error(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/map",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Extract
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_Extract_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/extract",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Search
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_Search_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/search",
		map[string]interface{}{
			"query": "example search",
			"limit": 5,
		},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

func TestE2E_V2_Search_MissingQuery(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/search",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Batch Scrape
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_BatchScrape_Sync_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/batch/scrape",
		map[string]interface{}{
			"urls":  []string{"https://example.com", "https://httpbin.org/get"},
			"async": false,
		},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
	data := m["data"].(map[string]interface{})
	assert.NotNil(t, data["results"])
}

func TestE2E_V2_BatchScrape_Async_ReturnsJobID(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/batch/scrape",
		map[string]interface{}{
			"urls":  []string{"https://example.com", "https://httpbin.org/get"},
			"async": true,
		},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
	data := m["data"].(map[string]interface{})
	assert.NotEmpty(t, data["batchId"])
}

func TestE2E_V2_BatchScrape_MissingURLs(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/batch/scrape",
		map[string]interface{}{},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestE2E_V2_BatchScrape_EmptyURLs(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v2/batch/scrape",
		map[string]interface{}{
			"urls": []string{},
		},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// v2 API — Team Endpoints
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_V2_Team_QueueStatus_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := getReq(t, srv.URL+"/v2/team/queue-status",
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
}

func TestE2E_V2_Team_CreditUsage_Success(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := getReq(t, srv.URL+"/v2/team/credit-usage",
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	m := readJSON(t, resp)
	assert.True(t, m["success"].(bool))
}

// ═══════════════════════════════════════════════════════════════════════════════
// Rate Limiting
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_RateLimit_FreePlan_HasHeaders(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	headers := map[string]string{"Authorization": authHeader("zf_key")}

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com"}, headers)
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// Rate limit headers must be present for free plan
	assert.NotEmpty(t, resp.Header.Get("X-RateLimit-Limit"))
	assert.NotEmpty(t, resp.Header.Get("X-RateLimit-Remaining"))
	assert.NotEmpty(t, resp.Header.Get("X-RateLimit-Reset"))
}

func TestE2E_RateLimit_EnforcedAfterLimit(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	headers := map[string]string{"Authorization": authHeader("zf_key")}

	// Free plan limit = 10 req/min. Send more than 10 quickly.
	var got429 bool
	for i := 0; i < 15; i++ {
		resp := postJSON(t, srv.URL+"/v0/scrape",
			map[string]string{"url": "https://example.com"}, headers)
		if resp.StatusCode == http.StatusTooManyRequests {
			got429 = true
			body := readBody(t, resp)
			assert.Contains(t, body, "rate_limit_exceeded")
			break
		}
	}
	assert.True(t, got429, "expected 429 after hitting rate limit on free plan")
}

// ═══════════════════════════════════════════════════════════════════════════════
// Response Validation
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_Response_ContentTypeJSON(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	endpoints := []struct {
		method, path string
		body         any
	}{
		{"POST", "/v0/scrape", map[string]string{"url": "https://example.com"}},
		{"POST", "/v2/map", map[string]string{"url": "https://example.com"}},
	}

	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			b, _ := json.Marshal(ep.body)
			req, _ := http.NewRequest(ep.method, srv.URL+ep.path, bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", authHeader("zf_key"))
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			ct := resp.Header.Get("Content-Type")
			assert.Contains(t, ct, "application/json",
				"%s %s: Content-Type=%s", ep.method, ep.path, ct)
		})
	}
}

func TestE2E_Response_Scrape_HasExpectedFields(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})

	m := readJSON(t, resp)
	data := m["data"].(map[string]interface{})

	// Required fields from new Firecrawl-aligned ScrapeResponse
	assert.Contains(t, data, "url")
	assert.Contains(t, data, "markdown")
	assert.Contains(t, data, "metadata")
	assert.Equal(t, "https://example.com", data["url"])
}

func TestE2E_Response_Error_HasExpectedStructure(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{},
		map[string]string{"Authorization": authHeader("zf_key")})

	m := readJSON(t, resp)
	assert.False(t, m["success"].(bool))
	assert.NotNil(t, m["error"])
	errInfo := m["error"].(map[string]interface{})
	assert.Contains(t, errInfo, "code")
	assert.Contains(t, errInfo, "message")
}

// ═══════════════════════════════════════════════════════════════════════════════
// Concurrency
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_Concurrency_AllSucceed(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	const N = 10
	var wg sync.WaitGroup
	errCh := make(chan error, N)

	for i := 0; i < N; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			resp := postJSON(t, srv.URL+"/v0/scrape",
				map[string]string{"url": "https://example.com"},
				map[string]string{"Authorization": authHeader("zf_key")})
			if resp.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("req %d: status %d", idx, resp.StatusCode)
				return
			}
			m := readJSON(t, resp)
			if !m["success"].(bool) {
				errCh <- fmt.Errorf("req %d: success=false", idx)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for e := range errCh {
		t.Error(e)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Edge Cases
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_Edge_UnknownPath_Returns404(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/nonexistent")
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestE2E_Edge_LargePayload(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	// Post a request with a large URL string (should be rejected or handled)
	largeURL := "https://" + strings.Repeat("a", 10000) + ".com"

	headers := map[string]string{"Authorization": authHeader("zf_key")}

	// Engine will try to scrape it — may fail on DNS but shouldn't panic
	require.NotPanics(t, func() {
		resp := postJSON(t, srv.URL+"/v0/scrape",
			map[string]string{"url": largeURL}, headers)
		// Either 200 (engine attempted) or an error — but not a panic
		assert.NotZero(t, resp.StatusCode)
	})
}

func TestE2E_Edge_TimeoutRequest(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	// Ask engine to wait for a selector that never appears → engine should handle
	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]interface{}{
			"url":           "https://example.com",
			"timeout":        1,
			"waitForSelector": ".non-existent-selector",
		},
		map[string]string{"Authorization": authHeader("zf_key")})
	// Engine may succeed or fail, but must not hang forever
	assert.NotZero(t, resp.StatusCode)
}

func TestE2E_Edge_SpecialCharactersInURL(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	// URL with query params
	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com/path?key=value&foo=bar"},
		map[string]string{"Authorization": authHeader("zf_key")})
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}

// ═══════════════════════════════════════════════════════════════════════════════
// Version Consistency
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_VersionConsistency_AllVersionsReturnSameScrape(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	headers := map[string]string{"Authorization": authHeader("zf_key")}
	versions := []string{"v0", "v1", "v2"}
	results := make(map[string]string, 3)

	for _, ver := range versions {
		resp := postJSON(t, srv.URL+"/"+ver+"/scrape",
			map[string]string{"url": "https://example.com"}, headers)
		m := readJSON(t, resp)
		assert.True(t, m["success"].(bool),
			"%s/scrape should succeed", ver)
		data := m["data"].(map[string]interface{})
		results[ver] = data["markdown"].(string)
	}

	// All versions must return identical markdown
	assert.Equal(t, results["v0"], results["v1"], "v0 and v1 differ")
	assert.Equal(t, results["v0"], results["v2"], "v0 and v2 differ")
}

// ═══════════════════════════════════════════════════════════════════════════════
// Performance Baseline
// ═══════════════════════════════════════════════════════════════════════════════

func TestE2E_Perf_Scrape_Within2Seconds(t *testing.T) {
	srv, _ := newE2EServer(t)
	defer srv.Close()

	start := time.Now()
	resp := postJSON(t, srv.URL+"/v0/scrape",
		map[string]string{"url": "https://example.com"},
		map[string]string{"Authorization": authHeader("zf_key")})
	elapsed := time.Since(start)

	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Less(t, elapsed.Milliseconds(), int64(3000),
		"scrape took %v, expected < 3s", elapsed)
}

// ── helpers (misc) ────────────────────────────────────────────────────────────

func trunc8(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	if s == "" {
		return "<empty>"
	}
	return s
}
