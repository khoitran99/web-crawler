// Package normalizer provides URL canonicalisation before deduplication.
package normalizer

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

// Normalize canonicalises rawURL:
//   - lowercases scheme and host
//   - removes default ports (:80 for http, :443 for https)
//   - resolves ../ path segments
//   - strips URL fragment (#anchor)
//   - preserves query string as-is
//
// Returns an error for non-http(s) schemes or unparseable URLs.
func Normalize(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("parse url %q: %w", rawURL, err)
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("unsupported scheme %q in %q", u.Scheme, rawURL)
	}
	u.Scheme = scheme

	host := strings.ToLower(u.Host)
	// Strip default ports
	if scheme == "http" && strings.HasSuffix(host, ":80") {
		host = strings.TrimSuffix(host, ":80")
	}
	if scheme == "https" && strings.HasSuffix(host, ":443") {
		host = strings.TrimSuffix(host, ":443")
	}
	u.Host = host

	// Resolve ../ and ./ segments
	if u.Path != "" {
		u.Path = path.Clean(u.Path)
		// path.Clean strips trailing slashes; restore for root
		if u.Path == "." {
			u.Path = "/"
		}
	}

	// Strip fragment
	u.Fragment = ""
	u.RawFragment = ""

	return u.String(), nil
}
