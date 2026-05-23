package downloader

import (
	"errors"
	"net/http"
	"time"
)

// ErrTooManyRedirects is returned when a URL exceeds the configured redirect limit.
var ErrTooManyRedirects = errors.New("downloader: too many redirects")

// NewHTTPClient creates an http.Client with:
//   - hard timeout (pageTimeout)
//   - redirect limit (maxRedirects)
//   - custom User-Agent injected by a RoundTripper wrapper
func NewHTTPClient(pageTimeout time.Duration, maxRedirects int, userAgent string) *http.Client {
	return &http.Client{
		Timeout: pageTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return ErrTooManyRedirects
			}
			return nil
		},
		Transport: &userAgentTransport{
			inner:     http.DefaultTransport,
			userAgent: userAgent,
		},
	}
}

// userAgentTransport injects the User-Agent header on every request.
type userAgentTransport struct {
	inner     http.RoundTripper
	userAgent string
}

func (t *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Clone to avoid mutating the original request
	r := req.Clone(req.Context())
	r.Header.Set("User-Agent", t.userAgent)
	return t.inner.RoundTrip(r)
}
