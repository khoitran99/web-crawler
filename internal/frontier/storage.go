package frontier

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/web-crawler/internal/model"
)

// FrontierStorage provides hybrid memory+disk persistence for the frontier.
// URLs are buffered in memory (ring buffer) and appended to an on-disk log.
type FrontierStorage struct {
	mu            sync.Mutex
	buffer        []model.URL
	bufferSize    int
	logPath       string
	flushInterval time.Duration
	stopCh        chan struct{}
	doneCh        chan struct{} // closed by flushLoop after final flush
	closeOnce     sync.Once
	logFile       *os.File
	writer        *bufio.Writer
}

// NewFrontierStorage opens (or creates) the frontier log file and starts the flush goroutine.
func NewFrontierStorage(logPath string, bufferSize int, flushInterval time.Duration) (*FrontierStorage, error) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, fmt.Errorf("create frontier log dir: %w", err)
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open frontier log: %w", err)
	}
	fs := &FrontierStorage{
		buffer:        make([]model.URL, 0, bufferSize),
		bufferSize:    bufferSize,
		logPath:       logPath,
		flushInterval: flushInterval,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
		logFile:       f,
		writer:        bufio.NewWriterSize(f, 64*1024),
	}
	go fs.flushLoop()
	return fs, nil
}

// Append adds a URL to the in-memory buffer and flushes to disk when full.
func (fs *FrontierStorage) Append(u model.URL) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	fs.buffer = append(fs.buffer, u)
	if len(fs.buffer) >= fs.bufferSize {
		return fs.flush()
	}
	return nil
}

// flush writes the in-memory buffer to disk.
// Must be called with fs.mu held.
func (fs *FrontierStorage) flush() error {
	for _, u := range fs.buffer {
		line, err := json.Marshal(u)
		if err != nil {
			continue
		}
		_, _ = fs.writer.Write(line)
		_ = fs.writer.WriteByte('\n')
	}
	if err := fs.writer.Flush(); err != nil {
		return fmt.Errorf("flush frontier log: %w", err)
	}
	fs.buffer = fs.buffer[:0]
	return nil
}

func (fs *FrontierStorage) flushLoop() {
	interval := fs.flushInterval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			fs.mu.Lock()
			_ = fs.flush()
			fs.mu.Unlock()
		case <-fs.stopCh:
			fs.mu.Lock()
			_ = fs.flush()
			fs.mu.Unlock()
			close(fs.doneCh) // signal Close() that the final flush is done
			return
		}
	}
}

// Replay reads all URLs from the log file, calling fn for each.
// URLs already seen (according to urlSeen) are skipped.
func (fs *FrontierStorage) Replay(ctx context.Context, urlSeen func(ctx context.Context, norm string) (bool, error), fn func(model.URL)) error {
	f, err := os.Open(fs.logPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var u model.URL
		if err := json.Unmarshal(scanner.Bytes(), &u); err != nil {
			continue
		}
		seen, err := urlSeen(ctx, u.Normalized)
		if err != nil || seen {
			continue
		}
		fn(u)
	}
	return scanner.Err()
}

// Close flushes remaining buffer and closes the log file.
// Safe to call multiple times; subsequent calls are no-ops.
func (fs *FrontierStorage) Close() error {
	var err error
	fs.closeOnce.Do(func() {
		close(fs.stopCh)      // signal flushLoop to do its final flush
		<-fs.doneCh           // wait until flushLoop has finished writing
		err = fs.logFile.Close()
	})
	return err
}
