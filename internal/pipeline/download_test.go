package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func silenceWarnings(t *testing.T) {
	t.Helper()
	old := warnWriter
	warnWriter = io.Discard
	t.Cleanup(func() { warnWriter = old })
}

func noSleep(time.Duration) {}

// rewriteClient sends every request to the test server while preserving path and headers.
func rewriteClient(srv *httptest.Server, timeout time.Duration) *http.Client {
	target, _ := url.Parse(srv.URL)
	base := &http.Transport{}
	return &http.Client{
		Timeout: timeout,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			clone := r.Clone(r.Context())
			u := *r.URL
			u.Scheme = target.Scheme
			u.Host = target.Host
			clone.URL = &u
			clone.Host = ""
			clone.Header.Set("X-Test-Orig-Host", r.URL.Host)
			return base.RoundTrip(clone)
		}),
	}
}

func TestMirrorURLsTable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "cdn_jsdelivr",
			in:   "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml",
			want: []string{
				"https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml",
				"https://fastly.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml",
				"https://raw.githubusercontent.com/iDvel/rime-ice/main/cn_dicts/base.dict.yaml",
			},
		},
		{
			name: "raw_github",
			in:   "https://raw.githubusercontent.com/gaboolic/rime-frost/master/luna_pinyin.dict.yaml",
			want: []string{
				"https://raw.githubusercontent.com/gaboolic/rime-frost/master/luna_pinyin.dict.yaml",
				"https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/luna_pinyin.dict.yaml",
				"https://fastly.jsdelivr.net/gh/gaboolic/rime-frost@master/luna_pinyin.dict.yaml",
			},
		},
		{
			name: "other_url",
			in:   "https://example.com/file.txt",
			want: []string{"https://example.com/file.txt"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MirrorURLs(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("len = %d, want %d: %v", len(got), len(tc.want), got)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("idx %d: got %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestBackoffDelayRanges(t *testing.T) {
	cases := []struct {
		round int
		min   time.Duration
		max   time.Duration
	}{
		{1, 800 * time.Millisecond, 1200 * time.Millisecond},
		{2, 1600 * time.Millisecond, 2400 * time.Millisecond},
		{5, 12800 * time.Millisecond, 19200 * time.Millisecond},
		{10, 24 * time.Second, 36 * time.Second},
	}
	for _, tc := range cases {
		got := backoffDelay(tc.round)
		if got < tc.min || got > tc.max {
			t.Errorf("round %d: %v outside [%v,%v]", tc.round, got, tc.min, tc.max)
		}
	}
}

func TestHTTPClientRedirectLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n int
		fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/"), "%d", &n)
		if n < 6 {
			http.Redirect(w, r, fmt.Sprintf("/%d", n+1), http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	client := newHTTPClient(5 * time.Second)
	resp, err := client.Get(srv.URL + "/0")
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected redirect limit error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "redirect") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDownloadRetryClassification(t *testing.T) {
	silenceWarnings(t)
	cases := []struct {
		name      string
		path      string
		status    int
		wantCalls int32
		wantErr   bool
	}{
		{name: "404_not_retried", path: "/404", status: 404, wantCalls: 1, wantErr: true},
		{name: "500_retried", path: "/500", status: 500, wantCalls: 3, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			var sleeps atomic.Int32
			dst := filepath.Join(t.TempDir(), "f.txt")
			_, _, err := downloadWithMirrors(mirrorDownloadOptions{
				ctx: context.Background(), client: srv.Client(),
				urls: []string{srv.URL + tc.path}, dst: dst,
				retries: 3, maxBytes: 1 << 20, idleTimeout: 30 * time.Second,
				sleep: func(time.Duration) { sleeps.Add(1) },
			})
			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr=%v", err, tc.wantErr)
			}
			if got := calls.Load(); got != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", got, tc.wantCalls)
			}
			if !tc.wantErr && sleeps.Load() != 0 {
				t.Fatalf("unexpected sleeps: %d", sleeps.Load())
			}
			if tc.wantErr && tc.status == 500 && sleeps.Load() != 2 {
				t.Fatalf("sleeps = %d, want 2", sleeps.Load())
			}
		})
	}

	t.Run("429_then_success", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte("中国\tzhong guo\t100\n"))
		}))
		defer srv.Close()
		dst := filepath.Join(t.TempDir(), "f.txt")
		_, _, err := downloadWithMirrors(mirrorDownloadOptions{
			ctx: context.Background(), client: srv.Client(),
			urls: []string{srv.URL + "/f"}, dst: dst,
			retries: 3, maxBytes: 1 << 20, idleTimeout: 30 * time.Second, sleep: noSleep,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if calls.Load() != 2 {
			t.Fatalf("calls = %d, want 2", calls.Load())
		}
	})
}

