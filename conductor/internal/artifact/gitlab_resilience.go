package artifact

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vela/conductor/internal/apperr"
)

var errGitLabCircuitOpen = errors.New("gitlab provider circuit is open")

func gitLabDependencyError(code string, message string, err error) *apperr.AppError {
	if errors.Is(err, errGitLabCircuitOpen) {
		return apperr.Dependency("GITLAB_CIRCUIT_OPEN", "GitLab provider circuit is open after repeated transient failures", err)
	}
	return apperr.Dependency(code, message, err)
}

type gitLabResilienceConfig struct {
	MaxConcurrent     int
	RequestsPerSecond int
	MaxAttempts       int
	FailureThreshold  int
	OpenDuration      time.Duration
	RetryBackoff      time.Duration
}

type gitLabResilienceSnapshot struct {
	CircuitState     string
	CircuitOpenUntil *time.Time
	InFlight         int64
	RequestsTotal    uint64
	FailuresTotal    uint64
	RetriesTotal     uint64
	RejectedTotal    uint64
}

type gitLabResilience struct {
	transport        http.RoundTripper
	semaphore        chan struct{}
	maxAttempts      int
	failureThreshold int
	openDuration     time.Duration
	retryBackoff     time.Duration
	rateInterval     time.Duration

	rateMu      sync.Mutex
	nextAllowed time.Time

	stateMu             sync.Mutex
	consecutiveFailures int
	openUntil           time.Time
	halfOpenProbe       bool

	inFlight      atomic.Int64
	requestsTotal atomic.Uint64
	failuresTotal atomic.Uint64
	retriesTotal  atomic.Uint64
	rejectedTotal atomic.Uint64
}

func newGitLabResilience(transport http.RoundTripper, cfg gitLabResilienceConfig) *gitLabResilience {
	if transport == nil {
		transport = http.DefaultTransport
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 8
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 1
	}
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 5
	}
	if cfg.OpenDuration <= 0 {
		cfg.OpenDuration = 30 * time.Second
	}
	if cfg.RetryBackoff <= 0 {
		cfg.RetryBackoff = 100 * time.Millisecond
	}
	resilience := &gitLabResilience{
		transport: transport, semaphore: make(chan struct{}, cfg.MaxConcurrent), maxAttempts: cfg.MaxAttempts,
		failureThreshold: cfg.FailureThreshold, openDuration: cfg.OpenDuration, retryBackoff: cfg.RetryBackoff,
	}
	if cfg.RequestsPerSecond > 0 {
		resilience.rateInterval = time.Second / time.Duration(cfg.RequestsPerSecond)
	}
	return resilience
}

func (r *gitLabResilience) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := r.acquire(request.Context()); err != nil {
		return nil, err
	}
	defer r.release()
	probe, err := r.beforeRequest(time.Now())
	if err != nil {
		r.rejectedTotal.Add(1)
		return nil, err
	}
	r.requestsTotal.Add(1)

	var response *http.Response
	var requestErr error
	for attempt := 1; attempt <= r.maxAttempts; attempt++ {
		if err := r.waitRate(request.Context()); err != nil {
			requestErr = err
			break
		}
		response, requestErr = r.transport.RoundTrip(request)
		if !gitLabRetryable(request, response, requestErr) || attempt == r.maxAttempts {
			break
		}
		r.retriesTotal.Add(1)
		delay := gitLabRetryDelay(response, r.retryBackoff, attempt)
		drainAndClose(response)
		response = nil
		if err := waitForRetry(request.Context(), delay); err != nil {
			requestErr = err
			break
		}
	}

	failed := requestErr != nil || response != nil && (response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500)
	if failed {
		r.failuresTotal.Add(1)
	}
	r.afterRequest(failed, probe, time.Now())
	return response, requestErr
}

func (r *gitLabResilience) acquire(ctx context.Context) error {
	select {
	case r.semaphore <- struct{}{}:
		r.inFlight.Add(1)
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *gitLabResilience) release() {
	<-r.semaphore
	r.inFlight.Add(-1)
}

func (r *gitLabResilience) waitRate(ctx context.Context) error {
	if r.rateInterval <= 0 {
		return nil
	}
	r.rateMu.Lock()
	now := time.Now()
	start := now
	if r.nextAllowed.After(start) {
		start = r.nextAllowed
	}
	r.nextAllowed = start.Add(r.rateInterval)
	r.rateMu.Unlock()
	if !start.After(now) {
		return nil
	}
	return waitForRetry(ctx, start.Sub(now))
}

func (r *gitLabResilience) beforeRequest(now time.Time) (bool, error) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if r.openUntil.IsZero() {
		return false, nil
	}
	if now.Before(r.openUntil) || r.halfOpenProbe {
		return false, errGitLabCircuitOpen
	}
	r.halfOpenProbe = true
	return true, nil
}

