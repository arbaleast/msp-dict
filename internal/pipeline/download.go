// Package pipeline implements source downloading, dictionary merging,
// tiered DAT release building, README updating, and release note generation.
package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// SourceFile describes a remote dictionary file to download into .cache/.
type SourceFile struct {
	Filename string
	URL      string
}

// BaseFiles lists all rime-ice and rime-frost base dictionary sources.
var BaseFiles = []SourceFile{
	// rime-ice
	{"rime-ice_base.txt", "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml"},
	{"rime-ice_ext.txt", "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/ext.dict.yaml"},
	{"rime-ice_tencent.txt", "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/tencent.dict.yaml"},
	{"rime-ice_8105.txt", "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/8105.dict.yaml"},
	{"rime-ice_others.txt", "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/others.dict.yaml"},
	// rime-frost
	{"rime-frost_base.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts/base.dict.yaml"},
	{"rime-frost_ext.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts/ext.dict.yaml"},
	{"rime-frost_8105.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts/8105.dict.yaml"},
	{"rime-frost_others.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts/others.dict.yaml"},
	{"rime-frost_food.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/food.dict.yaml"},
	{"rime-frost_idiom.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/idiom.dict.yaml"},
	{"rime-frost_history.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/history.dict.yaml"},
	{"rime-frost_medication.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/medication.dict.yaml"},
	{"rime-frost_computer.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/computer.dict.yaml"},
	{"rime-frost_sport.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/sport.dict.yaml"},
	{"rime-frost_geography.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/geography.dict.yaml"},
	{"rime-frost_exthot.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/exthot.dict.yaml"},
	{"rime-frost_game.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/game.dict.yaml"},
	{"rime-frost_music.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/music.dict.yaml"},
	{"rime-frost_media.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/media.dict.yaml"},
	{"rime-frost_animal.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/animal.dict.yaml"},
	{"rime-frost_chess.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/chess.dict.yaml"},
	{"rime-frost_chess2.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/chess2.dict.yaml"},
	{"rime-frost_industry_product.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/industry_product.dict.yaml"},
	{"rime-frost_inputmethod.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/inputmethod.dict.yaml"},
	{"rime-frost_literature.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/literature.dict.yaml"},
	{"rime-frost_name.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/name.dict.yaml"},
	{"rime-frost_name2.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/name2.dict.yaml"},
	{"rime-frost_place.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/place.dict.yaml"},
	{"rime-frost_shulihua.txt", "https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts_cell/shulihua.dict.yaml"},
	{"rime-frost_luna_pinyin.txt", "https://raw.githubusercontent.com/gaboolic/rime-frost/master/luna_pinyin.dict.yaml"},
}

// ExtendedSource describes an optional GitHub-release extended dictionary.
type ExtendedSource struct {
	Filename    string
	Repo        string
	Matcher     func(name string) bool
	FallbackURL string
}

// ExtendedSources lists optional extended dictionary sources.
var ExtendedSources = []ExtendedSource{
	{
		Filename:    "ext-moegirl.dict.yaml",
		Repo:        "outloudvi/mw2fcitx",
		Matcher:     func(name string) bool { return name == "moegirl.dict.yaml" },
		FallbackURL: "https://github.com/outloudvi/mw2fcitx/releases/download/20261024/moegirl.dict.yaml",
	},
	{
		Filename: "ext-zhwiki.dict.yaml",
		Repo:     "felixonmars/fcitx5-pinyin-zhwiki",
		Matcher: func(name string) bool {
			return strings.HasPrefix(name, "zhwiki-") && strings.HasSuffix(name, ".dict.yaml")
		},
		FallbackURL: "https://github.com/felixonmars/fcitx5-pinyin-zhwiki/releases/download/0.3.1/zhwiki-20261018.dict.yaml",
	},
}

const (
	defaultTimeout  = 60 * time.Second
	defaultRetries  = 3
	defaultMaxBytes = int64(128 << 20)
	maxRedirects    = 5
	manifestFormat  = "msp-dict-cache-manifest/1"
)

// githubAPIBase is a variable so offline tests can point it at httptest.Server.
var githubAPIBase = "https://api.github.com"

// warnWriter is swapped in tests to keep warning output out of test logs.
var warnWriter io.Writer = os.Stderr

func warnf(format string, args ...any) {
	fmt.Fprintf(warnWriter, format, args...)
}