func TestDownloadTimeoutRetries(t *testing.T) {
	silenceWarnings(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(150 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer srv.Close()

	client := &http.Client{Timeout: 40 * time.Millisecond}
	dst := filepath.Join(t.TempDir(), "f.txt")
	_, _, err := downloadWithMirrors(mirrorDownloadOptions{
		ctx: context.Background(), client: client,
		urls: []string{srv.URL + "/slow"}, dst: dst,
		retries: 2, maxBytes: 1 << 20, idleTimeout: 30 * time.Second, sleep: noSleep,
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestDownloadMaxBytes(t *testing.T) {
	silenceWarnings(t)
	t.Run("content_length_exceeds", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte("x"), 64))
		}))
		defer srv.Close()
		dst := filepath.Join(t.TempDir(), "f.txt")
		_, _, err := downloadAtomic(atomicDownloadOptions{
			ctx: context.Background(), client: srv.Client(), url: srv.URL + "/big",
			dst: dst, maxBytes: 16, idleTimeout: 30 * time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "上限") {
			t.Fatalf("expected size-limit error, got %v", err)
		}
		if _, statErr := os.Stat(dst + ".part"); !os.IsNotExist(statErr) {
			t.Fatal("expected .part to be removed")
		}
		if _, statErr := os.Stat(dst); !os.IsNotExist(statErr) {
			t.Fatal("expected dst not to exist")
		}
	})

	t.Run("chunked_exceeds", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(bytes.Repeat([]byte("x"), 16))
			w.(http.Flusher).Flush()
			_, _ = w.Write(bytes.Repeat([]byte("y"), 48))
		}))
		defer srv.Close()
		dst := filepath.Join(t.TempDir(), "f.txt")
		_, _, err := downloadAtomic(atomicDownloadOptions{
			ctx: context.Background(), client: srv.Client(), url: srv.URL + "/chunked",
			dst: dst, maxBytes: 16, idleTimeout: 30 * time.Second,
		})
		if err == nil || !strings.Contains(err.Error(), "超过上限") {
			t.Fatalf("expected size-limit error, got %v", err)
		}
		if _, statErr := os.Stat(dst + ".part"); !os.IsNotExist(statErr) {
			t.Fatal("expected .part to be removed")
		}
	})
}

func TestEmptyResponseBodyRejectedAndPartRemoved(t *testing.T) {
	silenceWarnings(t)
	dst := filepath.Join(t.TempDir(), "file.txt")
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(nil))}, nil
		}),
	}
	if _, _, err := downloadAtomic(atomicDownloadOptions{
		ctx: context.Background(), client: client, url: "https://example.com/empty",
		dst: dst, maxBytes: 1 << 20, idleTimeout: 30 * time.Second,
	}); err == nil {
		t.Fatal("expected error for empty body")
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Fatalf("expected .part to be removed")
	}
}

