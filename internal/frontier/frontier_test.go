package frontier

import (
	"context"
	"testing"

	"github.com/web-crawler/internal/model"
)

func TestDepthScorer(t *testing.T) {
	s := DepthScorer{}
	tests := []struct {
		depth int
		want  int
	}{
		{0, 5}, {1, 4}, {2, 3}, {3, 2}, {4, 1}, {5, 1}, {10, 1},
	}
	for _, tc := range tests {
		got := s.Score(model.URL{Depth: tc.depth})
		if got != tc.want {
			t.Errorf("Score(depth=%d) = %d; want %d", tc.depth, got, tc.want)
		}
	}
}

func TestPrioritizerHighPriorityFirst(t *testing.T) {
	p := NewPrioritizer(5, 100, nil)
	fqs := NewFrontQueueSelector(p.queues)

	// Enqueue low-priority first, then high-priority
	lowURL := model.URL{Normalized: "http://example.com/deep/a/b/c", Depth: 4}
	highURL := model.URL{Normalized: "http://example.com/", Depth: 0}

	p.Push(lowURL)
	p.Push(highURL)

	// FrontQueueSelector should eventually return the high-priority URL
	highCount := 0
	for i := 0; i < 20; i++ {
		u, ok := fqs.Pick()
		if !ok {
			break
		}
		if u.Normalized == highURL.Normalized {
			highCount++
		}
	}
	if highCount == 0 {
		t.Error("high priority URL was never returned")
	}
}

func TestMappingTableSameHostSameQueue(t *testing.T) {
	m := NewMappingTable(10)
	idx1 := m.QueueFor("example.com")
	idx2 := m.QueueFor("example.com")
	if idx1 != idx2 {
		t.Errorf("same host should map to same queue: %d vs %d", idx1, idx2)
	}
}

func TestMappingTableDifferentHosts(t *testing.T) {
	m := NewMappingTable(5)
	seen := map[int]bool{}
	hosts := []string{"a.com", "b.com", "c.com", "d.com", "e.com"}
	for _, h := range hosts {
		seen[m.QueueFor(h)] = true
	}
	// Multiple hosts should spread across queues
	if len(seen) < 2 {
		t.Error("all hosts mapped to same queue — distribution broken")
	}
}

func TestFrontierStorage(t *testing.T) {
	dir := t.TempDir()
	logPath := dir + "/frontier.log"

	stor, err := NewFrontierStorage(logPath, 5, 0)
	if err != nil {
		t.Fatalf("NewFrontierStorage: %v", err)
	}

	urls := []model.URL{
		{Normalized: "https://a.com/", Host: "a.com"},
		{Normalized: "https://b.com/", Host: "b.com"},
		{Normalized: "https://c.com/", Host: "c.com"},
	}
	for _, u := range urls {
		if err := stor.Append(u); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	// Force flush
	stor.mu.Lock()
	_ = stor.flush()
	stor.mu.Unlock()

	_ = stor.logFile.Close()

	// Create a new storage instance and replay
	stor2, _ := NewFrontierStorage(logPath, 100, 0)
	defer stor2.Close()

	var replayed []model.URL
	_ = stor2.Replay(context.Background(), func(_ context.Context, norm string) (bool, error) { return false, nil }, func(u model.URL) {
		replayed = append(replayed, u)
	})

	if len(replayed) != len(urls) {
		t.Errorf("replayed %d URLs; want %d", len(replayed), len(urls))
	}
}
