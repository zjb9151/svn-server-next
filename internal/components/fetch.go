package components

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const userAgent = "svn-server-next"

func httpClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
	}}
}

func (c *Checker) get(ctx context.Context, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// fetchLatest queries the upstream source for the newest release of a component.
func (c *Checker) fetchLatest(ctx context.Context, name string) Info {
	if runtime.GOOS == "windows" {
		if name == SVN {
			return c.latestSVNWindows(ctx)
		}
		return c.latestApacheWindows(ctx)
	}
	if name == SVN {
		return c.latestSVNUnix(ctx)
	}
	return c.latestApacheUnix(ctx)
}

// resolveTag follows a github.com/.../releases/latest redirect without downloading a page.
func (c *Checker) resolveTag(ctx context.Context, raw string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	cl := *httpClient()
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := cl.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("没有重定向信息 (HTTP %d)", resp.StatusCode)
	}
	return loc, nil
}

// GitHub release lookup for the Windows Subversion build (nono303/win-svn).
// The GitHub API rate-limits anonymous callers and connectivity is unreliable, so the
// lookup falls back to the release redirect (no page download) and then the releases page.
func (c *Checker) latestSVNWindows(ctx context.Context) Info {
	type asset struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	}
	var rel struct {
		Tag    string  `json:"tag_name"`
		Assets []asset `json:"assets"`
	}
	var errs []error
	if data, err := c.get(ctx, "https://api.github.com/repos/nono303/win-svn/releases/latest"); err != nil {
		errs = append(errs, err)
	} else if err := json.Unmarshal(data, &rel); err != nil {
		errs = append(errs, fmt.Errorf("解析版本信息失败: %v", err))
	}
	if len(rel.Tag) == 0 {
		// Fallback 1: follow /releases/latest redirect to read the tag from its Location header.
		if loc, err := c.resolveTag(ctx, "https://github.com/nono303/win-svn/releases/latest"); err != nil {
			errs = append(errs, err)
		} else if m := winSVNLatestRe.FindStringSubmatch(loc); m != nil {
			rel.Tag = m[1]
		}
	}
	if len(rel.Tag) == 0 {
		// Fallback 2: parse the releases page HTML.
		if page, err := c.get(ctx, "https://github.com/nono303/win-svn/releases/latest"); err != nil {
			errs = append(errs, err)
		} else if m := winSVNLatestRe.FindStringSubmatch(string(page)); m != nil {
			rel.Tag = m[1]
		} else if m := winSVNTagRe.FindStringSubmatch(string(page)); m != nil {
			rel.Tag = m[1]
		}
	}
	if len(rel.Tag) == 0 {
		return wrapErr("查询 Subversion 最新版本失败: %v", errors.Join(errs...))
	}
	// Derive the download URL from the tag using the known asset naming scheme when the API
	// did not provide asset metadata.
	if len(rel.Assets) == 0 {
		for _, n := range []string{"vs18-x64-avx.zip", "vs18-x64-avx2.zip"} {
			rel.Assets = append(rel.Assets, asset{
				Name: n,
				URL:  fmt.Sprintf("https://github.com/nono303/win-svn/releases/download/%s/%s", rel.Tag, n),
			})
		}
	}
	ver := strings.TrimPrefix(firstVersion(rel.Tag), "")
	if ver == "" {
		return wrapErr("无法识别 Subversion 版本号: %s", rel.Tag)
	}
	info := Info{Version: ver, Display: "Subversion " + ver, Source: "github.com/nono303/win-svn", CheckedAt: time.Now()}
	// Prefer the AVX build for widest compatibility, then AVX2, then any x64 zip.
	preferred, fallback := "", ""
	for _, a := range rel.Assets {
		ln := strings.ToLower(a.Name)
		if !strings.HasSuffix(ln, ".zip") {
			continue
		}
		if strings.Contains(ln, "x64-avx.zip") && preferred == "" {
			preferred, info.Size = a.URL, a.Size
		} else if fallback == "" && strings.Contains(ln, "x64") {
			fallback, info.Size = a.URL, a.Size
		}
	}
	info.URL = preferred
	if info.URL == "" {
		info.URL = fallback
	}
	if info.URL == "" {
		info.Error = "未找到 Windows x64 安装包"
	}
	return info
}

var (
	winSVNLatestRe = regexp.MustCompile(`/nono303/win-svn/releases/tag/([0-9][0-9.]*)`)
	winSVNTagRe    = regexp.MustCompile(`"tagName"\s*:\s*"([0-9][0-9.]*)"`)
)

var apacheLoungeRe = regexp.MustCompile(`(?:href=")?(/download/[^"'<> ]*httpd-([0-9.]+)-[0-9]+-Win64-VS[0-9]+\.zip)`)

// Apache Lounge is the upstream provider of the Windows Apache httpd build.
func (c *Checker) latestApacheWindows(ctx context.Context) Info {
	page, err := c.get(ctx, "https://www.apachelounge.com/download/")
	if err != nil {
		return wrapErr("查询 Apache 最新版本失败: %v", err)
	}
	best := ""
	bestVer := ""
	for _, m := range apacheLoungeRe.FindAllStringSubmatch(string(page), -1) {
		if bestVer == "" || compareVersions(m[2], bestVer) > 0 {
			bestVer, best = m[2], m[1]
		}
	}
	if best == "" {
		return wrapErr("未在 Apache Lounge 页面找到 Windows 安装包")
	}
	return Info{
		Version:   bestVer,
		Display:   "Apache httpd " + bestVer,
		URL:       "https://www.apachelounge.com" + best,
		Source:    "apachelounge.com",
		CheckedAt: time.Now(),
	}
}

