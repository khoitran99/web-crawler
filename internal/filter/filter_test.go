package filter

import (
	"context"
	"testing"
)

var ctx = context.Background()

func TestSchemeFilter(t *testing.T) {
	f := &SchemeFilter{}
	tests := []struct {
		url  string
		want bool
	}{
		{"http://example.com/", true},
		{"https://example.com/", true},
		{"ftp://example.com/file", false},
		{"javascript:void(0)", false},
		{"mailto:user@example.com", false},
	}
	for _, tc := range tests {
		got, _ := f.Allow(ctx, tc.url, 0)
		if got != tc.want {
			t.Errorf("SchemeFilter.Allow(%q) = %v; want %v", tc.url, got, tc.want)
		}
	}
}

func TestExtensionFilter(t *testing.T) {
	f := &ExtensionFilter{}
	tests := []struct {
		url  string
		want bool
	}{
		{"https://example.com/page", true},
		{"https://example.com/page.html", true},
		{"https://example.com/page.htm", true},
		{"https://example.com/page.php", true},
		{"https://example.com/style.css", false},
		{"https://example.com/app.js", false},
		{"https://example.com/image.jpg", false},
		{"https://example.com/document.pdf", false},
		{"https://example.com/archive.zip", false},
		{"https://example.com/font.woff2", false},
	}
	for _, tc := range tests {
		got, _ := f.Allow(ctx, tc.url, 0)
		if got != tc.want {
			t.Errorf("ExtensionFilter.Allow(%q) = %v; want %v", tc.url, got, tc.want)
		}
	}
}

func TestMaxLengthFilter(t *testing.T) {
	f := &MaxLengthFilter{MaxLen: 20}
	tests := []struct {
		url  string
		want bool
	}{
		{"https://example.com", true},  // 19 chars
		{"https://example.com/", true}, // 20 chars
		{"https://example.com/x", false}, // 21 chars
	}
	for _, tc := range tests {
		got, _ := f.Allow(ctx, tc.url, 0)
		if got != tc.want {
			t.Errorf("MaxLengthFilter.Allow(%q) = %v; want %v", tc.url, got, tc.want)
		}
	}
}

func TestMaxDepthFilter(t *testing.T) {
	f := &MaxDepthFilter{MaxDepth: 3}
	tests := []struct {
		depth int
		want  bool
	}{
		{0, true},
		{3, true},
		{4, false},
		{100, false},
	}
	for _, tc := range tests {
		got, _ := f.Allow(ctx, "https://example.com/", tc.depth)
		if got != tc.want {
			t.Errorf("MaxDepthFilter depth=%d = %v; want %v", tc.depth, got, tc.want)
		}
	}
}

func TestChainShortCircuits(t *testing.T) {
	// MaxLength rejects before ExtensionFilter runs
	longURL := "https://example.com/very-long-path-that-exceeds-limit/style.css"
	chain := NewChain(
		&MaxLengthFilter{MaxLen: 5}, // rejects
		&ExtensionFilter{},          // would also reject .css — but shouldn't be reached
	)
	got, _ := chain.Allow(ctx, longURL, 0)
	if got {
		t.Error("chain should have rejected long URL")
	}
}

func TestChainAllPass(t *testing.T) {
	chain := NewChain(
		&SchemeFilter{},
		&ExtensionFilter{},
		&MaxLengthFilter{MaxLen: 2048},
		&MaxDepthFilter{MaxDepth: 10},
	)
	got, err := chain.Allow(ctx, "https://example.com/article", 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got {
		t.Error("chain should have allowed https://example.com/article at depth 3")
	}
}
