package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/web-crawler/internal/crawler"
	"github.com/web-crawler/internal/logger"
	"github.com/web-crawler/internal/model"
)

// stubFrontier satisfies model.Frontier for testing.
type stubFrontier struct{ depth int }

func (s *stubFrontier) Enqueue(_ context.Context, _ model.URL) error { return nil }
func (s *stubFrontier) Dequeue(_ context.Context) (model.URL, error)  { return model.URL{}, nil }
func (s *stubFrontier) Len() int                                       { return s.depth }
func (s *stubFrontier) Close() error                                   { return nil }

// stubController satisfies CrawlerController for testing.
type stubController struct{ state string }

func (c *stubController) Pause()                   { c.state = "paused" }
func (c *stubController) Resume(_ context.Context) { c.state = "running" }
func (c *stubController) Stop()                    { c.state = "stopped" }
func (c *stubController) State() string            { return c.state }

// newTestServer builds a Server with no DB querier (nil-safe handlers).
func newTestServer(t *testing.T) *Server {
	t.Helper()
	metrics := crawler.NewMetrics()
	metrics.IncPages()
	metrics.IncPages()
	s := NewServer(Config{
		Querier:  nil,
		Metrics:  metrics,
		Frontier: &stubFrontier{depth: 42},
		Log:      logger.New(nil, logger.LevelError),
	})
	return s
}

func TestHandlerHealth(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("health status = %d; want 200", w.Code)
	}
}

func TestHandlerListBlacklist_EmptyWithNoQuerier(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/blacklist", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d; want 200", w.Code)
	}
}

func TestHandlerAddBlacklist_BadRequest(t *testing.T) {
	s := newTestServer(t)
	body := `{"reason":"test"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/blacklist", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400", w.Code)
	}
}

func TestHandlerAddBlacklist_Success(t *testing.T) {
	s := newTestServer(t)
	body := `{"domain":"evil.com","reason":"spam"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/blacklist", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Errorf("status = %d; want 201", w.Code)
	}
	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["domain"] != "evil.com" {
		t.Errorf("domain = %q; want evil.com", resp["domain"])
	}
}

func TestHandlerStatsHistory_NoQuerier(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats/history", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d; want 200", w.Code)
	}
}

func TestHandlerErrors_NoQuerier(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/errors?limit=10", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d; want 200", w.Code)
	}
}

func TestHandlerCrawlerControl_NoController(t *testing.T) {
	s := newTestServer(t)
	body := `{"action":"pause"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/crawler/control", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d; want 503", w.Code)
	}
}

func TestHandlerCrawlerControl_Pause(t *testing.T) {
	s := newTestServer(t)
	s.ctrl = &stubController{state: "running"}
	body := `{"action":"pause"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/crawler/control", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d; want 200", w.Code)
	}
	var resp map[string]string
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["state"] != "paused" {
		t.Errorf("state = %q; want paused", resp["state"])
	}
}

func TestHandlerCrawlerControl_InvalidAction(t *testing.T) {
	s := newTestServer(t)
	s.ctrl = &stubController{state: "running"}
	body := `{"action":"noop"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/crawler/control", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d; want 400", w.Code)
	}
}

func TestHandlerCrawlerState(t *testing.T) {
	s := newTestServer(t)
	s.ctrl = &stubController{state: "running"}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/crawler/state", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d; want 200", w.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(w.Body).Decode(&resp)
	if resp["state"] != "running" {
		t.Errorf("state = %v; want running", resp["state"])
	}
	if resp["frontier_depth"].(float64) != 42 {
		t.Errorf("frontier_depth = %v; want 42", resp["frontier_depth"])
	}
}
