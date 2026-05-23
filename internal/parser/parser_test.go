package parser

import (
	"context"
	"testing"

	"github.com/web-crawler/internal/model"
)

func makePage(body string) *model.Page {
	return &model.Page{
		URL:  model.URL{Normalized: "https://example.com/"},
		Body: []byte(body),
	}
}

func TestParser_ValidHTML(t *testing.T) {
	p := New()
	html := `<html>
		<head><title>Test Page</title></head>
		<body>
			<a href="/page2">link one</a>
			<a href="https://other.com/page">external link</a>
			<a href="#section">fragment only</a>
			<a href="javascript:void(0)">js link</a>
			Some body text here.
		</body>
	</html>`

	pp, err := p.Parse(context.Background(), makePage(html))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if pp.Title != "Test Page" {
		t.Errorf("title = %q; want %q", pp.Title, "Test Page")
	}
	// Should have 2 valid links (fragment-only and javascript: skipped)
	if len(pp.Links) != 2 {
		t.Errorf("links = %v (len=%d); want 2 links", pp.Links, len(pp.Links))
	}
}

func TestParser_MalformedHTMLNoPanic(t *testing.T) {
	p := New()
	malformed := `<html><head><title>Broken</head><body><a href="/ok">link</a></body`
	// Must not panic
	pp, _ := p.Parse(context.Background(), makePage(malformed))
	if pp == nil {
		t.Fatal("expected non-nil result even for malformed HTML")
	}
}

func TestParser_EmptyBody(t *testing.T) {
	p := New()
	pp, err := p.Parse(context.Background(), makePage(""))
	if err != nil {
		t.Fatalf("empty body should not error: %v", err)
	}
	if pp.Title != "" {
		t.Errorf("expected empty title, got %q", pp.Title)
	}
	if len(pp.Links) != 0 {
		t.Errorf("expected no links, got %v", pp.Links)
	}
}

func TestParser_SkipsFragmentAndJSLinks(t *testing.T) {
	p := New()
	html := `<html><body>
		<a href="#anchor">fragment</a>
		<a href="javascript:void(0)">js</a>
		<a href="mailto:user@example.com">mail</a>
		<a href="/real-page">valid</a>
	</body></html>`

	pp, _ := p.Parse(context.Background(), makePage(html))
	if len(pp.Links) != 1 || pp.Links[0] != "/real-page" {
		t.Errorf("links = %v; want [/real-page]", pp.Links)
	}
}
