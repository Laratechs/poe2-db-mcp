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

	"github.com/Laratechs/poe2-db-mcp/internal/version"
)

// Default endpoints and limits.
const (
	DefaultBaseURL  = "https://poe2db.tw"
	DefaultCDNURL   = "https://cdn.poe2db.tw"
	DefaultInterval = time.Second
	DefaultPageTTL  = 6 * time.Hour
	maxBodyBytes    = 32 << 20
)

// Forever is a TTL for content whose URL changes when the content does,
// such as poe2db.tw's hashed CDN files.
const Forever time.Duration = -1

// DefaultUserAgent names this build to poe2db.tw, so the site can tell who
// is fetching and how to reach the project.
var DefaultUserAgent = "poe2-db-mcp/" + version.String() + " (+https://github.com/Laratechs/poe2-db-mcp; local MCP server, cached, rate-limited)"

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
	FetchedAt time.Time // when the site last served or confirmed this body
	FromCache bool
	// Validators the site sent, used to revalidate a stale copy with a
	// conditional GET instead of downloading it again.
	ETag         string
	LastModified string
	// Revalidated is set when a stale cached copy was confirmed unchanged
	// by the site (HTTP 304).
	Revalidated bool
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
// exists, otherwise from the network. A stale copy that carries an ETag or
// Last-Modified date is revalidated with a conditional GET, so an unchanged
// large file costs one small request.
func (c *Client) Get(ctx context.Context, url string, ttl time.Duration) (Response, error) {
	var stale *Response
	if c.Cache != nil {
		if r, ok := c.Cache.Get(url, ttl, c.Now()); ok {
			c.Logger.Debug("cache hit", "url", url)
			return r, nil
		}
		if r, ok := c.Cache.Stale(url); ok && (r.ETag != "" || r.LastModified != "") {
			stale = &r
		}
	}
	res, err := c.fetch(ctx, url, stale)
	if err != nil {
		return Response{}, err
	}
	var r Response
	if res.notModified {
		c.Logger.Debug("not modified", "url", url)
		r = *stale
		r.FetchedAt, r.Revalidated = c.Now(), true
	} else {
		r = Response{URL: url, Body: res.body, FetchedAt: c.Now(), ETag: res.etag, LastModified: res.lastModified}
	}
	if c.Cache != nil {
		if err := c.Cache.Put(r); err != nil {
			c.Logger.Warn("cache write failed", "url", url, "err", err)
		}
	}
	return r, nil
}

// result is the outcome of one successful request.
type result struct {
	body               []byte
	etag, lastModified string
	notModified        bool
}

func (c *Client) fetch(ctx context.Context, url string, stale *Response) (result, error) {
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, c.Backoff*time.Duration(1<<(attempt-1))); err != nil {
				return result{}, err
			}
		}
		res, retry, err := c.once(ctx, url, stale)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if !retry {
			break
		}
		c.Logger.Warn("retrying", "url", url, "attempt", attempt+1, "err", err)
	}
	return result{}, lastErr
}

// once makes one request, conditional when stale is given. It reports
// whether a failure is worth retrying.
func (c *Client) once(ctx context.Context, url string, stale *Response) (result, bool, error) {
	if err := c.wait(ctx); err != nil {
		return result{}, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return result{}, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	if stale != nil {
		if stale.ETag != "" {
			req.Header.Set("If-None-Match", stale.ETag)
		}
		if stale.LastModified != "" {
			req.Header.Set("If-Modified-Since", stale.LastModified)
		}
	}
	c.Logger.Debug("GET", "url", url, "conditional", stale != nil)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return result{}, ctx.Err() == nil, fmt.Errorf("GET %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotModified && stale != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return result{notModified: true}, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return result{}, resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests,
			&StatusError{URL: url, Code: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return result{}, true, fmt.Errorf("GET %s: reading body: %w", url, err)
	}
	return result{body: body, etag: resp.Header.Get("ETag"), lastModified: resp.Header.Get("Last-Modified")}, false, nil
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
