// Package extractor implements the Extension Module — pluggable post-parse handlers.
package extractor

import (
	"context"

	"github.com/web-crawler/internal/model"
)

// Dispatcher runs all registered handlers and aggregates their emitted URLs.
type Dispatcher struct {
	handlers []model.Handler
}

// NewDispatcher creates a Dispatcher with the given handlers.
func NewDispatcher(handlers ...model.Handler) *Dispatcher {
	return &Dispatcher{handlers: handlers}
}

// Dispatch calls every handler in sequence and returns the combined URL list.
func (d *Dispatcher) Dispatch(ctx context.Context, pp *model.ParsedPage) []string {
	var urls []string
	for _, h := range d.handlers {
		discovered, err := h.Handle(ctx, pp)
		if err != nil {
			continue
		}
		urls = append(urls, discovered...)
	}
	return urls
}
