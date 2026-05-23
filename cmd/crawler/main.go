package main

import (
	"bufio"
	"context"
	"flag"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v4/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/web-crawler/internal/api"
	"github.com/web-crawler/internal/config"
	"github.com/web-crawler/internal/crawler"
	"github.com/web-crawler/internal/db"
	"github.com/web-crawler/internal/dedup"
	"github.com/web-crawler/internal/downloader"
	"github.com/web-crawler/internal/extractor"
	"github.com/web-crawler/internal/filter"
	"github.com/web-crawler/internal/frontier"
	"github.com/web-crawler/internal/logger"
	"github.com/web-crawler/internal/model"
	"github.com/web-crawler/internal/normalizer"
	"github.com/web-crawler/internal/parser"
	"github.com/web-crawler/internal/storage"
)

func main() {
	flagConfig  := flag.String("config",  "config/config.yaml", "Path to config YAML")
	flagSeeds   := flag.String("seeds",   "seeds.txt",          "Path to seed URLs file")
	flagWorkers := flag.Int("workers",    0,                     "Override config workers (0 = use config)")
	flag.Parse()

	log := logger.Default()

	appConfig, err := config.Load(*flagConfig)
	if err != nil {
		log.Error("load config", "err", err)
		os.Exit(1)
	}
	if *flagWorkers > 0 {
		appConfig.Crawler.Workers = *flagWorkers
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// ── Redis ────────────────────────────────────────────────────────────────
	rdb := redis.NewClient(&redis.Options{
		Addr:     appConfig.Redis.Addr,
		Password: appConfig.Redis.Password,
		DB:       appConfig.Redis.DB,
	})
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Error("redis ping", "err", err)
		os.Exit(1)
	}
	defer rdb.Close()

	// ── PostgreSQL ───────────────────────────────────────────────────────────
	pool, err := pgxpool.Connect(ctx, appConfig.Postgres.DSN)
	if err != nil {
		log.Error("postgres connect", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	querier := db.New(pool)

	// ── Dedup ────────────────────────────────────────────────────────────────
	urlChecker, err := dedup.NewURLChecker(rdb, appConfig.Dedup.BloomCapacity, appConfig.Dedup.BloomFPRate, appConfig.Dedup.BloomPersistInterval)
	if err != nil {
		log.Error("init url checker", "err", err)
		os.Exit(1)
	}
	defer urlChecker.Stop()

	contentChecker := dedup.NewContentChecker(rdb)

	// ── Storage ──────────────────────────────────────────────────────────────
	localStore, err := storage.NewLocalStore(appConfig.Storage.HTMLPath, appConfig.Storage.LRUCacheSize)
	if err != nil {
		log.Error("init local store", "err", err)
		os.Exit(1)
	}

	errLogger := storage.NewErrorLogger(querier)

	// ── Filters ──────────────────────────────────────────────────────────────
	blacklistFilter, err := filter.NewBlacklistFilter(querier, 5*time.Minute)
	if err != nil {
		log.Error("init blacklist filter", "err", err)
		os.Exit(1)
	}
	defer blacklistFilter.Stop()

	spiderTrapFilter := filter.NewSpiderTrapFilter(appConfig.Crawler.SpiderTrapThreshold, querier, blacklistFilter)

	urlFilter := filter.NewChain(
		&filter.SchemeFilter{},
		&filter.ExtensionFilter{},
		&filter.MaxLengthFilter{MaxLen: appConfig.Crawler.MaxURLLength},
		&filter.MaxDepthFilter{MaxDepth: appConfig.Crawler.MaxDepth},
		blacklistFilter,
		spiderTrapFilter,
	)

	// ── Frontier ─────────────────────────────────────────────────────────────
	if err := os.MkdirAll("data", 0o755); err != nil {
		log.Error("create data dir", "err", err)
		os.Exit(1)
	}
	front, err := frontier.New(frontier.Config{
		NumPriorityQueues: appConfig.Frontier.NumPriorityQueues,
		NumBackQueues:     appConfig.Frontier.NumBackQueues,
		BufferSize:        appConfig.Frontier.BufferSize,
		FlushInterval:     appConfig.Frontier.FlushInterval,
		LogPath:           appConfig.Frontier.LogPath,
		PolitenessDelay:   appConfig.Downloader.PolitenessDelay,
		Workers:           appConfig.Crawler.Workers,
	}, func(ctx context.Context, norm string) (bool, error) {
		return urlChecker.Seen(ctx, norm)
	})
	if err != nil {
		log.Error("init frontier", "err", err)
		os.Exit(1)
	}
	defer front.Close()

	// ── Downloader ────────────────────────────────────────────────────────────
	httpClient  := downloader.NewHTTPClient(appConfig.Downloader.PageTimeout, appConfig.Downloader.MaxRedirects, appConfig.Downloader.UserAgent)
	dnsCache    := downloader.NewDNSCache(appConfig.Downloader.DNSCacheTTL)
	robotsCache := downloader.NewRobotsCache(httpClient, appConfig.Downloader.RobotsCacheTTL, appConfig.Downloader.UserAgent)
	dl          := downloader.New(httpClient, dnsCache, robotsCache, appConfig.Downloader.MaxBodySize)

	// ── Parser + Extractor ───────────────────────────────────────────────────
	htmlParser := parser.New()
	linkExt    := extractor.NewLinkExtractor()
	dispatcher := extractor.NewDispatcher(linkExt)

	// ── Metrics ──────────────────────────────────────────────────────────────
	metrics := crawler.NewMetrics()

	// ── Crawler ───────────────────────────────────────────────────────────────
	crawlerCtx, crawlerCancel := context.WithCancel(ctx)
	c := crawler.New(crawler.Config{
		Frontier:       front,
		Downloader:     dl,
		Parser:         htmlParser,
		ContentChecker: contentChecker,
		URLChecker:     urlChecker,
		ContentStore:   localStore,
		Dispatcher:     dispatcher,
		URLFilter:      urlFilter,
		ErrLogger:      errLogger,
		Metrics:        metrics,
		Workers:        appConfig.Crawler.Workers,
		Log:            log,
	})
	ctrl := crawler.NewController(c, crawlerCtx, crawlerCancel)

	// ── Load seeds ────────────────────────────────────────────────────────────
	if err := loadSeeds(ctx, *flagSeeds, front, urlChecker); err != nil {
		log.Error("load seeds", "err", err)
		os.Exit(1)
	}

	// ── API Server ────────────────────────────────────────────────────────────
	apiServer := api.NewServer(api.Config{
		Querier:           querier,
		Metrics:           metrics,
		Frontier:          front,
		Controller:        ctrl,
		Log:               log,
		Addr:              appConfig.API.Addr,
		BroadcastInterval: appConfig.API.WSBroadcastInterval,
	})
	go func() {
		if err := apiServer.Start(ctx); err != nil {
			log.Error("api server error", "err", err)
		}
	}()

	// ── Stats logger ─────────────────────────────────────────────────────────
	go logStats(ctx, metrics, log)

	// ── Run crawler ───────────────────────────────────────────────────────────
	log.Info("crawler starting", "workers", appConfig.Crawler.Workers, "api", appConfig.API.Addr)
	go c.Run(crawlerCtx)

	// Wait for shutdown signal
	<-ctx.Done()
	log.Info("shutting down — flushing state")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = urlChecker.Persist(shutdownCtx)
	log.Info("shutdown complete")
}

func loadSeeds(ctx context.Context, path string, front model.Frontier, urlChecker model.URLChecker) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		norm, err := normalizer.Normalize(line)
		if err != nil {
			continue
		}
		u := model.URL{Raw: line, Normalized: norm, Host: hostOf(norm), Depth: 0, Priority: 5}
		_ = urlChecker.Mark(ctx, norm)
		_ = front.Enqueue(ctx, u)
	}
	return scanner.Err()
}

func hostOf(norm string) string {
	parts := strings.SplitN(norm, "://", 2)
	if len(parts) < 2 {
		return norm
	}
	return strings.SplitN(parts[1], "/", 2)[0]
}

func logStats(ctx context.Context, metrics *crawler.AtomicMetrics, log *logger.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			snap := metrics.Snapshot()
			log.Info("stats",
				"pages", snap.PagesTotal,
				"deduped", snap.PagesDeduped,
				"discovered", snap.URLsDiscovered,
				"errors", snap.Errors,
				"workers", snap.ActiveWorkers,
			)
		}
	}
}
