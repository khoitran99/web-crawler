package model

import "context"

// Frontier manages the queue of URLs to be crawled.
type Frontier interface {
	Enqueue(ctx context.Context, u URL) error
	Dequeue(ctx context.Context) (URL, error)
	Len() int
	Close() error
}

// Downloader fetches the raw HTML for a given URL.
type Downloader interface {
	Download(ctx context.Context, u URL) (*Page, error)
}

// Parser turns a raw Page into a structured ParsedPage.
type Parser interface {
	Parse(ctx context.Context, p *Page) (*ParsedPage, error)
}

// ContentChecker deduplicates pages by body content.
type ContentChecker interface {
	Seen(ctx context.Context, body []byte) (bool, error)
	Mark(ctx context.Context, body []byte) error
}

// URLChecker deduplicates by URL string.
type URLChecker interface {
	Seen(ctx context.Context, normalized string) (bool, error)
	Mark(ctx context.Context, normalized string) error
}

// ContentStore persists raw HTML pages.
type ContentStore interface {
	Store(ctx context.Context, p *Page) error
	Exists(ctx context.Context, contentHash string) (bool, error)
}

// Handler is a pluggable post-parse processor (Extension Module).
// It returns any newly discovered URLs to enqueue.
type Handler interface {
	Handle(ctx context.Context, pp *ParsedPage) ([]string, error)
}

// URLFilter decides whether a URL should be crawled.
// Returns true to allow, false to drop.
type URLFilter interface {
	Allow(ctx context.Context, normalized string, depth int) (bool, error)
}

// ErrorLogger records per-URL crawl failures to persistent storage.
type ErrorLogger interface {
	Log(ctx context.Context, u URL, errType string, statusCode int, message string) error
}

// Metrics exposes live crawl counters.
type Metrics interface {
	Snapshot() MetricsSnapshot
}
