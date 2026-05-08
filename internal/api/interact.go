package api

import (
	"sync"
	"time"
)

// BrowserSession tracks an interactive browser session bound to a scrape job.
// Aligned with Firecrawl's browser session model.
type BrowserSession struct {
	ID                    string    `json:"id"`
	JobID                 string    `json:"jobId"`
	Status                string    `json:"status"` // "active" | "destroyed"
	CDPUrl                string    `json:"cdpUrl,omitempty"`
	LiveViewUrl           string    `json:"liveViewUrl,omitempty"`
	InteractiveLiveViewUrl string   `json:"interactiveLiveViewUrl,omitempty"`
	CreatedAt             time.Time `json:"createdAt"`
	LastActivity          time.Time `json:"lastActivity"`
	startedAt             time.Time // private, for billing duration calc
}

// InteractRequest is the request body for POST /v2/scrape/{jobId}/interact.
type InteractRequest struct {
	Code     string `json:"code,omitempty"`
	Prompt   string `json:"prompt,omitempty"`
	Language string `json:"language,omitempty"` // "node" | "python" | "bash"
	Timeout  int    `json:"timeout,omitempty"`  // 1–300, default 30
	Origin   string `json:"origin,omitempty"`
}

// InteractResponse is the response body for POST /v2/scrape/{jobId}/interact.
type InteractResponse struct {
	Success               bool   `json:"success"`
	LiveViewUrl           string `json:"liveViewUrl,omitempty"`
	InteractiveLiveViewUrl string `json:"interactiveLiveViewUrl,omitempty"`
	Output                string `json:"output,omitempty"`
	Stdout                string `json:"stdout,omitempty"`
	Result                string `json:"result,omitempty"`
	Stderr                string `json:"stderr,omitempty"`
	ExitCode              int    `json:"exitCode"`
	Killed                bool   `json:"killed"`
	Error                 string `json:"error,omitempty"`
}

// StopInteractResponse is the response for DELETE /v2/scrape/{jobId}/interact.
type StopInteractResponse struct {
	Success            bool   `json:"success"`
	SessionDurationMs  int64  `json:"sessionDurationMs"`
	CreditsBilled      int    `json:"creditsBilled"`
	Error              string `json:"error,omitempty"`
}

// BrowserListResponse is the response for GET /v2/browser.
type BrowserListResponse struct {
	Success  bool              `json:"success"`
	Sessions []*BrowserSession `json:"sessions"`
}

// BrowserSessionManager manages interactive browser sessions in-memory.
// Sessions are indexed by scrape job ID.
type BrowserSessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*BrowserSession // key: jobID
}

// NewBrowserSessionManager creates a new in-memory session manager.
func NewBrowserSessionManager() *BrowserSessionManager {
	return &BrowserSessionManager{
		sessions: make(map[string]*BrowserSession),
	}
}

// GetOrCreate returns the active session for a job, or creates one if none exists.
func (m *BrowserSessionManager) GetOrCreate(jobID string) *BrowserSession {
	m.mu.Lock()
	defer m.mu.Unlock()

	if s, ok := m.sessions[jobID]; ok && s.Status == "active" {
		s.LastActivity = time.Now()
		return s
	}

	now := time.Now()
	s := &BrowserSession{
		ID:           jobID, // session ID === job ID for simplicity
		JobID:        jobID,
		Status:       "active",
		CreatedAt:    now,
		LastActivity: now,
		startedAt:    now,
	}
	m.sessions[jobID] = s
	return s
}

// Get returns the active session for a job, or false if none exists.
func (m *BrowserSessionManager) Get(jobID string) (*BrowserSession, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.sessions[jobID]
	if !ok || s == nil || s.Status == "destroyed" {
		return nil, false
	}
	return s, true
}

// Destroy marks a session as destroyed and returns it (nil if not found).
func (m *BrowserSessionManager) Destroy(jobID string) (*BrowserSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[jobID]
	if !ok || s == nil || s.Status == "destroyed" {
		return nil, false
	}
	s.Status = "destroyed"
	s.LastActivity = time.Now()
	return s, true
}

// List returns sessions filtered by status (empty string = all).
func (m *BrowserSessionManager) List(status string) []*BrowserSession {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var result []*BrowserSession
	for _, s := range m.sessions {
		if s == nil {
			continue
		}
		if status != "" && s.Status != status {
			continue
		}
		result = append(result, s)
	}
	return result
}

// SessionCount returns the number of active sessions.
func (m *BrowserSessionManager) SessionCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, s := range m.sessions {
		if s != nil && s.Status == "active" {
			count++
		}
	}
	return count
}
