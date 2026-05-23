package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
)

// ── Response helpers ─────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// ── Stats ─────────────────────────────────────────────────────────────────────

// handleStatsHistory returns crawl_stats entries for the last N minutes.
func (s *Server) handleStatsHistory(w http.ResponseWriter, r *http.Request) {
	minutes := 60
	if m := r.URL.Query().Get("minutes"); m != "" {
		if v, err := strconv.Atoi(m); err == nil && v > 0 {
			minutes = v
		}
	}
	since := time.Now().Add(-time.Duration(minutes) * time.Minute)

	if s.querier == nil {
		writeJSON(w, http.StatusOK, []map[string]interface{}{})
		return
	}

	stats, err := s.querier.ListStatsHistory(r.Context(), since, 1000)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}
	if stats == nil {
		stats = nil
	}
	writeJSON(w, http.StatusOK, stats)
}

// ── Blacklist ─────────────────────────────────────────────────────────────────

// handleListBlacklist returns all blacklisted domains.
func (s *Server) handleListBlacklist(w http.ResponseWriter, r *http.Request) {
	if s.querier == nil {
		writeJSON(w, http.StatusOK, []interface{}{})
		return
	}
	entries, err := s.querier.ListBlacklist(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

type addBlacklistRequest struct {
	Domain string `json:"domain"`
	Reason string `json:"reason"`
}

// handleAddBlacklist inserts a domain into the blacklist.
func (s *Server) handleAddBlacklist(w http.ResponseWriter, r *http.Request) {
	var req addBlacklistRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Domain == "" {
		writeError(w, http.StatusBadRequest, "domain is required")
		return
	}
	if s.querier == nil {
		writeJSON(w, http.StatusCreated, map[string]string{"domain": req.Domain})
		return
	}
	if err := s.querier.AddToBlacklist(r.Context(), req.Domain, req.Reason); err != nil {
		writeError(w, http.StatusInternalServerError, "insert failed")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"domain": req.Domain, "status": "blacklisted"})
}

// handleRemoveBlacklist removes a domain from the blacklist.
func (s *Server) handleRemoveBlacklist(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	if domain == "" {
		writeError(w, http.StatusBadRequest, "domain param required")
		return
	}
	if s.querier != nil {
		if err := s.querier.RemoveFromBlacklist(r.Context(), domain); err != nil {
			writeError(w, http.StatusInternalServerError, "delete failed")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"domain": domain, "status": "removed"})
}

// ── Errors ────────────────────────────────────────────────────────────────────

// handleListErrors returns recent crawl errors, paginated.
func (s *Server) handleListErrors(w http.ResponseWriter, r *http.Request) {
	limit := 50
	offset := 0
	if l := r.URL.Query().Get("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil && v > 0 && v <= 200 {
			limit = v
		}
	}
	if o := r.URL.Query().Get("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil && v >= 0 {
			offset = v
		}
	}

	if s.querier == nil {
		writeJSON(w, http.StatusOK, []interface{}{})
		return
	}
	errors, err := s.querier.ListRecentErrors(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query failed")
		return
	}
	writeJSON(w, http.StatusOK, errors)
}

// ── Crawler Control ───────────────────────────────────────────────────────────

type controlRequest struct {
	Action string `json:"action"` // "start" | "pause" | "stop"
}

// handleCrawlerControl pauses, resumes, or stops the crawler.
func (s *Server) handleCrawlerControl(w http.ResponseWriter, r *http.Request) {
	var req controlRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if s.ctrl == nil {
		writeError(w, http.StatusServiceUnavailable, "crawler controller not available")
		return
	}

	switch req.Action {
	case "pause":
		s.ctrl.Pause()
	case "start", "resume":
		s.ctrl.Resume(r.Context())
	case "stop":
		s.ctrl.Stop()
	default:
		writeError(w, http.StatusBadRequest, "action must be start|pause|stop")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"action": req.Action,
		"state":  s.ctrl.State(),
	})
}

// handleCrawlerState returns the current crawler state.
func (s *Server) handleCrawlerState(w http.ResponseWriter, r *http.Request) {
	state := "unknown"
	if s.ctrl != nil {
		state = s.ctrl.State()
	}
	snap := s.metrics.Snapshot()
	frontierDepth := 0
	if s.frontier != nil {
		frontierDepth = s.frontier.Len()
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"state":          state,
		"active_workers": snap.ActiveWorkers,
		"pages_total":    snap.PagesTotal,
		"frontier_depth": frontierDepth,
	})
}