func (r *gitLabResilience) afterRequest(failed bool, probe bool, now time.Time) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if !failed {
		if probe || r.openUntil.IsZero() {
			r.consecutiveFailures = 0
			r.openUntil = time.Time{}
			r.halfOpenProbe = false
		}
		return
	}
	if !r.openUntil.IsZero() && !probe {
		return
	}
	r.consecutiveFailures++
	if probe || r.consecutiveFailures >= r.failureThreshold {
		r.openUntil = now.Add(r.openDuration)
		r.halfOpenProbe = false
	}
}

func (r *gitLabResilience) snapshot(now time.Time) gitLabResilienceSnapshot {
	r.stateMu.Lock()
	state := "closed"
	var openUntil *time.Time
	if !r.openUntil.IsZero() {
		value := r.openUntil.UTC()
		openUntil = &value
		if now.Before(r.openUntil) {
			state = "open"
		} else {
			state = "half_open"
		}
	}
	if r.halfOpenProbe {
		state = "half_open"
	}
	r.stateMu.Unlock()
	return gitLabResilienceSnapshot{
		CircuitState: state, CircuitOpenUntil: openUntil, InFlight: r.inFlight.Load(),
		RequestsTotal: r.requestsTotal.Load(), FailuresTotal: r.failuresTotal.Load(),
		RetriesTotal: r.retriesTotal.Load(), RejectedTotal: r.rejectedTotal.Load(),
	}
}

func gitLabRetryable(request *http.Request, response *http.Response, err error) bool {
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		return false
	}
	return err != nil || response != nil && (response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500)
}

func gitLabRetryDelay(response *http.Response, base time.Duration, attempt int) time.Duration {
	delay := base << (attempt - 1)
	if response == nil {
		return delay
	}
	raw := strings.TrimSpace(response.Header.Get("Retry-After"))
	if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
		retryAfter := time.Duration(seconds) * time.Second
		if retryAfter > delay {
			delay = retryAfter
		}
	} else if parsed, err := http.ParseTime(raw); err == nil {
		if retryAfter := time.Until(parsed); retryAfter > delay {
			delay = retryAfter
		}
	}
	if delay > 5*time.Second {
		return 5 * time.Second
	}
	return delay
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func drainAndClose(response *http.Response) {
	if response == nil || response.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	_ = response.Body.Close()
}

type gitLabCatalogCacheEntry struct {
	payload   []byte
	header    http.Header
	storedAt  time.Time
	expiresAt time.Time
}

type gitLabCatalogCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	maxSize int
	entries map[string]gitLabCatalogCacheEntry
	hits    atomic.Uint64
	misses  atomic.Uint64
}

func newGitLabCatalogCache(ttl time.Duration) *gitLabCatalogCache {
	return &gitLabCatalogCache{ttl: ttl, maxSize: 256, entries: map[string]gitLabCatalogCacheEntry{}}
}

func (c *gitLabCatalogCache) get(key string, now time.Time) ([]byte, http.Header, bool) {
	if c == nil || c.ttl <= 0 {
		return nil, nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || !now.Before(entry.expiresAt) {
		delete(c.entries, key)
		c.misses.Add(1)
		return nil, nil, false
	}
	c.hits.Add(1)
	return append([]byte(nil), entry.payload...), entry.header.Clone(), true
}

func (c *gitLabCatalogCache) set(key string, payload []byte, header http.Header, now time.Time) {
	if c == nil || c.ttl <= 0 {
		return
	}
	c.mu.Lock()
	for cacheKey, entry := range c.entries {
		if !now.Before(entry.expiresAt) {
			delete(c.entries, cacheKey)
		}
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxSize {
		oldestKey := ""
		var oldest time.Time
		for cacheKey, entry := range c.entries {
			if oldestKey == "" || entry.storedAt.Before(oldest) {
				oldestKey, oldest = cacheKey, entry.storedAt
			}
		}
		delete(c.entries, oldestKey)
	}
	c.entries[key] = gitLabCatalogCacheEntry{payload: append([]byte(nil), payload...), header: header.Clone(), storedAt: now, expiresAt: now.Add(c.ttl)}
	c.mu.Unlock()
}

func (c *gitLabCatalogCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}

func (c *gitLabCatalogCache) snapshot() (uint64, uint64) {
	if c == nil {
		return 0, 0
	}
	return c.hits.Load(), c.misses.Load()
}
