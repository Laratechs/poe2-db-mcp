// Package sitetest serves the saved poe2db.tw fixtures in testdata/site over
// HTTP, so every layer above fetch can be tested without the network.
package sitetest

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
)

// Dir is the absolute path of testdata/site.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "site")
}

// Site is a fake poe2db.tw. Requests is the number of requests it served.
type Site struct {
	*httptest.Server
	Requests atomic.Int32
}

// New starts a fake site serving:
//
//	/us/            → us/index.html
//	/us/<slug>      → us/<slug>.html (404 when absent)
//	/cdn/<path>     → cdn/<path>
//	/data/<path>    → data/<path> (the passive tree JSON)
func New(t testing.TB) *Site {
	t.Helper()
	root := Dir()
	s := &Site{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Requests.Add(1)
		var file string
		switch p := r.URL.Path; {
		case p == "/us/" || p == "/us":
			file = filepath.Join(root, "us", "index.html")
		case strings.HasPrefix(p, "/us/"):
			file = filepath.Join(root, "us", filepath.Base(p)+".html")
		case strings.HasPrefix(p, "/cdn/"):
			file = filepath.Join(root, "cdn", filepath.FromSlash(strings.TrimPrefix(p, "/cdn/")))
		case strings.HasPrefix(p, "/data/") && !strings.Contains(p, ".."):
			file = filepath.Join(root, "data", filepath.FromSlash(strings.TrimPrefix(p, "/data/")))
		default:
			http.NotFound(w, r)
			return
		}
		b, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(s.Close)
	return s
}

// Client returns a fetch client pointed at the fake site, with no rate
// limit and a cache in a temporary directory.
func (s *Site) Client(t testing.TB) *fetch.Client {
	t.Helper()
	c := fetch.New(&fetch.Cache{Dir: t.TempDir()})
	c.BaseURL = s.URL
	c.CDNURL = s.URL + "/cdn"
	c.Interval = 0
	c.Backoff = time.Millisecond
	return c
}
