// Package frontier implements the two-layer URL Frontier.
package frontier

import (
	"math/rand"

	"github.com/web-crawler/internal/model"
)

// Scorer computes a priority score (1–5) for a URL.
// Higher is better.
type Scorer interface {
	Score(u model.URL) int
}

// DepthScorer is the default mock scorer:
// priority = max(1, 5 - depth).
type DepthScorer struct{}

func (DepthScorer) Score(u model.URL) int {
	p := 5 - u.Depth
	if p < 1 {
		return 1
	}
	return p
}

// Prioritizer routes incoming URLs into n priority queues.
type Prioritizer struct {
	queues []chan model.URL
	scorer Scorer
	n      int
}

// NewPrioritizer creates a Prioritizer with n queues (each buffered at bufSize).
func NewPrioritizer(n, bufSize int, scorer Scorer) *Prioritizer {
	if scorer == nil {
		scorer = DepthScorer{}
	}
	queues := make([]chan model.URL, n)
	for i := range queues {
		queues[i] = make(chan model.URL, bufSize)
	}
	return &Prioritizer{queues: queues, scorer: scorer, n: n}
}

// Push scores the URL and sends it to the appropriate priority queue.
// Queue 0 = priority 1 (lowest), queue n-1 = priority n (highest).
func (p *Prioritizer) Push(u model.URL) {
	score := p.scorer.Score(u)
	idx := score - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= p.n {
		idx = p.n - 1
	}
	u.Priority = score
	// Non-blocking: drop URL if the priority queue is full rather than blocking.
	select {
	case p.queues[idx] <- u:
	default:
	}
}

// FrontQueueSelector picks a URL from one of the priority queues using
// biased-random selection: queue i has weight (i+1) so higher queues
// are picked more often.
type FrontQueueSelector struct {
	queues []chan model.URL
}

// NewFrontQueueSelector wraps the queues from a Prioritizer.
func NewFrontQueueSelector(queues []chan model.URL) *FrontQueueSelector {
	return &FrontQueueSelector{queues: queues}
}

// Pick returns the next URL from the priority queues, or false if all are empty.
func (s *FrontQueueSelector) Pick() (model.URL, bool) {
	n := len(s.queues)
	// Build weighted slice: queue i appears (i+1) times
	totalWeight := n * (n + 1) / 2
	r := rand.Intn(totalWeight)
	cumulative := 0
	for i := n - 1; i >= 0; i-- { // iterate high → low
		cumulative += i + 1
		if r < cumulative {
			select {
			case u := <-s.queues[i]:
				return u, true
			default:
				// This queue is empty; fall through to try others
			}
		}
	}
	// Fallback: scan all queues from high to low
	for i := n - 1; i >= 0; i-- {
		select {
		case u := <-s.queues[i]:
			return u, true
		default:
		}
	}
	var zero model.URL
	return zero, false
}

// Len returns the total number of URLs buffered across all priority queues.
func (s *FrontQueueSelector) Len() int {
	total := 0
	for _, q := range s.queues {
		total += len(q)
	}
	return total
}
