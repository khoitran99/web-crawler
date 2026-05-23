package extractor

import (
	"context"
	"net/url"

	"github.com/web-crawler/internal/model"
)

// LinkExtractor implements model.Handler.
// It resolves raw href values from ParsedPage.Links into absolute URLs.
type LinkExtractor struct{}

// NewLinkExtractor creates a LinkExtractor.
func NewLinkExtractor() *LinkExtractor { return &LinkExtractor{} }

// Handle resolves all links in pp relative to the page URL and deduplicates them.
func (le *LinkExtractor) Handle(_ context.Context, pp *model.ParsedPage) ([]string, error) {
	base, err := url.Parse(pp.URL.Normalized)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(pp.Links))
	var result []string

	for _, raw := range pp.Links {
		ref, err := url.Parse(raw)
		if err != nil {
			continue
		}
		absolute := base.ResolveReference(ref).String()
		if _, dup := seen[absolute]; dup {
			continue
		}
		seen[absolute] = struct{}{}
		result = append(result, absolute)
	}
	return result, nil
}
