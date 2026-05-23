// Package storage provides ContentStore implementations.
package storage

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/web-crawler/internal/dedup"
	"github.com/web-crawler/internal/model"
)

// LocalStore persists raw HTML to the local filesystem as gzip-compressed files.
// Files are sharded by the first two bytes of the content hash to avoid
// large flat directories.
//
// Layout: {htmlPath}/{hash[0:2]}/{hash[2:4]}/{hash}.html.gz
type LocalStore struct {
	htmlPath string
	cache    *lru.Cache[string, []byte]
}

// NewLocalStore creates a LocalStore that writes to htmlPath
// and keeps an LRU cache of lruSize recent reads in memory.
func NewLocalStore(htmlPath string, lruSize int) (*LocalStore, error) {
	if err := os.MkdirAll(htmlPath, 0o755); err != nil {
		return nil, fmt.Errorf("create html dir: %w", err)
	}
	c, err := lru.New[string, []byte](lruSize)
	if err != nil {
		return nil, err
	}
	return &LocalStore{htmlPath: htmlPath, cache: c}, nil
}

// path returns the storage path for a given content hash.
func (s *LocalStore) path(hash string) string {
	return filepath.Join(s.htmlPath, hash[:2], hash[2:4], hash+".html.gz")
}

// Store compresses and atomically writes page.Body to disk, keyed by content hash.
func (s *LocalStore) Store(_ context.Context, p *model.Page) error {
	hash := dedup.Hash(p.Body)
	dst := s.path(hash)

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}

	// Write to a .tmp file then rename — atomic on POSIX filesystems.
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("create tmp: %w", err)
	}

	gz := gzip.NewWriter(f)
	if _, err := gz.Write(p.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("gzip write: %w", err)
	}
	if err := gz.Close(); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("gzip close: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("file close: %w", err)
	}

	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("rename: %w", err)
	}

	s.cache.Add(hash, p.Body)
	return nil
}

// Exists returns true if a file for the given content hash exists on disk.
func (s *LocalStore) Exists(_ context.Context, hash string) (bool, error) {
	if s.cache.Contains(hash) {
		return true, nil
	}
	_, err := os.Stat(s.path(hash))
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// Get returns the decompressed body for the given content hash.
func (s *LocalStore) Get(_ context.Context, hash string) ([]byte, error) {
	if data, ok := s.cache.Get(hash); ok {
		return data, nil
	}
	f, err := os.Open(s.path(hash))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()

	data, err := io.ReadAll(gz)
	if err != nil {
		return nil, err
	}
	s.cache.Add(hash, data)
	return data, nil
}
