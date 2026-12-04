package artifact

import (
	"fmt"
	"sync"

	"vela/conductor/internal/config"
)

// Shared by a Manager's current and historical Astrum/S3 clients. Fail-fast
// admission avoids an unbounded queue; disk bytes are reserved before any write.
type s3InputBudget struct {
	mu          sync.Mutex
	active      int
	used        int64
	concurrency int
	disk        int64
}

func newS3InputBudget(cfg config.ComponentInputS3Config) (*s3InputBudget, error) {
	if cfg.MaxConcurrent < 0 || cfg.TempMaxBytes < 0 {
		return nil, fmt.Errorf("S3 input resource limits cannot be negative")
	}
	concurrent := cfg.MaxConcurrent
	if concurrent == 0 {
		concurrent = 4
	}
	disk := cfg.TempMaxBytes
	if disk == 0 {
		disk = 16 << 30
	}
	return &s3InputBudget{concurrency: concurrent, disk: disk}, nil
}
func (b *s3InputBudget) acquire(bytes int64) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if bytes < 0 || b.active >= b.concurrency || bytes > b.disk-b.used {
		return nil, fmt.Errorf("S3 input resource budget exhausted")
	}
	b.active++
	b.used += bytes
	var once sync.Once
	return func() { once.Do(func() { b.mu.Lock(); b.active--; b.used -= bytes; b.mu.Unlock() }) }, nil
}
func (s *Store) attachInputBudget(b *s3InputBudget) {
	s.inputBudget = b
	if s.componentInput != nil {
		s.componentInput.inputBudget = b
	}
}
