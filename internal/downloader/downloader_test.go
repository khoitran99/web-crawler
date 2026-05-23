package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/web-crawler/internal/model"
)

func newTestDownloader(t *testing.T, handler http.Handler) (*Downloader, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client := NewHTTPClient(5*time.Second, 5, "TestBot/1.0")
	dns := NewDNSCache(time.Hour)
	robots := NewRobotsCache(client, time.Hour, "TestBot/1.0")
	dl := New(client, dns, robots, 10*1024*1024)
	return dl, server
}

func TestDownloader_Success(t *testing.T) {
	body := `<html><head><title>Test</title></head><body><a href="/page2">link</a></body></html>`
	dl, server := newTestDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(body))
	}))

	ctx := context.Background()
	page, err := dl.Download(ctx, makeURL(server.URL+"/"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if page.StatusCode != 200 {
		t.Errorf("status = %d; want 200", page.StatusCode)
	}
	if string(page.Body) != body {
		t.Errorf("body mismatch")
	}
}

func TestDownloader_RobotsDisallowed(t *testing.T) {
	dl, server := newTestDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("User-agent: *\nDisallow: /private/\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("<html></html>"))
	}))

	ctx := context.Background()
	_, err := dl.Download(ctx, makeURL(server.URL+"/private/secret"))
	if err == nil {
		t.Fatal("expected disallowed error")
	}
	if !strings.Contains(err.Error(), "disallowed") {
		t.Errorf("wrong error: %v", err)
	}
}

func TestDownloader_5xxRetries(t *testing.T) {
	attempts := 0
	dl, server := newTestDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		attempts++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	dl.maxRetries = 3

	ctx := context.Background()
	_, err := dl.Download(ctx, makeURL(server.URL+"/"))
	if err == nil {
		t.Fatal("expected error after max retries")
	}
	// Should have tried 3 times
	if attempts < 2 {
		t.Errorf("expected at least 2 attempts, got %d", attempts)
	}
}

func TestDownloader_404PermanentNoRetry(t *testing.T) {
	attempts := 0
	dl, server := newTestDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		attempts++
		w.WriteHeader(http.StatusNotFound)
	}))

	ctx := context.Background()
	_, err := dl.Download(ctx, makeURL(server.URL+"/missing"))
	if err == nil {
		t.Fatal("expected error")
	}
	if attempts != 1 {
		t.Errorf("4xx should not retry: got %d attempts, want 1", attempts)
	}
}

func TestDownloader_NonHTMLDropped(t *testing.T) {
	dl, server := newTestDownloader(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("%PDF-1.4"))
	}))

	ctx := context.Background()
	_, err := dl.Download(ctx, makeURL(server.URL+"/doc.pdf"))
	if !strings.Contains(err.Error(), "not an HTML") {
		t.Errorf("expected not-html error, got: %v", err)
	}
}

// makeURL is a helper to build a model.URL from a raw URL string.
func makeURL(raw string) model.URL {
	u, _ := parseURLHelper(raw)
	return u
}

func parseURLHelper(raw string) (model.URL, error) {
	// minimal URL construction for tests
	parts := strings.SplitN(raw, "://", 2)
	host := ""
	if len(parts) == 2 {
		hostPath := strings.SplitN(parts[1], "/", 2)
		host = hostPath[0]
	}
	return model.URL{Raw: raw, Normalized: raw, Host: host}, nil
}
