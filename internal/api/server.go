// Package api provides the REST + WebSocket API for the monitoring dashboard.
package api

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/web-crawler/internal/crawler"
	"github.com/web-crawler/internal/db"
	"github.com/web-crawler/internal/logger"
	"github.com/web-crawler/internal/model"
)

// CrawlerController allows the API to pause/resume/stop the crawler.
type CrawlerController interface {
	Pause()
	Resume(ctx context.Context)
	Stop()
	State() string // "running" | "paused" | "stopped"
}

// Server is the HTTP API server.
type Server struct {
	router    *chi.Mux
	hub       *Hub
	querier   *db.Querier
	metrics   *crawler.AtomicMetrics
	frontier  model.Frontier
	ctrl      CrawlerController
	log       *logger.Logger
	addr      string
	broadcastInterval time.Duration
}

// Config holds all Server dependencies.
type Config struct {
	Querier           *db.Querier
	Metrics           *crawler.AtomicMetrics
	Frontier          model.Frontier
	Controller        CrawlerController
	Log               *logger.Logger
	Addr              string
	BroadcastInterval time.Duration
}

// NewServer creates and wires the API server.
func NewServer(config Config) *Server {
	log := config.Log
	if log == nil {
		log = logger.Default()
	}
	interval := config.BroadcastInterval
	if interval == 0 {
		interval = time.Second
	}

	s := &Server{
		querier:           config.Querier,
		metrics:           config.Metrics,
		frontier:          config.Frontier,
		ctrl:              config.Controller,
		log:               log,
		addr:              config.Addr,
		broadcastInterval: interval,
	}

	s.hub = newHub(s)
	s.router = s.buildRouter()
	return s
}

func (s *Server) buildRouter() *chi.Mux {
	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)
	r.Use(middleware.RealIP)

	// REST endpoints
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/stats/history",       s.handleStatsHistory)
		r.Get("/blacklist",           s.handleListBlacklist)
		r.Post("/blacklist",          s.handleAddBlacklist)
		r.Delete("/blacklist/{domain}", s.handleRemoveBlacklist)
		r.Get("/errors",              s.handleListErrors)
		r.Post("/crawler/control",    s.handleCrawlerControl)
		r.Get("/crawler/state",       s.handleCrawlerState)
	})

	// WebSocket endpoint
	r.Get("/ws/metrics", s.hub.ServeWS)

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status":"ok"}`))
	})

	return r
}

// Start runs the HTTP server and the WebSocket broadcast loop.
// It blocks until ctx is cancelled.
func (s *Server) Start(ctx context.Context) error {
	server := &http.Server{
		Addr:    s.addr,
		Handler: s.router,
	}

	go s.hub.run(ctx)

	// Shutdown when context is cancelled
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	s.log.Info("api server starting", "addr", s.addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Handler returns the http.Handler for use in tests.
func (s *Server) Handler() http.Handler { return s.router }

// corsMiddleware adds permissive CORS headers for the local dashboard.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