var (
	jsdelivrRe = regexp.MustCompile(`^https://cdn\.jsdelivr\.net/gh/([^@/]+/[^@/]+)@(.+)$`)
	rawGHRe    = regexp.MustCompile(`^https://raw\.githubusercontent\.com/([^/]+/[^/]+)/(.+)$`)
)

// MirrorURLs expands a jsDelivr or raw.githubusercontent URL into fallback mirrors.
func MirrorURLs(url string) []string {
	if m := jsdelivrRe.FindStringSubmatch(url); m != nil {
		repo := m[1]
		idx := strings.Index(m[2], "/")
		if idx > 0 {
			ref := m[2][:idx]
			path := m[2][idx+1:]
			return []string{
				url,
				fmt.Sprintf("https://fastly.jsdelivr.net/gh/%s@%s/%s", repo, ref, path),
				fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", repo, ref, path),
			}
		}
	}
	if m := rawGHRe.FindStringSubmatch(url); m != nil {
		repo := m[1]
		idx := strings.Index(m[2], "/")
		if idx > 0 {
			ref := m[2][:idx]
			path := m[2][idx+1:]
			return []string{
				url,
				fmt.Sprintf("https://cdn.jsdelivr.net/gh/%s@%s/%s", repo, ref, path),
				fmt.Sprintf("https://fastly.jsdelivr.net/gh/%s@%s/%s", repo, ref, path),
			}
		}
	}
	return []string{url}
}

// manifestFile is one source entry recorded in .cache/manifest.json.
type manifestFile struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Kind   string `json:"kind,omitempty"`
}

// cacheManifest is the single authoritative cache inventory.
type cacheManifest struct {
	Format    string                  `json:"format"`
	UpdatedAt string                  `json:"updated_at"`
	Partial   bool                    `json:"partial"`
	Files     map[string]manifestFile `json:"files"`
}

// DownloadOptions configures DownloadSources.
type DownloadOptions struct {
	CacheDir  string
	Force     bool
	Retries   int
	StrictExt bool
	Timeout   time.Duration
	MaxBytes  int64
	Client    *http.Client
	// Sleep is injectable so tests never wait on real backoff.
	Sleep func(time.Duration)
}

// DownloadSources fetches base and extended sources into opts.CacheDir with atomic .part writes.
func DownloadSources(opts DownloadOptions) error {
	if opts.CacheDir == "" {
		opts.CacheDir = ".cache"
	}
	if opts.Retries <= 0 {
		opts.Retries = defaultRetries
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultMaxBytes
	}
	if opts.Sleep == nil {
		opts.Sleep = time.Sleep
	}
	if opts.Client == nil {
		opts.Client = newHTTPClient(opts.Timeout)
	}
	if err := os.MkdirAll(opts.CacheDir, 0o755); err != nil {
		return err
	}

	manifest := loadManifest(opts.CacheDir)
	if manifest.Files == nil {
		manifest.Files = make(map[string]manifestFile)
	}

	var baseFailures, extFailures []string
	downloaded := 0

	for _, sf := range BaseFiles {
		dst := filepath.Join(opts.CacheDir, sf.Filename)
		if !opts.Force {
			if rec, ok := manifest.Files[sf.Filename]; ok && cacheMatches(dst, sf.Filename, rec) {
				continue
			}
		}
		if err := downloadWithMirrors(opts.Client, MirrorURLs(sf.URL), dst, opts.Retries, opts.MaxBytes, opts.Sleep); err != nil {
			baseFailures = append(baseFailures, fmt.Sprintf("%s: %v", sf.Filename, err))
			continue
		}
		if rec, err := digestRecord(dst, sf.URL, ""); err == nil {
			manifest.Files[sf.Filename] = rec
			downloaded++
		}
	}

	for _, ext := range ExtendedSources {
		dst := filepath.Join(opts.CacheDir, ext.Filename)
		if !opts.Force {
			if rec, ok := manifest.Files[ext.Filename]; ok && cacheMatches(dst, ext.Filename, rec) {
				continue
			}
		}
		url := resolveExtendedURL(opts.Client, ext, opts.Sleep)
		chain := []string{url}
		if url != ext.FallbackURL {
			chain = append(chain, ext.FallbackURL)
		}
		if err := downloadWithMirrors(opts.Client, chain, dst, opts.Retries, opts.MaxBytes, opts.Sleep); err != nil {
			if opts.StrictExt {
				extFailures = append(extFailures, fmt.Sprintf("%s: %v", ext.Filename, err))
				continue
			}
			warnf("Warning: 扩展源 %s 下载失败（已降级跳过）: %v\n", ext.Filename, err)
			continue
		}
		if rec, err := digestRecord(dst, url, "extended"); err == nil {
			manifest.Files[ext.Filename] = rec
			downloaded++
		}
	}

	if downloaded > 0 {
		manifest.Format = manifestFormat
		manifest.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		manifest.Partial = len(baseFailures) > 0 || len(extFailures) > 0
		if err := writeManifestAtomic(opts.CacheDir, manifest); err != nil {
			return fmt.Errorf("写入 manifest.json 失败: %w（另有 %d 个源失败）", err, len(baseFailures)+len(extFailures))
		}
	}

	if len(baseFailures) > 0 {
		return fmt.Errorf("基础源下载失败 (%d 个):\n  %s", len(baseFailures), strings.Join(baseFailures, "\n  "))
	}
	if len(extFailures) > 0 {
		return fmt.Errorf("扩展源下载失败（--strict-ext）: %s", strings.Join(extFailures, "\n  "))
	}
	return nil
}