func TestCacheSHA256HitTamperAndMissingRecord(t *testing.T) {
	silenceWarnings(t)
	const content = "中国\tzhong guo\t100\n"
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	client := rewriteClient(srv, 5*time.Second)
	opts := DownloadOptions{CacheDir: cacheDir, Retries: 1, Client: client, MaxBytes: 1 << 20, Sleep: noSleep}

	if err := DownloadSources(context.Background(), opts); err != nil {
		t.Fatalf("cold download failed: %v", err)
	}
	if calls.Load() == 0 {
		t.Fatal("expected cold download to hit network")
	}

	manifestPath := filepath.Join(cacheDir, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var man cacheManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if man.Format != manifestFormat || man.Partial {
		t.Fatalf("unexpected manifest header: %+v", man)
	}
	if _, ok := man.Files["rime-ice_base.txt"]; !ok {
		t.Fatal("manifest missing base entry")
	}

	// Warm cache: SHA matches, zero HTTP calls.
	calls.Store(0)
	if err := DownloadSources(context.Background(), opts); err != nil {
		t.Fatalf("warm run failed: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("warm cache made %d HTTP calls", calls.Load())
	}

	// --force bypasses the SHA check and re-downloads everything.
	forced := opts
	forced.Force = true
	calls.Store(0)
	if err := DownloadSources(context.Background(), forced); err != nil {
		t.Fatalf("force run failed: %v", err)
	}
	if calls.Load() == 0 {
		t.Fatal("--force must re-download")
	}
	calls.Store(0)

	// Tamper with the same byte length: SHA mismatch must trigger re-download.
	tampered := filepath.Join(cacheDir, "rime-ice_base.txt")
	if err := os.WriteFile(tampered, bytes.Repeat([]byte("x"), len(content)), 0o644); err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	if err := DownloadSources(context.Background(), opts); err != nil {
		t.Fatalf("tamper run failed: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("tamper run calls = %d, want 1", calls.Load())
	}
	restored, _ := os.ReadFile(tampered)
	if string(restored) != content {
		t.Fatal("tampered file was not restored")
	}

	// Missing manifest record is untrusted too.
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatal(err)
	}
	delete(man.Files, "rime-frost_media.txt")
	trimmed, _ := json.Marshal(man)
	if err := os.WriteFile(manifestPath, trimmed, 0o644); err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	if err := DownloadSources(context.Background(), opts); err != nil {
		t.Fatalf("missing-record run failed: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("missing-record calls = %d, want 1", calls.Load())
	}
}

func TestManifestPartialOnBaseFailure(t *testing.T) {
	silenceWarnings(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repos/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "rime-ice") && strings.HasSuffix(r.URL.Path, "8105.dict.yaml"):
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte("中国\tzhong guo\t100\n"))
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	opts := DownloadOptions{
		CacheDir: cacheDir,
		Retries:  1,
		Client:   rewriteClient(srv, 5*time.Second),
		MaxBytes: 1 << 20,
		Sleep:    noSleep,
	}
	err := DownloadSources(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "基础源下载失败") {
		t.Fatalf("expected base failure, got %v", err)
	}

	raw, readErr := os.ReadFile(filepath.Join(cacheDir, "manifest.json"))
	if readErr != nil {
		t.Fatalf("manifest not written on partial failure: %v", readErr)
	}
	var man cacheManifest
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatalf("manifest invalid: %v", err)
	}
	if !man.Partial {
		t.Fatal("manifest.partial must be true")
	}
	if _, ok := man.Files["rime-ice_8105.txt"]; ok {
		t.Fatal("failed source must not appear in manifest")
	}
	if _, ok := man.Files["rime-ice_base.txt"]; !ok {
		t.Fatal("successful source missing from manifest")
	}
	if _, statErr := os.Stat(filepath.Join(cacheDir, "manifest.json.tmp")); !os.IsNotExist(statErr) {
		t.Fatal("manifest temp file left behind")
	}
}

func TestStrictExtVsNonStrictExt(t *testing.T) {
	silenceWarnings(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repos/"):
			w.WriteHeader(http.StatusInternalServerError)
		case strings.Contains(r.URL.Path, "/releases/"):
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte("中国\tzhong guo\t100\n"))
		}
	}))
	defer srv.Close()

	newOpts := func(strict bool) DownloadOptions {
		return DownloadOptions{
			CacheDir:  t.TempDir(),
			Retries:   1,
			StrictExt: strict,
			Client:    rewriteClient(srv, 5*time.Second),
			MaxBytes:  1 << 20,
			Sleep:     noSleep,
		}
	}
	if err := DownloadSources(context.Background(), newOpts(false)); err != nil {
		t.Fatalf("non-strict ext failure must not fail: %v", err)
	}
	if err := DownloadSources(context.Background(), newOpts(true)); err == nil {
		t.Fatal("strict-ext must fail")
	}
}

