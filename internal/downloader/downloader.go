package downloader

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/web-crawler/internal/model"
)

// ErrDisallowed is returned when robots.txt blocks the URL.
var ErrDisallowed = errors.New("downloader: disallowed by robots.txt")

// ErrNotHTML is returned when the response Content-Type is not text/html.
var ErrNotHTML = errors.New("downloader: not an HTML response")

// Downloader implements model.Downloader.
type Downloader struct {
	client      *http.Client
	dns         *DNSCache
	robots      *RobotsCache
	maxBodySize int64
	maxRetries  int
}

// New creates a Downloader wiring the HTTP client, DNS cache, and robots cache.
func New(client *http.Client, dns *DNSCache, robots *RobotsCache, maxBodySize int64) *Downloader {
	return &Downloader{
		client:      client,
		dns:         dns,
		robots:      robots,
		maxBodySize: maxBodySize,
		maxRetries:  3,
	}
}

// Download fetches the HTML for u, respecting robots.txt and retrying on transient errors.
func (d *Downloader) Download(ctx context.Context, u model.URL) (*model.Page, error) {
	// 1. Robots check
	allowed, err := d.robots.Allowed(ctx, u.Normalized)
	if err != nil {
		return nil, fmt.Errorf("robots check: %w", err)
	}
	if !allowed {
		return nil, ErrDisallowed
	}

	// 2. Fetch with retry
	var (
		resp    *http.Response
		fetchErr error
	)
	backoff := time.Second
	for attempt := 0; attempt < d.maxRetries; attempt++ {
		resp, fetchErr = d.fetch(ctx, u.Normalized)
		if fetchErr == nil {
			break
		}
		if isPermanentError(fetchErr) {
			return nil, fetchErr
		}
		// Transient error: wait and retry
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
		}
		backoff *= 2
	}
	if fetchErr != nil {
		return nil, fetchErr
	}
	defer resp.Body.Close()

	// 3. Validate Content-Type
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/html") && ct != "" {
		return nil, ErrNotHTML
	}

	// 4. Read body (capped)
	body, err := io.ReadAll(io.LimitReader(resp.Body, d.maxBodySize))
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	return &model.Page{
		URL:         u,
		Body:        body,
		StatusCode:  resp.StatusCode,
		ContentType: ct,
		FetchedAt:   time.Now(),
	}, nil
}

func (d *Downloader) fetch(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		resp.Body.Close()
		return nil, fmt.Errorf("server error: status %d", resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		resp.Body.Close()
		return nil, fmt.Errorf("%w: status %d", errPermanent, resp.StatusCode)
	}
	return resp, nil
}

// errPermanent marks an error as non-retryable.
var errPermanent = errors.New("permanent error")

func isPermanentError(err error) bool {
	return errors.Is(err, errPermanent) ||
		errors.Is(err, ErrDisallowed) ||
		errors.Is(err, ErrNotHTML) ||
		errors.Is(err, ErrTooManyRedirects)
}
