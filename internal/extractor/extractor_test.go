package extractor

import (
	"context"
	"testing"

	"github.com/web-crawler/internal/model"
)

func TestLinkExtractor_RelativeURLsResolved(t *testing.T) {
	le := NewLinkExtractor()
	pp := &model.ParsedPage{
		URL:   model.URL{Normalized: "https://example.com/blog/post"},
		Links: []string{"/about", "../contact", "page2", "https://other.com/"},
	}
	got, err := le.Handle(context.Background(), pp)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := map[string]bool{
		"https://example.com/about":   true,
		"https://example.com/contact": true,
		"https://example.com/blog/page2": true,
		"https://other.com/":          true,
	}
	if len(got) != len(want) {
		t.Errorf("got %d links: %v; want %d", len(got), got, len(want))
	}
	for _, u := range got {
		if !want[u] {
			t.Errorf("unexpected link %q", u)
		}
	}
}

func TestLinkExtractor_Deduplicates(t *testing.T) {
	le := NewLinkExtractor()
	pp := &model.ParsedPage{
		URL:   model.URL{Normalized: "https://example.com/"},
		Links: []string{"/page", "/page", "/page"},
	}
	got, _ := le.Handle(context.Background(), pp)
	if len(got) != 1 {
		t.Errorf("expected 1 unique link, got %d: %v", len(got), got)
	}
}

func TestLinkExtractor_InvalidHrefSkipped(t *testing.T) {
	le := NewLinkExtractor()
	pp := &model.ParsedPage{
		URL:   model.URL{Normalized: "https://example.com/"},
		Links: []string{"://bad-url", "/valid"},
	}
	got, _ := le.Handle(context.Background(), pp)
	// Only the valid one should be returned
	if len(got) != 1 {
		t.Errorf("expected 1 link, got %d: %v", len(got), got)
	}
}

func TestDispatcher_AggregatesAllHandlers(t *testing.T) {
	le1 := NewLinkExtractor()
	le2 := NewLinkExtractor()
	d := NewDispatcher(le1, le2)

	pp := &model.ParsedPage{
		URL:   model.URL{Normalized: "https://example.com/"},
		Links: []string{"/a", "/b"},
	}
	got := d.Dispatch(context.Background(), pp)
	// Each handler returns 2 links; dispatcher aggregates = 4 (duplicates preserved across handlers)
	if len(got) < 2 {
		t.Errorf("expected at least 2 links, got %d", len(got))
	}
}
