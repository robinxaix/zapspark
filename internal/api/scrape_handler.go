package api

import (
	"encoding/json"
	"net/http"

	"github.com/robinxaix/zapspark/internal/quota"
	"github.com/robinxaix/zapspark/internal/scrape/engine"
)

// ScrapeRequest wraps single-URL scrape parameters.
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

// ScrapeResponse is the HTTP response for single-URL scrape.
type ScrapeResponse struct {
	Success bool                 `json:"success"`
	Data    *engine.ScrapeResult `json:"data,omitempty"`
	Error   *ErrInfo             `json:"error,omitempty"`
}

// ScrapeHandler handles single-URL scrape requests for v0/v1/v2.
func (h *Handlers) ScrapeHandler(w http.ResponseWriter, r *http.Request) {
	var req ScrapeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid JSON body")
		return
	}
	if req.URL == "" {
		writeErr(w, http.StatusBadRequest, "MISSING_URL", "url is required")
		return
	}

	result, err := h.Svc.Scrape(r.Context(), req.URL, req.Headers, req.Timeout, req.WaitForSelector, req.RemoveSelectors)

	// Record quota
	if h.Quota != nil {
		if t := getTeam(r); t != nil {
			h.Quota.RecordUsage(r.Context(), t.TeamID, quota.OpScrape, 1)
		}
	}

	resp := ScrapeResponse{Success: true}
	if err != nil {
		resp.Success = false
		resp.Error = &ErrInfo{Code: "SCRAPE_FAILED", Message: err.Error()}
	} else {
		resp.Data = result
	}

	writeJSON(w, http.StatusOK, resp)
}