// newHTTPClient builds an explicit client with per-phase timeouts and a redirect cap.
func newHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}
}

func resolveExtendedURL(client *http.Client, ext ExtendedSource, sleep func(time.Duration)) string {
	if sleep == nil {
		sleep = time.Sleep
	}
	api := strings.TrimRight(githubAPIBase, "/") + "/repos/" + ext.Repo + "/releases/latest"
	req, err := http.NewRequest(http.MethodGet, api, nil)
	if err != nil {
		return ext.FallbackURL
	}
	req.Header.Set("User-Agent", "msp-dict-build")
	req.Header.Set("Accept", "application/vnd.github+json")
	if token := githubToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		warnf("Warning: GitHub API 请求失败 %s — %v，回退 FallbackURL\n", api, err)
		return ext.FallbackURL
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		warnf("Warning: GitHub API 限流（HTTP %d）%s，回退 FallbackURL\n", resp.StatusCode, api)
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if secs, convErr := strconv.Atoi(ra); convErr == nil && secs > 0 {
				sleep(time.Duration(secs) * time.Second)
			}
		}
		return ext.FallbackURL
	}
	if resp.StatusCode != http.StatusOK {
		warnf("Warning: GitHub API 返回 HTTP %d %s，回退 FallbackURL\n", resp.StatusCode, api)
		return ext.FallbackURL
	}

	var payload struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		warnf("Warning: GitHub API 响应解析失败 %s — %v，回退 FallbackURL\n", api, err)
		return ext.FallbackURL
	}
	for _, a := range payload.Assets {
		if ext.Matcher(a.Name) && a.BrowserDownloadURL != "" {
			return a.BrowserDownloadURL
		}
	}
	return ext.FallbackURL
}

func githubToken() string {
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return tok
	}
	return strings.TrimSpace(os.Getenv("GH_TOKEN"))
}

// fetchError classifies one URL attempt so the retry loop can stop retrying deterministic failures.
type fetchError struct {
	url       string
	status    int
	message   string
	err       error
	retryable bool
}

func (e *fetchError) Error() string {
	switch {
	case e.status != 0:
		return fmt.Sprintf("HTTP %d from %s", e.status, e.url)
	case e.message != "":
		return fmt.Sprintf("%s (%s)", e.message, e.url)
	case e.err != nil:
		return fmt.Sprintf("%v (%s)", e.err, e.url)
	default:
		return e.url
	}
}

func (e *fetchError) Unwrap() error { return e.err }

func shouldRetry(err error) bool {
	var fe *fetchError
	if errors.As(err, &fe) {
		return fe.retryable
	}
	return false
}

