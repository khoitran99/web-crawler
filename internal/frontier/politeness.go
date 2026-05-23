package frontier

import (
	"sync"
	"time"

	"github.com/web-crawler/internal/model"
)

// MappingTable maps hostnames to dedicated back-queue indices.
type MappingTable struct {
	mu    sync.RWMutex
	table map[string]int
	n     int // total number of back queues
	loads []int
}

// NewMappingTable creates a MappingTable for n back queues.
func NewMappingTable(n int) *MappingTable {
	return &MappingTable{
		table: make(map[string]int),
		n:     n,
		loads: make([]int, n),
	}
}

// QueueFor returns (or assigns) the back-queue index for a hostname.
// New hosts are assigned to the least-loaded queue.
func (m *MappingTable) QueueFor(host string) int {
	m.mu.RLock()
	idx, ok := m.table[host]
	m.mu.RUnlock()
	if ok {
		return idx
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	// Double-check after acquiring write lock
	if idx, ok = m.table[host]; ok {
		return idx
	}
	// Find least-loaded queue
	min, minIdx := m.loads[0], 0
	for i := 1; i < m.n; i++ {
		if m.loads[i] < min {
			min, minIdx = m.loads[i], i
		}
	}
	m.table[host] = minIdx
	m.loads[minIdx]++
	return minIdx
}

// BackQueueRouter routes each URL to its host's dedicated back queue.
type BackQueueRouter struct {
	queues  []chan model.URL
	mapping *MappingTable
}

// NewBackQueueRouter creates a router with n back queues (each buffered at bufSize).
func NewBackQueueRouter(n, bufSize int) *BackQueueRouter {
	queues := make([]chan model.URL, n)
	for i := range queues {
		queues[i] = make(chan model.URL, bufSize)
	}
	return &BackQueueRouter{
		queues:  queues,
		mapping: NewMappingTable(n),
	}
}

// Route enqueues u into the back queue for u.Host.
func (r *BackQueueRouter) Route(u model.URL) {
	idx := r.mapping.QueueFor(u.Host)
	select {
	case r.queues[idx] <- u:
	default:
		// Back queue full; drop to avoid blocking.
	}
}

// Queues returns the slice of back-queue channels (read by workers).
func (r *BackQueueRouter) Queues() []chan model.URL { return r.queues }

// workerState tracks the last-dequeue time for politeness enforcement.
type workerState struct {
	lastDequeue time.Time
}

// BackQueueSelector assigns one worker per back queue and enforces
// politeness_delay between consecutive requests to the same host.
type BackQueueSelector struct {
	queues          []chan model.URL
	politenessDelay time.Duration
	states          []workerState
}

// NewBackQueueSelector creates a selector that wraps the given queues.
func NewBackQueueSelector(queues []chan model.URL, politenessDelay time.Duration) *BackQueueSelector {
	return &BackQueueSelector{
		queues:          queues,
		politenessDelay: politenessDelay,
		states:          make([]workerState, len(queues)),
	}
}

// Dequeue blocks until a URL is available from queue[workerID],
// then sleeps the remaining politeness_delay before returning.
// Each worker must call Dequeue with its own stable workerID.
func (s *BackQueueSelector) Dequeue(workerID int) (model.URL, bool) {
	if workerID < 0 || workerID >= len(s.queues) {
		return model.URL{}, false
	}

	u, ok := <-s.queues[workerID]
	if !ok {
		return model.URL{}, false
	}

	// Enforce politeness delay
	elapsed := time.Since(s.states[workerID].lastDequeue)
	if elapsed < s.politenessDelay {
		time.Sleep(s.politenessDelay - elapsed)
	}
	s.states[workerID].lastDequeue = time.Now()
	return u, true
}

// TryDequeue is a non-blocking variant; returns false immediately if empty.
func (s *BackQueueSelector) TryDequeue(workerID int) (model.URL, bool) {
	if workerID < 0 || workerID >= len(s.queues) {
		return model.URL{}, false
	}
	select {
	case u := <-s.queues[workerID]:
		return u, true
	default:
		return model.URL{}, false
	}
}
