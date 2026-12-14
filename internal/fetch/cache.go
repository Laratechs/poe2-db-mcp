package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Cache stores response bodies on disk, one body file and one metadata file
// per URL, named by the URL's SHA-256.
type Cache struct {
	Dir string
}

type meta struct {
	URL          string    `json:"url"`
	FetchedAt    time.Time `json:"fetched_at"`
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"last_modified,omitempty"`
}

// DefaultCacheDir is $XDG_CACHE_HOME/poe2db-mcp, or the OS user cache dir.
func DefaultCacheDir() (string, error) {
	if d := os.Getenv("XDG_CACHE_HOME"); d != "" {
		return filepath.Join(d, "poe2db-mcp"), nil
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "poe2db-mcp"), nil
}

func (c *Cache) paths(url string) (body, metaPath string) {
	sum := sha256.Sum256([]byte(url))
	key := hex.EncodeToString(sum[:])
	return filepath.Join(c.Dir, key+".body"), filepath.Join(c.Dir, key+".json")
}

// Get returns the cached response for url if it is younger than ttl
// (Forever never expires).
func (c *Cache) Get(url string, ttl time.Duration, now time.Time) (Response, bool) {
	m, ok := c.meta(url)
	if !ok || (ttl != Forever && now.Sub(m.FetchedAt) >= ttl) {
		return Response{}, false
	}
	return c.load(url, m)
}

// Stale returns the cached response for url whatever its age, so it can be
// revalidated.
func (c *Cache) Stale(url string) (Response, bool) {
	m, ok := c.meta(url)
	if !ok {
		return Response{}, false
	}
	return c.load(url, m)
}

func (c *Cache) meta(url string) (meta, bool) {
	_, metaPath := c.paths(url)
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return meta{}, false
	}
	var m meta
	if json.Unmarshal(raw, &m) != nil || m.URL != url {
		return meta{}, false
	}
	return m, true
}

func (c *Cache) load(url string, m meta) (Response, bool) {
	bodyPath, _ := c.paths(url)
	body, err := os.ReadFile(bodyPath)
	if err != nil {
		return Response{}, false
	}
	return Response{URL: url, Body: body, FetchedAt: m.FetchedAt, FromCache: true,
		ETag: m.ETag, LastModified: m.LastModified}, true
}

// Put stores r. The body is written before the metadata, so a reader never
// sees metadata without its body.
func (c *Cache) Put(r Response) error {
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	bodyPath, metaPath := c.paths(r.URL)
	if err := writeAtomic(bodyPath, r.Body); err != nil {
		return err
	}
	m, err := json.Marshal(meta{URL: r.URL, FetchedAt: r.FetchedAt, ETag: r.ETag, LastModified: r.LastModified})
	if err != nil {
		return err
	}
	return writeAtomic(metaPath, m)
}

// Clear removes every cached file and reports how many were removed.
func (c *Cache) Clear() (int, error) {
	entries, err := os.ReadDir(c.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || (ext != ".body" && ext != ".json") {
			continue
		}
		if err := os.Remove(filepath.Join(c.Dir, e.Name())); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
