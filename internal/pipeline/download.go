// Package pipeline implements source downloading, dictionary merging,
// tiered DAT release building, README updating, and release note generation.
package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SourceFile describes a remote dictionary file to download into .cache/.
type SourceFile struct {
	Filename string
	URL      string
}

// BaseFiles returns a copy of all rime-ice and rime-frost base dictionary sources.
func BaseFiles() []SourceFile {
	return append([]SourceFile(nil), baseFiles...)
}

var baseFiles = []SourceFile{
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

// ExtendedSources returns a copy of optional extended dictionary sources.
func ExtendedSources() []ExtendedSource {
	return append([]ExtendedSource(nil), extendedSources...)
}

var extendedSources = []ExtendedSource{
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
	defaultTimeout          = 5 * time.Minute
	defaultIdleTimeout      = 30 * time.Second
	defaultRetries          = 3
	defaultConcurrency      = 4
	defaultDegradeThreshold = 2
	defaultMaxBytes         = int64(128 << 20)
	maxRedirects            = 5
	manifestFormat          = "msp-dict-cache-manifest/1"
)

// githubAPIBase is a variable so offline tests can point it at httptest.Server.
var githubAPIBase = "https://api.github.com"

// warnWriter is swapped in tests to keep warning output out of test logs.
var warnWriter io.Writer = os.Stderr

// warnMu serializes concurrent warning lines so goroutines cannot interleave them.
var warnMu sync.Mutex

func warnf(format string, args ...any) {
	warnMu.Lock()
	defer warnMu.Unlock()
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
	CacheDir    string
	Force       bool
	Retries     int
	StrictExt   bool
	Timeout     time.Duration
	IdleTimeout time.Duration
	MaxBytes    int64
	Concurrency int
	Client      *http.Client
	// Sleep is injectable so tests never wait on real backoff.
	Sleep func(time.Duration)

	// Test seams: nil means use the package-level source lists. These let
	// offline tests drive a custom source set without touching production data.
	testBaseFiles  []SourceFile
	testBaseChains [][]string
}

// sourceResult is the preallocated slot for one source task. A worker writes
// only its own slot; the main goroutine aggregates slots in original order.
type sourceResult struct {
	filename string
	url      string
	rec      manifestFile
	ok       bool
	failed   bool
	errText  string
}

type sourceTask struct {
	filename string
	primary  string
	urls     []string
	isExt    bool
	ext      *ExtendedSource // non-nil only for extended sources; API resolved lazily
}

// DownloadSources fetches base and extended sources into opts.CacheDir with atomic .part writes.
// ctx cancels all in-flight requests on interrupt; cancellation is never treated
// as a mirror failure and never produces an incomplete manifest.
func DownloadSources(ctx context.Context, opts DownloadOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.CacheDir == "" {
		opts.CacheDir = ".cache"
	}
	if opts.Retries <= 0 {
		opts.Retries = defaultRetries
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.IdleTimeout <= 0 {
		opts.IdleTimeout = defaultIdleTimeout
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
	if opts.Concurrency == 0 {
		opts.Concurrency = defaultConcurrency
	}
	if opts.Concurrency < 0 {
		return fmt.Errorf("--concurrency 必须大于 0，实际为 %d", opts.Concurrency)
	}
	if err := os.MkdirAll(opts.CacheDir, 0o755); err != nil {
		return err
	}

	manifest := loadManifest(opts.CacheDir)
	if manifest.Files == nil {
		manifest.Files = make(map[string]manifestFile)
	}

	tasks := buildSourceTasks(opts)
	results := make([]sourceResult, len(tasks))
	health := newMirrorHealth(defaultDegradeThreshold)
	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	// Large files are dispatched first to avoid tail-end single-file idling;
	// each task keeps its original index so results[] and the aggregated
	// manifest/error list stay in original source order.
	for _, idx := range dispatchOrder(tasks) {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, task sourceTask) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = fetchSource(ctx, task, opts, manifest, health)
		}(idx, tasks[idx])
	}
	wg.Wait()
	if ctx.Err() != nil {
		// Cancellation must not produce an incomplete manifest, and cancelled
		// workers never count as mirror failures.
		return ctx.Err()
	}

	// Aggregate strictly in original source order: deterministic manifest entries
	// and error text, with no lock on the shared manifest during downloads.
	var baseFailures, extFailures []string
	downloaded := 0
	for i, task := range tasks {
		r := results[i]
		if r.ok {
			manifest.Files[r.filename] = r.rec
			downloaded++
			continue
		}
		if !r.failed {
			continue
		}
		line := fmt.Sprintf("%s: %s", r.filename, r.errText)
		if task.isExt {
			if opts.StrictExt {
				extFailures = append(extFailures, line)
			} else {
				warnf("Warning: 扩展源 %s 下载失败（已降级跳过）: %s\n", r.filename, r.errText)
			}
			continue
		}
		baseFailures = append(baseFailures, line)
	}

	if downloaded > 0 {
		manifest.Format = manifestFormat
		manifest.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		manifest.Partial = len(baseFailures) > 0 || len(extFailures) > 0
		if err := writeManifestAtomic(opts.CacheDir, manifest); err != nil {
			return fmt.Errorf("写入 manifest.json 失败: %w（另有 %d 个源失败）", err, len(baseFailures)+len(extFailures))
		}
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(baseFailures) > 0 {
		return fmt.Errorf("基础源下载失败 (%d 个):\n  %s", len(baseFailures), strings.Join(baseFailures, "\n  "))
	}
	if len(extFailures) > 0 {
		return fmt.Errorf("扩展源下载失败（--strict-ext）: %s", strings.Join(extFailures, "\n  "))
	}
	return nil
}

// buildSourceTasks resolves the primary URL for each source up front and keeps
// the original ordering, which is the contract for result aggregation.
func buildSourceTasks(opts DownloadOptions) []sourceTask {
	selectedBase := opts.testBaseFiles
	if selectedBase == nil {
		selectedBase = baseFiles
	}
	tasks := make([]sourceTask, 0, len(selectedBase)+len(extendedSources))
	for i, sf := range selectedBase {
		chain := MirrorURLs(sf.URL)
		if opts.testBaseChains != nil && i < len(opts.testBaseChains) && len(opts.testBaseChains[i]) > 0 {
			chain = opts.testBaseChains[i]
		}
		tasks = append(tasks, sourceTask{filename: sf.Filename, primary: sf.URL, urls: chain})
	}
	for i := range extendedSources {
		ext := &extendedSources[i]
		// The GitHub API lookup is deferred to fetchSource so a warm cache hit
		// makes zero network calls (preserves the AC-D5 warm-cache contract).
		tasks = append(tasks, sourceTask{filename: ext.Filename, primary: ext.FallbackURL, isExt: true, ext: ext})
	}
	return tasks
}

// largeFiles are started first so the slowest downloads overlap with the rest.
var largeFiles = map[string]bool{
	"ext-zhwiki.dict.yaml": true,
	"rime-ice_tencent.txt": true,
	"rime-ice_base.txt":    true,
}

// dispatchOrder returns task indices with known large files first, preserving
// the original relative order inside both groups.
func dispatchOrder(tasks []sourceTask) []int {
	order := make([]int, 0, len(tasks))
	for i, t := range tasks {
		if largeFiles[t.filename] {
			order = append(order, i)
		}
	}
	for i, t := range tasks {
		if !largeFiles[t.filename] {
			order = append(order, i)
		}
	}
	return order
}

// fetchSource downloads (or cache-hits) one source and writes only its result slot.
func fetchSource(ctx context.Context, task sourceTask, opts DownloadOptions, manifest cacheManifest, health *MirrorHealth) sourceResult {
	dst := filepath.Join(opts.CacheDir, task.filename)
	if !opts.Force {
		if rec, ok := manifest.Files[task.filename]; ok && cacheMatches(dst, task.filename, rec) {
			return sourceResult{filename: task.filename}
		}
	}
	urls := task.urls
	primary := task.primary
	if task.isExt && task.ext != nil {
		primary = resolveExtendedURL(ctx, opts.Client, *task.ext, opts.Sleep)
		urls = []string{primary}
		if primary != task.ext.FallbackURL {
			urls = append(urls, task.ext.FallbackURL)
		}
	}
	if ctx.Err() != nil {
		return sourceResult{filename: task.filename, failed: true, errText: ctx.Err().Error()}
	}
	size, sha, err := downloadWithMirrors(mirrorDownloadOptions{
		ctx: ctx, client: opts.Client, urls: urls, dst: dst,
		retries: opts.Retries, maxBytes: opts.MaxBytes,
		idleTimeout: opts.IdleTimeout, sleep: opts.Sleep, health: health,
	})
	if err != nil {
		if ctx.Err() != nil {
			return sourceResult{filename: task.filename, failed: true, errText: ctx.Err().Error()}
		}
		return sourceResult{filename: task.filename, failed: true, errText: err.Error()}
	}
	kind := ""
	if task.isExt {
		kind = "extended"
	}
	return sourceResult{
		filename: task.filename,
		ok:       true,
		rec:      manifestFile{URL: primary, SHA256: sha, Size: size, Kind: kind},
	}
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

func resolveExtendedURL(ctx context.Context, client *http.Client, ext ExtendedSource, sleep func(time.Duration)) string {
	if sleep == nil {
		sleep = time.Sleep
	}
	api := strings.TrimRight(githubAPIBase, "/") + "/repos/" + ext.Repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api, nil)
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
	url         string
	status      int
	message     string
	err         error
	retryable   bool
	rateLimited bool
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

// MirrorHealth tracks consecutive failures per mirror Host across sources.
// A degraded Host is moved to the tail of a mirror chain, never removed.
type MirrorHealth struct {
	mu        sync.Mutex
	fails     map[string]int
	threshold int
}

func newMirrorHealth(threshold int) *MirrorHealth {
	if threshold <= 0 {
		threshold = defaultDegradeThreshold
	}
	return &MirrorHealth{fails: make(map[string]int), threshold: threshold}
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Host
}

// order stably reorders a mirror chain: healthy hosts first, degraded hosts
// appended to the tail as a fallback. The relative order inside each group is
// preserved, so the original chain stays deterministic.
func (h *MirrorHealth) order(urls []string) []string {
	if h == nil || len(urls) < 2 {
		return urls
	}
	h.mu.Lock()
	healthy := make([]string, 0, len(urls))
	degraded := make([]string, 0, len(urls))
	for _, u := range urls {
		if h.fails[hostOf(u)] >= h.threshold {
			degraded = append(degraded, u)
		} else {
			healthy = append(healthy, u)
		}
	}
	h.mu.Unlock()
	if len(degraded) == 0 {
		return urls
	}
	out := make([]string, 0, len(urls))
	out = append(out, healthy...)
	out = append(out, degraded...)
	return out
}

// noteFailure increments a Host's consecutive failure count only for errors
// that indicate a sick mirror. Deterministic 4xx never damages a Host's rank.
func (h *MirrorHealth) noteFailure(u string, err error) {
	if h == nil {
		return
	}
	var fe *fetchError
	if !errors.As(err, &fe) || !countsForHostDegrade(fe) {
		return
	}
	host := hostOf(u)
	h.mu.Lock()
	h.fails[host]++
	h.mu.Unlock()
}

// noteSuccess clears a Host's failure count on any 2xx response.
func (h *MirrorHealth) noteSuccess(u string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	delete(h.fails, hostOf(u))
	h.mu.Unlock()
}

func (h *MirrorHealth) failureCount(host string) int {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fails[host]
}

func countsForHostDegrade(fe *fetchError) bool {
	if fe.status != 0 {
		return fe.status >= 500 || fe.status == http.StatusTooManyRequests ||
			(fe.status == http.StatusForbidden && fe.rateLimited)
	}
	return fe.err != nil && fe.retryable
}

// downloadWithMirrors tries each mirror across retries. On success it returns
// the byte count and streaming SHA-256 hex produced while writing the .part.
type mirrorDownloadOptions struct {
	ctx         context.Context
	client      *http.Client
	urls        []string
	dst         string
	retries     int
	maxBytes    int64
	idleTimeout time.Duration
	sleep       func(time.Duration)
	health      *MirrorHealth
}

func downloadWithMirrors(opts mirrorDownloadOptions) (int64, string, error) {
	ctx, client, urls, dst := opts.ctx, opts.client, opts.urls, opts.dst
	retries, maxBytes, idleTimeout := opts.retries, opts.maxBytes, opts.idleTimeout
	sleep, health := opts.sleep, opts.health
	if retries <= 0 {
		retries = defaultRetries
	}
	if idleTimeout <= 0 {
		idleTimeout = defaultIdleTimeout
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	dead := make(map[string]bool)
	last := make(map[string]error)
	order := make([]string, 0, len(urls))

	for round := 1; round <= retries; round++ {
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		chain := health.order(urls)
		attempted := false
		for _, u := range chain {
			if ctx.Err() != nil {
				return 0, "", ctx.Err()
			}
			if u == "" || dead[u] {
				continue
			}
			attempted = true
			if _, ok := last[u]; !ok {
				order = append(order, u)
			}
			size, sha, err := downloadAtomic(atomicDownloadOptions{
				ctx: ctx, client: client, url: u, dst: dst,
				maxBytes: maxBytes, idleTimeout: idleTimeout,
			})
			if err == nil {
				health.noteSuccess(u)
				return size, sha, nil
			}
			if ctx.Err() != nil {
				// Cancellation is not a mirror failure: no health penalty, no retry.
				return 0, "", ctx.Err()
			}
			last[u] = err
			warnf("Warning: %s 镜像失败 %s — %v\n", filepath.Base(dst), u, err)
			health.noteFailure(u, err)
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
			select {
			case <-ctx.Done():
				return 0, "", ctx.Err()
			default:
				sleep(backoffDelay(round))
			}
		}
	}

	parts := make([]string, 0, len(order))
	for _, u := range order {
		parts = append(parts, fmt.Sprintf("%s: %v", u, last[u]))
	}
	return 0, "", fmt.Errorf("全部镜像失败: %s", strings.Join(parts, "; "))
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

// downloadAtomic streams a response into a same-directory .part file while
// computing SHA-256 in the same pass. It returns (size, sha256Hex, error) so the
// caller does not need a second os.Open after rename.
type atomicDownloadOptions struct {
	ctx         context.Context
	client      *http.Client
	url         string
	dst         string
	maxBytes    int64
	idleTimeout time.Duration
}

func downloadAtomic(opts atomicDownloadOptions) (int64, string, error) {
	ctx, client, url, dst := opts.ctx, opts.client, opts.url, opts.dst
	maxBytes, idleTimeout := opts.maxBytes, opts.idleTimeout
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	if idleTimeout <= 0 {
		idleTimeout = defaultIdleTimeout
	}
	// A per-request derived context drives the idle timeout; cancelling it only
	// aborts this body read (and its .part), never the shared resp.Body close.
	reqCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", &fetchError{url: url, err: err, retryable: false}
	}
	req.Header.Set("User-Agent", "msp-dict-build")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		return 0, "", &fetchError{url: url, err: err, retryable: !isRedirectError(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		status := resp.StatusCode
		rateLimited := false
		if status == http.StatusForbidden || status == http.StatusTooManyRequests {
			rateLimited = strings.TrimSpace(resp.Header.Get("Retry-After")) != "" ||
				strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining")) == "0"
		}
		return 0, "", &fetchError{
			url:         url,
			status:      status,
			rateLimited: rateLimited,
			retryable:   status >= 500 || status == http.StatusTooManyRequests || (status == http.StatusForbidden && rateLimited),
		}
	}
	if resp.ContentLength > maxBytes {
		return 0, "", &fetchError{url: url, message: fmt.Sprintf("响应体 %d 字节超过上限 %d", resp.ContentLength, maxBytes), retryable: false}
	}

	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	// idleReader resets a timer on every successful Read; if no byte arrives
	// within idleTimeout it cancels reqCtx, which aborts the in-flight body read.
	timer := time.AfterFunc(idleTimeout, cancel)
	lr := &idleReader{ctx: reqCtx, r: io.LimitReader(resp.Body, maxBytes+1), timer: timer, timeout: idleTimeout}
	n, copyErr := io.Copy(io.MultiWriter(f, h), lr)
	timer.Stop()
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		if reqCtx.Err() != nil {
			// The idle timer cancelled this request's context.
			return 0, "", &fetchError{url: url, message: "响应体读取空闲超时", retryable: true}
		}
		return 0, "", &fetchError{url: url, err: copyErr, retryable: true}
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return 0, "", &fetchError{url: url, err: closeErr, retryable: false}
	}
	if n > maxBytes {
		_ = os.Remove(part)
		return 0, "", &fetchError{url: url, message: fmt.Sprintf("响应体超过上限 %d 字节", maxBytes), retryable: false}
	}
	if n == 0 {
		_ = os.Remove(part)
		return 0, "", &fetchError{url: url, message: "empty response", retryable: true}
	}
	if err := os.Rename(part, dst); err != nil {
		_ = os.Remove(part)
		return 0, "", &fetchError{url: url, err: err, retryable: false}
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// idleReader wraps a reader with an idle timeout. Every successful read that
// returns bytes resets the timer; if no byte arrives within the timeout the
// supplied context is cancelled, which aborts the in-flight body read.
type idleReader struct {
	ctx     context.Context
	r       io.Reader
	timer   *time.Timer
	timeout time.Duration
}

func (ir *idleReader) Read(p []byte) (int, error) {
	n, err := ir.r.Read(p)
	if n > 0 {
		ir.timer.Reset(ir.timeout)
	}
	return n, err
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
