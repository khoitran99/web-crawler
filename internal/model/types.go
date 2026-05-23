package model

import "time"

// URL represents a crawl target with its full context.
type URL struct {
	Raw        string
	Normalized string
	Host       string
	Depth      int
	Priority   int // 1 (lowest) – 5 (highest)
}

// Page is the raw downloaded response for a URL.
type Page struct {
	URL         URL
	Body        []byte
	StatusCode  int
	ContentType string
	FetchedAt   time.Time
}

// ParsedPage is the structured output of the HTML parser.
type ParsedPage struct {
	URL      URL
	Title    string
	Links    []string // raw href attribute values (not yet resolved)
	BodyText string
}

// MetricsSnapshot is a point-in-time view of crawler activity.
type MetricsSnapshot struct {
	Timestamp      time.Time `json:"timestamp"`
	QPS            float64   `json:"qps"`
	PagesTotal     int64     `json:"pages_total"`
	PagesDeduped   int64     `json:"pages_deduped"`
	URLsDiscovered int64     `json:"urls_discovered"`
	Errors         int64     `json:"errors"`
	FrontierDepth  int       `json:"frontier_depth"`
	ActiveWorkers  int       `json:"active_workers"`
}
