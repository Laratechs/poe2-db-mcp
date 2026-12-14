// Package fetch retrieves poe2db.tw pages politely: one request at a time,
// at most one per interval, with a disk cache and retries on server errors.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Default endpoints and limits.
const (
	DefaultBaseURL   = "https://poe2db.tw"
	DefaultCDNURL    = "https://cdn.poe2db.tw"
	DefaultUserAgent = "poe2-db-mcp/0.1 (+https://github.com/Laratechs/poe2-db-mcp; local MCP server, cached, rate-limited)"
	DefaultInterval  = time.Second
	DefaultPageTTL   = 6 * time.Hour
	maxBodyBytes     = 32 << 20
)

// Forever is a TTL for content whose URL changes when the content does,
// such as poe2db.tw's hashed CDN files.
const Forever time.Duration = -1

// ErrNotFound is returned when the site answers 404.
var ErrNotFound = errors.New("not found")

// StatusError reports an unexpected HTTP status.
type StatusError struct {
	URL  string
	Code int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("GET %s: HTTP %d", e.URL, e.Code)
}

// Is lets errors.Is(err, ErrNotFound) match a 404 StatusError.
func (e *StatusError) Is(target error) bool {
	return target == ErrNotFound && e.Code == http.StatusNotFound
}

// Response is a fetched body and when it was fetched from the site.
type Response struct {
	URL       string
	Body      []byte
	FetchedAt time.Time
	FromCache bool
}

// Client fetches URLs with rate limiting, caching and retries.
// The zero value is not usable; call New.
type Client struct {
	BaseURL    string // site root, e.g. https://poe2db.tw
	CDNURL     string // CDN root, e.g. https://cdn.poe2db.tw
	UserAgent  string
	HTTP       *http.Client
	Cache      *Cache // nil disables caching
	Interval   time.Duration
	MaxRetries int
	Backoff    time.Duration
	Logger     *slog.Logger
	Now        func() time.Time

	mu   sync.Mutex // serializes requests to the site
	last time.Time
}

// New returns a Client with production defaults and the given cache.
func New(cache *Cache) *Client {
	return &Client{
		BaseURL:    DefaultBaseURL,
		CDNURL:     DefaultCDNURL,
		UserAgent:  DefaultUserAgent,
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		Cache:      cache,
		Interval:   DefaultInterval,
		MaxRetries: 2,
		Backoff:    time.Second,
		Logger:     slog.New(slog.DiscardHandler),
		Now:        time.Now,
	}
}

// Page returns the page at /us/<slug> on the site, cached for ttl.
func (c *Client) Page(ctx context.Context, slug string, ttl time.Duration) (Response, error) {
	return c.Get(ctx, c.BaseURL+"/us/"+slug, ttl)
}

// Get returns the body at url, from the cache when a copy younger than ttl
// exists, otherwise from the network.
func (c *Client) Get(ctx context.Context, url string, ttl time.Duration) (Response, error) {
	if c.Cache != nil {
		if r, ok := c.Cache.Get(url, ttl, c.Now()); ok {
			c.Logger.Debug("cache hit", "url", url)
			return r, nil
		}
	}
	body, err := c.fetch(ctx, url)
	if err != nil {
		return Response{}, err
	}
	r := Response{URL: url, Body: body, FetchedAt: c.Now()}
	if c.Cache != nil {
		if err := c.Cache.Put(r); err != nil {
			c.Logger.Warn("cache write failed", "url", url, "err", err)
		}
	}
	return r, nil
}

func (c *Client) fetch(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, c.Backoff*time.Duration(1<<(attempt-1))); err != nil {
				return nil, err
			}
		}
		body, retry, err := c.once(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			break
		}
		c.Logger.Warn("retrying", "url", url, "attempt", attempt+1, "err", err)
	}
	return nil, lastErr
}

// once makes one request. It reports whether a failure is worth retrying.
func (c *Client) once(ctx context.Context, url string) ([]byte, bool, error) {
	if err := c.wait(ctx); err != nil {
		return nil, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	c.Logger.Debug("GET", "url", url)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests,
			&StatusError{URL: url, Code: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, true, fmt.Errorf("GET %s: reading body: %w", url, err)
	}
	return body, false, nil
}

// wait blocks until Interval has passed since the previous request.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if d := time.Until(c.last.Add(c.Interval)); d > 0 {
		if err := sleep(ctx, d); err != nil {
			return err
		}
	}
	c.last = time.Now()
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
