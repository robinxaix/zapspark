package api

import (
	"net/http"

	"github.com/bytedance/sonic"
	zapfetchv1 "github.com/robinxaix/zapspark/gen/go/zapfetch/v1"
	"github.com/robinxaix/zapspark/internal/quota"
)

// ScrapeRequest wraps single-URL scrape parameters (v0/v1 backward compat).
type ScrapeRequest struct {
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers,omitempty"`
	Timeout         int               `json:"timeout,omitempty"`
	WaitForSelector string            `json:"waitForSelector,omitempty"`
	RemoveSelectors []string          `json:"removeSelectors,omitempty"`
	IncludeHTML     bool              `json:"includeHtml,omitempty"`
	IncludeMarkdown bool              `json:"includeMarkdown,omitempty"`
	IncludeLinks    bool              `json:"includeLinks,omitempty"`
	IncludeImages   bool              `json:"includeImages,omitempty"`
}

// ScrapeHandler handles single-URL scrape requests for v0/v1/v2.
func (h *Handlers) ScrapeHandler(w http.ResponseWriter, r *http.Request) {
	var req ScrapeRequest
	if err := sonic.ConfigDefault.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if req.URL == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_URL", "url is required")
		return
	}

	// Build proto request from legacy fields
	protoReq := &zapfetchv1.ScrapeRequest{
		Url:             req.URL,
		Headers:         req.Headers,
		Timeout:         int32(req.Timeout),
		WaitForSelector: req.WaitForSelector,
		RemoveSelectors: req.RemoveSelectors,
	}

	// Map legacy boolean flags to formats
	if req.IncludeHTML {
		protoReq.Formats = append(protoReq.Formats, &zapfetchv1.Format{Type: zapfetchv1.FormatType_FORMAT_TYPE_HTML})
	}
	if req.IncludeMarkdown {
		protoReq.Formats = append(protoReq.Formats, &zapfetchv1.Format{Type: zapfetchv1.FormatType_FORMAT_TYPE_MARKDOWN})
	}
	if req.IncludeLinks {
		protoReq.Formats = append(protoReq.Formats, &zapfetchv1.Format{Type: zapfetchv1.FormatType_FORMAT_TYPE_LINKS})
	}
	if req.IncludeImages {
		protoReq.Formats = append(protoReq.Formats, &zapfetchv1.Format{Type: zapfetchv1.FormatType_FORMAT_TYPE_IMAGES})
	}
	// Default to markdown if no format specified
	if len(protoReq.Formats) == 0 {
		protoReq.Formats = append(protoReq.Formats, &zapfetchv1.Format{Type: zapfetchv1.FormatType_FORMAT_TYPE_MARKDOWN})
	}

	resp, _ := h.Svc.Scrape(r.Context(), protoReq)

	// Record quota
	if h.Quota != nil {
		if t := getTeam(r); t != nil {
			h.Quota.RecordUsage(r.Context(), t.TeamID, quota.OpScrape, 1)
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": resp.Success,
		"data":    resp,
	})
}
