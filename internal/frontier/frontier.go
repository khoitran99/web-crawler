package frontier

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/web-crawler/internal/model"
)

// ErrFrontierClosed is returned when Dequeue is called on a closed frontier.
var ErrFrontierClosed = errors.New("frontier: closed")

// Frontier implements model.Frontier wiring the priority and politeness layers.
// Enqueue → Prioritizer → BackQueueRouter → worker Dequeue.
type Frontier struct {
	prioritizer *Prioritizer
	fqSelector  *FrontQueueSelector
	bqRouter    *BackQueueRouter
	bqSelector  *BackQueueSelector
	storage     *FrontierStorage

	// transfer goroutine moves URLs from front queues to back queues
	stopCh    chan struct{}
	closeOnce sync.Once
	mu        sync.Mutex
	closed    bool
	workers   int
}

// Config holds all frontier tuning parameters.
type Config struct {
	NumPriorityQueues int
	NumBackQueues     int
	BufferSize        int
	FlushInterval     time.Duration
	LogPath           string
	PolitenessDelay   time.Duration
	Workers           int
}

// New constructs a Frontier, optionally replaying a persisted log.
func New(config Config, urlSeenFn func(ctx context.Context, norm string) (bool, error)) (*Frontier, error) {
	prio := NewPrioritizer(config.NumPriorityQueues, config.BufferSize, nil)
	fqs := NewFrontQueueSelector(prio.queues)
	bqr := NewBackQueueRouter(config.NumBackQueues, config.BufferSize)
	bqs := NewBackQueueSelector(bqr.Queues(), config.PolitenessDelay)

	stor, err := NewFrontierStorage(config.LogPath, config.BufferSize, config.FlushInterval)
	if err != nil {
		return nil, err
	}

	f := &Frontier{
		prioritizer: prio,
		fqSelector:  fqs,
		bqRouter:    bqr,
		bqSelector:  bqs,
		storage:     stor,
		stopCh:      make(chan struct{}),
		workers:     config.NumBackQueues,
	}

	// Replay persisted URLs
	if urlSeenFn != nil {
		_ = stor.Replay(context.Background(), urlSeenFn, func(u model.URL) {
			prio.Push(u)
		})
	}

	// Start the transfer goroutine: moves URLs from front queues → back queues
	go f.transferLoop()

	return f, nil
}

// transferLoop continuously moves URLs from the front priority queues into back queues.
func (f *Frontier) transferLoop() {
	for {
		select {
		case <-f.stopCh:
			return
		default:
		}

		u, ok := f.fqSelector.Pick()
		if !ok {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		f.bqRouter.Route(u)
	}
}

// Enqueue adds a URL to the priority layer and appends it to the disk log.
func (f *Frontier) Enqueue(_ context.Context, u model.URL) error {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return ErrFrontierClosed
	}
	f.mu.Unlock()

	f.prioritizer.Push(u)
	return f.storage.Append(u)
}

// Dequeue blocks until a URL is available from the worker's back queue.
// workerID must be stable for the lifetime of the worker goroutine.
func (f *Frontier) Dequeue(ctx context.Context) (model.URL, error) {
	for {
		select {
		case <-ctx.Done():
			return model.URL{}, ctx.Err()
		default:
		}

		f.mu.Lock()
		closed := f.closed
		f.mu.Unlock()
		if closed {
			return model.URL{}, ErrFrontierClosed
		}

		// Try all back queues in a round-robin scan
		for i := 0; i < len(f.bqRouter.queues); i++ {
			if u, ok := f.bqSelector.TryDequeue(i); ok {
				return u, nil
			}
		}
		// Nothing available yet — brief sleep to avoid busy-loop
		select {
		case <-ctx.Done():
			return model.URL{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Len returns the total number of URLs buffered across all queues.
func (f *Frontier) Len() int {
	total := f.fqSelector.Len()
	for _, q := range f.bqRouter.queues {
		total += len(q)
	}
	return total
}

// Close flushes and shuts down all goroutines.
// Safe to call multiple times; subsequent calls are no-ops.
func (f *Frontier) Close() error {
	var err error
	f.closeOnce.Do(func() {
		f.mu.Lock()
		f.closed = true
		f.mu.Unlock()
		close(f.stopCh)
		err = f.storage.Close()
	})
	return err
}