var (
	svnDirRe   = regexp.MustCompile(`href="([0-9]+\.[0-9]+\.[0-9]+)/"`)
	svnTarRe   = regexp.MustCompile(`subversion-([0-9]+\.[0-9]+\.[0-9]+)\.tar\.(?:gz|bz2)`)
	httpdTarRe = regexp.MustCompile(`httpd-([0-9]+\.[0-9]+\.[0-9]+)\.tar\.gz`)
	httpdDirRe = regexp.MustCompile(`href="([0-9]+\.[0-9]+\.[0-9]+)/"`)
)

func (c *Checker) latestSVNUnix(ctx context.Context) Info {
	// On Linux the online installer drives the system package manager, so the version the
	// user can actually install is the repository candidate. Upstream downloads.apache.org
	// publishes source tarballs (and a release directory listing that no longer has version
	// subdirectories), which used to make the check fail with "未找到 Subversion 版本目录".
	if t, err := detectPkgTool(); err == nil {
		if v := packageCandidate(ctx, t, SVN); v != "" {
			return Info{Version: v, Display: "Subversion " + v, Source: "系统软件源 (" + t.bin + ")", CheckedAt: time.Now()}
		}
	}
	page, err := c.get(ctx, "https://downloads.apache.org/subversion/")
	if err != nil {
		return wrapErr("查询 Subversion 最新版本失败: %v", err)
	}
	best := ""
	for _, re := range []*regexp.Regexp{svnDirRe, svnTarRe} {
		for _, m := range re.FindAllStringSubmatch(string(page), -1) {
			if best == "" || compareVersions(m[1], best) > 0 {
				best = m[1]
			}
		}
	}
	if best == "" {
		return wrapErr("未找到 Subversion 版本目录")
	}
	return Info{Version: best, Display: "Subversion " + best, Source: "downloads.apache.org", CheckedAt: time.Now()}
}

func (c *Checker) latestApacheUnix(ctx context.Context) Info {
	if t, err := detectPkgTool(); err == nil {
		if v := packageCandidate(ctx, t, Apache); v != "" {
			return Info{Version: v, Display: "Apache httpd " + v, Source: "系统软件源 (" + t.bin + ")", CheckedAt: time.Now()}
		}
	}
	page, err := c.get(ctx, "https://downloads.apache.org/httpd/")
	if err != nil {
		return wrapErr("查询 Apache 最新版本失败: %v", err)
	}
	versions := []string{}
	for _, re := range []*regexp.Regexp{httpdTarRe, httpdDirRe} {
		for _, m := range re.FindAllStringSubmatch(string(page), -1) {
			versions = append(versions, m[1])
		}
	}
	if len(versions) == 0 {
		return wrapErr("未找到 Apache 版本")
	}
	sort.Slice(versions, func(i, j int) bool { return compareVersions(versions[i], versions[j]) > 0 })
	return Info{Version: versions[0], Display: "Apache httpd " + versions[0], Source: "downloads.apache.org", CheckedAt: time.Now()}
}

// download fetches raw into dst, reporting progress through onProgress (0-100).
// Each attempt has a stall timeout so a hung connection cannot block the task forever;
// the configured mirror is tried when the primary URL fails.
func (c *Checker) download(ctx context.Context, raw, dst string, onProgress func(int)) error {
	urls := []string{raw}
	if m := c.mirrorURL(raw); m != "" {
		urls = append(urls, m)
	}
	var lastErr error
	for _, u := range urls {
		attemptCtx, cancel := context.WithCancel(ctx)
		stall := time.AfterFunc(45*time.Second, cancel)
		reset := func() { stall.Reset(45 * time.Second) }
		err := c.downloadOne(attemptCtx, u, dst, reset, onProgress)
		stall.Stop()
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
		// No point retrying if the caller gave up or an attempt already timed out.
		if ctx.Err() != nil {
			return lastErr
		}
	}
	return lastErr
}

func (c *Checker) downloadOne(ctx context.Context, raw, dst string, onActivity func(), onProgress func(int)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败: HTTP %d (%s)", resp.StatusCode, raw)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	total := resp.ContentLength
	var done int64
	buf := make([]byte, 64*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if onActivity != nil {
				onActivity()
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if onProgress != nil && total > 0 {
				pct := int(done * 100 / total)
				if pct > 99 {
					pct = 99
				}
				onProgress(pct)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if resp.ContentLength > 0 && done != total {
		return fmt.Errorf("下载不完整（%s / %s）: %s", parseSize(done), parseSize(total), raw)
	}
	if err := f.Close(); err != nil {
		return err
	}
	if done == 0 {
		return fmt.Errorf("下载内容为空: %s", raw)
	}
	return nil
}

// parseSize is a helper kept for formatting download sizes in log messages.
func parseSize(n int64) string {
	if n <= 0 {
		return "未知大小"
	}
	const mb = 1 << 20
	return strconv.FormatFloat(float64(n)/mb, 'f', 1, 64) + " MB"
}