func downloadWithMirrors(client *http.Client, urls []string, dst string, retries int, maxBytes int64, sleep func(time.Duration)) error {
	if retries <= 0 {
		retries = defaultRetries
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	dead := make(map[string]bool)
	last := make(map[string]error)
	order := make([]string, 0, len(urls))

	for round := 1; round <= retries; round++ {
		attempted := false
		for _, u := range urls {
			if u == "" || dead[u] {
				continue
			}
			attempted = true
			if _, ok := last[u]; !ok {
				order = append(order, u)
			}
			err := downloadAtomic(client, u, dst, maxBytes)
			if err == nil {
				return nil
			}
			last[u] = err
			warnf("Warning: %s 镜像失败 %s — %v\n", filepath.Base(dst), u, err)
			if !shouldRetry(err) {
				dead[u] = true
			}
		}
		if !attempted {
			break
		}
		alive := false
		for _, u := range urls {
			if u != "" && !dead[u] {
				alive = true
				break
			}
		}
		if !alive {
			break
		}
		if round < retries {
			sleep(backoffDelay(round))
		}
	}

	parts := make([]string, 0, len(order))
	for _, u := range order {
		parts = append(parts, fmt.Sprintf("%s: %v", u, last[u]))
	}
	return fmt.Errorf("全部镜像失败: %s", strings.Join(parts, "; "))
}

// backoffDelay returns exponential backoff (1s, 2s, 4s...) capped at 30s with ±20% jitter.
func backoffDelay(round int) time.Duration {
	if round < 1 {
		round = 1
	}
	delay := time.Second
	for i := 1; i < round && delay < 30*time.Second; i++ {
		delay *= 2
	}
	if delay > 30*time.Second {
		delay = 30 * time.Second
	}
	jitter := 0.8 + rand.Float64()*0.4
	return time.Duration(float64(delay) * jitter)
}

func downloadAtomic(client *http.Client, url, dst string, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return &fetchError{url: url, err: err, retryable: false}
	}
	req.Header.Set("User-Agent", "msp-dict-build")
	resp, err := client.Do(req)
	if err != nil {
		return &fetchError{url: url, err: err, retryable: !isRedirectError(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		status := resp.StatusCode
		return &fetchError{
			url:       url,
			status:    status,
			retryable: status == http.StatusTooManyRequests || status >= 500,
		}
	}
	if resp.ContentLength > maxBytes {
		return &fetchError{url: url, message: fmt.Sprintf("响应体 %d 字节超过上限 %d", resp.ContentLength, maxBytes), retryable: false}
	}

	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return &fetchError{url: url, err: copyErr, retryable: true}
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return &fetchError{url: url, err: closeErr, retryable: false}
	}
	if n > maxBytes {
		_ = os.Remove(part)
		return &fetchError{url: url, message: fmt.Sprintf("响应体超过上限 %d 字节", maxBytes), retryable: false}
	}
	if n == 0 {
		_ = os.Remove(part)
		return &fetchError{url: url, message: "empty response", retryable: true}
	}
	if err := os.Rename(part, dst); err != nil {
		_ = os.Remove(part)
		return &fetchError{url: url, err: err, retryable: false}
	}
	return nil
}

func isRedirectError(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "redirect")
}

func digestRecord(path, url, kind string) (manifestFile, error) {
	sha, size, err := fileDigest(path)
	if err != nil {
		return manifestFile{}, err
	}
	return manifestFile{URL: url, SHA256: sha, Size: size, Kind: kind}, nil
}

func fileDigest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// cacheMatches enforces the SHA256 cache-hit contract; a missing record or mismatch is untrusted.
func cacheMatches(dst, name string, rec manifestFile) bool {
	info, err := os.Stat(dst)
	if err != nil || info.Size() <= 0 {
		if err == nil {
			warnf("Warning: 缓存 %s 为空，重新下载\n", name)
		}
		return false
	}
	if strings.TrimSpace(rec.SHA256) == "" {
		warnf("Warning: 缓存 %s 缺少清单哈希记录，重新下载\n", name)
		return false
	}
	got, size, err := fileDigest(dst)
	if err != nil {
		warnf("Warning: 缓存 %s 读取失败 — %v，重新下载\n", name, err)
		return false
	}
	if !strings.EqualFold(rec.SHA256, got) {
		warnf("Warning: 缓存 %s SHA256 失配（期望 %s，实际 %s），重新下载\n", name, rec.SHA256, got)
		return false
	}
	if rec.Size != 0 && rec.Size != size {
		warnf("Warning: 缓存 %s 大小失配（期望 %d，实际 %d），重新下载\n", name, rec.Size, size)
		return false
	}
	return true
}

func loadManifest(dir string) cacheManifest {
	m := cacheManifest{Files: make(map[string]manifestFile)}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		if !os.IsNotExist(err) {
			warnf("Warning: 读取 manifest.json 失败 — %v，视为无清单\n", err)
		}
		return m
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		warnf("Warning: 解析 manifest.json 失败 — %v，视为无清单\n", err)
		return cacheManifest{Files: make(map[string]manifestFile)}
	}
	if m.Files == nil {
		m.Files = make(map[string]manifestFile)
	}
	return m
}

func writeManifestAtomic(dir string, m cacheManifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "manifest.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "manifest.json")); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