func TestResolveExtendedURLTokenAndRateLimit(t *testing.T) {
	silenceWarnings(t)
	var srv *httptest.Server
	var auth atomic.Value
	var rateLimited atomic.Bool
	var rateCall atomic.Int32
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			auth.Store(r.Header.Get("Authorization"))
			if rateLimited.Load() {
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"assets":[{"name":"moegirl.dict.yaml","browser_download_url":"%s/asset"}]}`, srv.URL)
			return
		}
		_, _ = w.Write([]byte("asset"))
	}))
	defer srv.Close()

	oldBase := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = oldBase })

	ext := ExtendedSource{
		Filename:    "ext-moegirl.dict.yaml",
		Repo:        "outloudvi/mw2fcitx",
		Matcher:     func(name string) bool { return name == "moegirl.dict.yaml" },
		FallbackURL: srv.URL + "/fallback",
	}

	t.Run("GITHUB_TOKEN", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "tok-a")
		t.Setenv("GH_TOKEN", "")
		if got := resolveExtendedURL(context.Background(), srv.Client(), ext, noSleep); got != srv.URL+"/asset" {
			t.Fatalf("resolved = %q", got)
		}
		if got, _ := auth.Load().(string); got != "Bearer tok-a" {
			t.Fatalf("Authorization = %q", got)
		}
	})

	t.Run("GH_TOKEN_fallback", func(t *testing.T) {
		t.Setenv("GITHUB_TOKEN", "")
		t.Setenv("GH_TOKEN", "tok-b")
		_ = resolveExtendedURL(context.Background(), srv.Client(), ext, noSleep)
		if got, _ := auth.Load().(string); got != "Bearer tok-b" {
			t.Fatalf("Authorization = %q", got)
		}
	})

	t.Run("403_rate_limit_falls_back", func(t *testing.T) {
		rateLimited.Store(true)
		rateCall.Store(0)
		var slept atomic.Int64
		got := resolveExtendedURL(context.Background(), srv.Client(), ext, func(d time.Duration) {
			rateCall.Add(1)
			slept.Store(int64(d))
		})
		if got != ext.FallbackURL {
			t.Fatalf("resolved = %q, want fallback", got)
		}
		if rateCall.Load() != 1 || time.Duration(slept.Load()) != 2*time.Second {
			t.Fatalf("Retry-After not honored: calls=%d sleep=%v", rateCall.Load(), time.Duration(slept.Load()))
		}
	})
}

func TestDownloadSourcesMirrorFallbackAndNoPart(t *testing.T) {
	silenceWarnings(t)
	var cdnHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/repos/"):
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"assets":[]}`)
		case r.Header.Get("X-Test-Orig-Host") == "cdn.jsdelivr.net":
			cdnHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			_, _ = w.Write([]byte("中国\tzhong guo\t100\n"))
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	err := DownloadSources(context.Background(), DownloadOptions{
		CacheDir: cacheDir,
		Retries:  1,
		Client:   rewriteClient(srv, 5*time.Second),
		MaxBytes: 1 << 20,
		Sleep:    noSleep,
	})
	if err != nil {
		t.Fatalf("DownloadSources failed: %v", err)
	}
	if cdnHits.Load() == 0 {
		t.Fatal("expected primary CDN to be tried first")
	}
	parts, _ := filepath.Glob(filepath.Join(cacheDir, "*.part"))
	if len(parts) > 0 {
		t.Fatalf("leftover .part files: %v", parts)
	}
}
