package crawler

import (
	"context"
	"sync"
)

// Controller allows external callers (the API) to pause/resume/stop the crawler.
type Controller struct {
	mu      sync.Mutex
	state   string // "running" | "paused" | "stopped"
	cancel  context.CancelFunc
	crawler *Crawler
	rootCtx context.Context // long-lived root context, NOT an HTTP request context
}

// NewController creates a Controller wrapping the given Crawler.
// rootCtx must be the application-level context (e.g. from signal.NotifyContext),
// NOT a per-request context — workers must survive after an API call returns.
func NewController(c *Crawler, rootCtx context.Context, cancel context.CancelFunc) *Controller {
	return &Controller{crawler: c, state: "running", rootCtx: rootCtx, cancel: cancel}
}

// Pause cancels the worker context so workers finish their current page and stop.
func (c *Controller) Pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == "running" {
		c.cancel()
		c.state = "paused"
	}
}

// Resume starts workers again. It derives the new worker context from the stored
// rootCtx, NOT from the API request context, so workers are not cancelled when
// the HTTP response is sent.
func (c *Controller) Resume(_ context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == "paused" {
		workerCtx, cancel := context.WithCancel(c.rootCtx)
		c.cancel = cancel
		c.state = "running"
		go func() {
			if err := c.crawler.Run(workerCtx); err != nil {
				// Log errors from resumed workers.
				_ = err
			}
		}()
	}
}

// Stop permanently halts the crawler.
func (c *Controller) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != "stopped" {
		c.cancel()
		c.state = "stopped"
	}
}

// State returns the current state string.
func (c *Controller) State() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}
