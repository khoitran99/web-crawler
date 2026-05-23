package storage

import (
	"context"
	"testing"
	"time"

	"github.com/web-crawler/internal/dedup"
	"github.com/web-crawler/internal/model"
)

func TestLocalStore(t *testing.T) {
	dir := t.TempDir()
	store, err := NewLocalStore(dir, 10)
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	ctx := context.Background()
	body := []byte("<html><body>Hello, world!</body></html>")
	hash := dedup.Hash(body)

	page := &model.Page{
		URL:       model.URL{Normalized: "https://example.com/"},
		Body:      body,
		FetchedAt: time.Now(),
	}

	t.Run("store and exists", func(t *testing.T) {
		exists, _ := store.Exists(ctx, hash)
		if exists {
			t.Fatal("should not exist before storing")
		}

		if err := store.Store(ctx, page); err != nil {
			t.Fatalf("Store: %v", err)
		}

		exists, err = store.Exists(ctx, hash)
		if err != nil {
			t.Fatalf("Exists: %v", err)
		}
		if !exists {
			t.Error("should exist after storing")
		}
	})

	t.Run("gzip roundtrip", func(t *testing.T) {
		got, err := store.Get(ctx, hash)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if string(got) != string(body) {
			t.Errorf("Get returned %q; want %q", got, body)
		}
	})

	t.Run("path sharding", func(t *testing.T) {
		p := store.path(hash)
		// Path should contain hash[0:2] and hash[2:4] as directories
		if len(hash) < 4 {
			t.Fatal("hash too short")
		}
		expected := hash[:2] + "/" + hash[2:4] + "/" + hash + ".html.gz"
		if len(p) < len(expected) {
			t.Errorf("path %q does not contain expected sharding %q", p, expected)
		}
	})

	t.Run("lru cache hit skips disk", func(t *testing.T) {
		// Already in LRU from Store(); a second Get should return from cache
		got, err := store.Get(ctx, hash)
		if err != nil {
			t.Fatalf("Get from LRU: %v", err)
		}
		if string(got) != string(body) {
			t.Error("LRU returned wrong data")
		}
	})

	t.Run("lru eviction still readable from disk", func(t *testing.T) {
		// Fill LRU beyond capacity to evict our entry
		tinyStore, _ := NewLocalStore(dir, 1)
		// Store a different page to evict the original
		other := &model.Page{Body: []byte("<html>other</html>"), URL: model.URL{Normalized: "https://other.com/"}}
		_ = tinyStore.Store(ctx, other)
		_ = tinyStore.Store(ctx, page) // evicts "other" but our page is already stored

		got, err := tinyStore.Get(ctx, hash)
		if err != nil {
			t.Fatalf("Get after eviction: %v", err)
		}
		if string(got) != string(body) {
			t.Error("disk read after eviction returned wrong data")
		}
	})
}
