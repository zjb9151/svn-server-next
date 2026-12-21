// Package components detects locally installed Subversion/Apache components, checks for
// newer online releases and installs/updates them into user-configured directories.
package components

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zjb9151/svn-server-next/internal/config"
)

const (
	SVN    = "svn"
	Apache = "apache"
)

// Info describes the newest release available from the online source.
type Info struct {
	Version   string    `json:"version"`
	Display   string    `json:"display"`
	URL       string    `json:"url,omitempty"`
	Size      int64     `json:"size,omitempty"`
	Source    string    `json:"source,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Checker caches the latest available versions so dashboard/status calls never block on the network.
type Checker struct {
	cfg   *config.Store
	mu    sync.RWMutex
	cache map[string]Info
}

func NewChecker(cfg *config.Store) *Checker {
	return &Checker{cfg: cfg, cache: map[string]Info{}}
}

// Start refreshes the latest version cache immediately (async) and then every 6 hours.
func (c *Checker) Start(ctx context.Context) {
	go func() {
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		c.Refresh(rctx)
		cancel()
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				c.Refresh(rctx)
				cancel()
			}
		}
	}()
}

// Refresh queries the online sources for both components in parallel.
func (c *Checker) Refresh(ctx context.Context) {
	var wg sync.WaitGroup
	for _, name := range []string{SVN, Apache} {
		wg.Add(1)
		go func(n string) {
			defer wg.Done()
			info := c.fetchLatest(ctx, n)
			c.mu.Lock()
			c.cache[n] = info
			c.mu.Unlock()
		}(name)
	}
	wg.Wait()
}

// RefreshOne forces a fresh lookup for a single component.
func (c *Checker) RefreshOne(ctx context.Context, name string) Info {
	info := c.fetchLatest(ctx, name)
	c.mu.Lock()
	c.cache[name] = info
	c.mu.Unlock()
	return info
}

func (c *Checker) Get(name string) Info {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cache[name]
}

// LatestFrom returns the cached info, tolerating a nil checker (hook-runner/CLI).
func LatestFrom(c *Checker, name string) Info {
	if c == nil {
		return Info{}
	}
	return c.Get(name)
}

var verRe = regexp.MustCompile(`(\d+(?:\.\d+)+)`)

// firstVersion extracts the first dotted version number from a string.
func firstVersion(s string) string {
	if m := verRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// compareVersions compares two dotted numeric versions, returning -1, 0 or 1.
func compareVersions(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(as) {
			av, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bv, _ = strconv.Atoi(bs[i])
		}
		if av != bv {
			if av > bv {
				return 1
			}
			return -1
		}
	}
	return 0
}

// mirrorURL builds a fallback URL through the configured download mirror.
func (c *Checker) mirrorURL(raw string) string {
	if c == nil {
		return ""
	}
	m := strings.TrimSpace(c.cfg.Get().Components.DownloadMirror)
	if m == "" {
		return ""
	}
	return strings.TrimRight(m, "/") + "/" + raw
}

func wrapErr(format string, args ...any) Info {
	return Info{Error: fmt.Sprintf(format, args...), CheckedAt: time.Now()}
}
