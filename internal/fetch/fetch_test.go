package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.Handler, withCache bool) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	var cache *Cache
	if withCache {
		cache = &Cache{Dir: t.TempDir()}
	}
	c := New(cache)
	c.BaseURL, c.CDNURL = srv.URL, srv.URL
	c.Interval = 0
	c.Backoff = time.Millisecond
	return c, srv
}

func TestGetSendsUserAgentAndReturnsBody(t *testing.T) {
	var ua string
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte("hello " + r.URL.Path))
	}), false)

	r, err := c.Page(context.Background(), "Comet", DefaultPageTTL)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(r.Body); got != "hello /us/Comet" {
		t.Errorf("body = %q", got)
	}
	if ua != DefaultUserAgent {
		t.Errorf("User-Agent = %q", ua)
	}
	if r.FromCache {
		t.Error("first fetch reported FromCache")
	}
}

func TestCacheHitMissAndExpiry(t *testing.T) {
	var hits atomic.Int32
	c, srv := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("body"))
	}), true)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	c.Now = func() time.Time { return now }
	ctx := context.Background()
	url := srv.URL + "/us/Comet"

	if _, err := c.Get(ctx, url, time.Hour); err != nil {
		t.Fatal(err)
	}
	r, err := c.Get(ctx, url, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !r.FromCache || hits.Load() != 1 {
		t.Fatalf("second get: FromCache=%v hits=%d, want cached and 1 hit", r.FromCache, hits.Load())
	}
	if !r.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v, want %v", r.FetchedAt, now)
	}

	now = now.Add(time.Hour)
	if r, _ := c.Get(ctx, url, time.Hour); r.FromCache || hits.Load() != 2 {
		t.Fatalf("after TTL: FromCache=%v hits=%d, want refetch", r.FromCache, hits.Load())
	}

	now = now.Add(1000 * time.Hour)
	if r, _ := c.Get(ctx, url, Forever); !r.FromCache {
		t.Fatal("Forever TTL entry expired")
	}

	n, err := c.Cache.Clear()
	if err != nil || n != 2 {
		t.Fatalf("Clear = %d, %v; want 2 files", n, err)
	}
	if _, ok := c.Cache.Get(url, Forever, now); ok {
		t.Fatal("entry survived Clear")
	}
}

func TestNotFoundIsNotRetried(t *testing.T) {
	var hits atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.NotFound(w, nil)
	}), false)

	_, err := c.Page(context.Background(), "Nope", DefaultPageTTL)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 (no retry on 404)", hits.Load())
	}
}

func TestServerErrorIsRetried(t *testing.T) {
	var hits atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}), false)

	r, err := c.Page(context.Background(), "Comet", DefaultPageTTL)
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Body) != "ok" || hits.Load() != 3 {
		t.Fatalf("body=%q hits=%d, want ok after 3 hits", r.Body, hits.Load())
	}
}

func TestServerErrorGivesUpAfterRetries(t *testing.T) {
	var hits atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}), false)

	_, err := c.Page(context.Background(), "Comet", DefaultPageTTL)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusServiceUnavailable {
		t.Fatalf("err = %v, want StatusError 503", err)
	}
	if want := int32(c.MaxRetries + 1); hits.Load() != want {
		t.Errorf("hits = %d, want %d", hits.Load(), want)
	}
}

func TestRateLimitSpacesRequests(t *testing.T) {
	var times []time.Time
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		times = append(times, time.Now())
		_, _ = w.Write([]byte("x"))
	}), false)
	c.Interval = 50 * time.Millisecond

	for range 3 {
		if _, err := c.Page(context.Background(), "Comet", DefaultPageTTL); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i < len(times); i++ {
		if gap := times[i].Sub(times[i-1]); gap < 45*time.Millisecond {
			t.Errorf("gap %d = %v, want >= ~50ms", i, gap)
		}
	}
}

func TestRateLimitHonoursContext(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("x"))
	}), false)
	c.Interval = time.Hour
	if _, err := c.Page(context.Background(), "A", DefaultPageTTL); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.Page(ctx, "B", DefaultPageTTL); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}

func TestStaleCopyIsRevalidated(t *testing.T) {
	var full, notModified atomic.Int32
	body := "v1"
	c, srv := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		etag := `W/"` + body + `"`
		if r.Header.Get("If-None-Match") == etag {
			notModified.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full.Add(1)
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", "Fri, 11 Dec 2026 10:33:01 GMT")
		_, _ = w.Write([]byte(body))
	}), true)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	c.Now = func() time.Time { return now }
	ctx := context.Background()
	url := srv.URL + "/data/tree.json"

	if _, err := c.Get(ctx, url, time.Hour); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Hour)
	r, err := c.Get(ctx, url, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Revalidated || string(r.Body) != "v1" || full.Load() != 1 || notModified.Load() != 1 {
		t.Fatalf("revalidation: revalidated=%v body=%q full=%d 304s=%d", r.Revalidated, r.Body, full.Load(), notModified.Load())
	}
	if !r.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v, want the revalidation time %v", r.FetchedAt, now)
	}
	// The revalidation restarts the TTL.
	if r, _ := c.Get(ctx, url, time.Hour); !r.FromCache || r.Revalidated || full.Load()+notModified.Load() != 2 {
		t.Errorf("after revalidation: FromCache=%v requests=%d", r.FromCache, full.Load()+notModified.Load())
	}

	// A changed file is downloaded in full.
	body = "v2"
	now = now.Add(2 * time.Hour)
	r, err = c.Get(ctx, url, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if r.Revalidated || string(r.Body) != "v2" || full.Load() != 2 {
		t.Errorf("changed file: revalidated=%v body=%q full=%d", r.Revalidated, r.Body, full.Load())
	}
}
