package crawler

import (
	"context"
	"net/url"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/web-crawler/internal/extractor"
	"github.com/web-crawler/internal/logger"
	"github.com/web-crawler/internal/model"
	"github.com/web-crawler/internal/normalizer"
)

// Crawler wires all pipeline stages and manages the worker pool.
type Crawler struct {
	frontier       model.Frontier
	downloader     model.Downloader
	parser         model.Parser
	contentChecker model.ContentChecker
	urlChecker     model.URLChecker
	contentStore   model.ContentStore
	dispatcher     *extractor.Dispatcher
	urlFilter      model.URLFilter
	errLogger      model.ErrorLogger
	metrics        *AtomicMetrics
	workers        int
	log            *logger.Logger
}

// Config holds all Crawler dependencies.
type Config struct {
	Frontier       model.Frontier
	Downloader     model.Downloader
	Parser         model.Parser
	ContentChecker model.ContentChecker
	URLChecker     model.URLChecker
	ContentStore   model.ContentStore
	Dispatcher     *extractor.Dispatcher
	URLFilter      model.URLFilter
	ErrLogger      model.ErrorLogger
	Metrics        *AtomicMetrics
	Workers        int
	Log            *logger.Logger
}

// New creates a Crawler from the given config.
func New(config Config) *Crawler {
	log := config.Log
	if log == nil {
		log = logger.Default()
	}
	return &Crawler{
		frontier:       config.Frontier,
		downloader:     config.Downloader,
		parser:         config.Parser,
		contentChecker: config.ContentChecker,
		urlChecker:     config.URLChecker,
		contentStore:   config.ContentStore,
		dispatcher:     config.Dispatcher,
		urlFilter:      config.URLFilter,
		errLogger:      config.ErrLogger,
		metrics:        config.Metrics,
		workers:        config.Workers,
		log:            log,
	}
}

// Run starts the worker pool and blocks until ctx is cancelled.
func (c *Crawler) Run(ctx context.Context) error {
	g, gCtx := errgroup.WithContext(ctx)
	c.metrics.SetWorkers(c.workers)

	for i := 0; i < c.workers; i++ {
		g.Go(func() error {
			return c.runWorker(gCtx)
		})
	}

	err := g.Wait()
	c.metrics.SetWorkers(0)
	if err == context.Canceled || err == context.DeadlineExceeded {
		return nil
	}
	return err
}

func (c *Crawler) runWorker(ctx context.Context) error {
	for {
		u, err := c.frontier.Dequeue(ctx)
		if err != nil {
			return nil
		}
		c.processURL(ctx, u)
		select {
		case <-ctx.Done():
			return nil
		default:
		}
	}
}

func (c *Crawler) processURL(ctx context.Context, u model.URL) {
	// ── Download ──────────────────────────────────────────────────────────────
	page, err := c.downloader.Download(ctx, u)
	if err != nil {
		c.metrics.IncErrors()
		if c.errLogger != nil {
			_ = c.errLogger.Log(ctx, u, "fetch", 0, err.Error())
		}
		c.log.Debug("download failed", "url", u.Normalized, "err", err)
		return
	}

	// ── Parse ─────────────────────────────────────────────────────────────────
	parsed, err := c.parser.Parse(ctx, page)
	if err != nil {
		c.metrics.IncErrors()
		if c.errLogger != nil {
			_ = c.errLogger.Log(ctx, u, "parse", page.StatusCode, err.Error())
		}
		c.log.Debug("parse failed", "url", u.Normalized, "err", err)
		return
	}

	// ── Content dedup ─────────────────────────────────────────────────────────
	seen, err := c.contentChecker.Seen(ctx, page.Body)
	if err != nil {
		// On Redis failure, skip the page rather than risk duplicate storage.
		c.metrics.IncErrors()
		c.log.Warn("content dedup check failed — skipping page", "url", u.Normalized, "err", err)
		return
	}
	if seen {
		c.metrics.IncDeduped()
		c.log.Debug("duplicate content", "url", u.Normalized)
		return
	}
	if err := c.contentChecker.Mark(ctx, page.Body); err != nil {
		c.log.Warn("content mark failed", "url", u.Normalized, "err", err)
	}

	// ── Store ─────────────────────────────────────────────────────────────────
	if err := c.contentStore.Store(ctx, page); err != nil {
		c.metrics.IncErrors()
		c.log.Warn("store failed", "url", u.Normalized, "err", err)
		return
	}
	c.metrics.IncPages()
	c.log.Info("crawled", "url", u.Normalized, "status", page.StatusCode, "bytes", len(page.Body))

	// ── Discover new URLs ─────────────────────────────────────────────────────
	newURLs := c.dispatcher.Dispatch(ctx, parsed)
	for _, raw := range newURLs {
		norm, err := normalizer.Normalize(raw)
		if err != nil {
			continue
		}
		host := hostOf(norm)
		depth := u.Depth + 1
		candidate := model.URL{Raw: raw, Normalized: norm, Host: host, Depth: depth}

		allowed, err := c.urlFilter.Allow(ctx, norm, depth)
		if err != nil || !allowed {
			continue
		}

		seen, err := c.urlChecker.Seen(ctx, norm)
		if err != nil || seen {
			continue
		}
		if err := c.urlChecker.Mark(ctx, norm); err != nil {
			continue
		}

		c.metrics.IncURLsDiscovered()
		if err := c.frontier.Enqueue(ctx, candidate); err != nil {
			continue
		}
	}
}

func hostOf(normalized string) string {
	u, err := url.Parse(normalized)
	if err != nil {
		return strings.SplitN(normalized, "/", 2)[0]
	}
	return u.Hostname()
}
