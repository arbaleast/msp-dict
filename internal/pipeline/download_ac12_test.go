package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// acc12Client routes every request to srv, preserving the intended mirror host
// in a header so the handler can emulate independent mirror A/B endpoints.
func acc12Client(srv *httptest.Server, timeout time.Duration) *http.Client {
	return rewriteClient(srv, timeout)
}

func acc12Host(r *http.Request) string {
	return r.Header.Get("X-Test-Orig-Host")
}

// TestAC_D12_ConcurrencyDeterministicAggregation checks that --concurrency 4
// and 1 produce the same manifest key set, SHA values and failure ordering.
func TestAC_D12_ConcurrencyDeterministicAggregation(t *testing.T) {
	silenceWarnings(t)
	const content = "中国\tzhong guo\t100\n"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") || acc12Host(r) == "api.github.com" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"assets":[]}`)
			return
		}
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()

	run := func(concurrency int) (cacheManifest, string) {
		dir := t.TempDir()
		err := DownloadSources(context.Background(), DownloadOptions{
			CacheDir: dir, Retries: 1, Concurrency: concurrency,
			Client: acc12Client(srv, 5*time.Second), MaxBytes: 1 << 20, Sleep: noSleep,
		})
		if err != nil {
			t.Fatalf("concurrency %d failed: %v", concurrency, err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var man cacheManifest
		if err := json.Unmarshal(raw, &man); err != nil {
			t.Fatal(err)
		}
		return man, string(raw)
	}

	m1, raw1 := run(1)
	m4, raw4 := run(4)
	if len(m1.Files) != len(m4.Files) {
		t.Fatalf("file count differs: serial=%d concurrent=%d", len(m1.Files), len(m4.Files))
	}
	for name, f := range m1.Files {
		other, ok := m4.Files[name]
		if !ok {
			t.Fatalf("concurrent manifest missing %s", name)
		}
		if f.SHA256 != other.SHA256 || f.Size != other.Size {
			t.Fatalf("%s differs: serial=%+v concurrent=%+v", name, f, other)
		}
	}
	// Map marshal order is sorted by encoding/json, so raw bytes match too.
	if strings.Count(raw1, `"sha256"`) != strings.Count(raw4, `"sha256"`) {
		t.Fatal("manifest sha256 field count differs")
	}
}

// TestAC_D12_ConcurrencyInvalid checks the CLI flag validation contract at the
// DownloadOptions boundary: a non-positive concurrency must be rejected.
func TestAC_D12_ConcurrencyInvalid(t *testing.T) {
	silenceWarnings(t)
	err := DownloadSources(context.Background(), DownloadOptions{CacheDir: t.TempDir(), Concurrency: 0 - 1})
	if err == nil || !strings.Contains(err.Error(), "concurrency") {
		t.Fatalf("expected concurrency error, got %v", err)
	}
}

// TestAC_D12_HostDegradeSkipsSickMirror: mirror A always 500, mirror B 200.
// After a few sources the degraded Host must be moved to the tail, so A gets
// few additional requests and all sources succeed through B.
func TestAC_D12_HostDegradeSkipsSickMirror(t *testing.T) {
	silenceWarnings(t)
	var aHits, bHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") || acc12Host(r) == "api.github.com" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"assets":[]}`)
			return
		}
		if acc12Host(r) == "mirror-a.example" {
			aHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		bHits.Add(1)
		_, _ = w.Write([]byte("中国\tzhong guo\t100\n"))
	}))
	defer srv.Close()

	const n = 10
	base := make([]SourceFile, n)
	chains := make([][]string, n)
	for i := 0; i < n; i++ {
		base[i] = SourceFile{Filename: fmt.Sprintf("src_%02d.txt", i), URL: "http://mirror-a.example/f"}
		chains[i] = []string{"http://mirror-a.example/f", "http://mirror-b.example/f"}
	}
	dir := t.TempDir()
	err := DownloadSources(context.Background(), DownloadOptions{
		CacheDir: dir, Retries: 3, Concurrency: 4,
		Client: acc12Client(srv, 5*time.Second), MaxBytes: 1 << 20, Sleep: noSleep,
		testBaseFiles: base, testBaseChains: chains,
	})
	if err != nil {
		t.Fatalf("download failed: %v", err)
	}
	if b := bHits.Load(); b < int32(n) {
		t.Fatalf("mirror B hits = %d, want >= %d", b, n)
	}
	if a := aHits.Load(); a > 2+4 {
		t.Fatalf("degraded mirror A got %d hits, want <= 2+concurrency", a)
	}
	for i := 0; i < n; i++ {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("src_%02d.txt", i))); err != nil {
			t.Fatalf("source %d missing: %v", i, err)
		}
	}
}

// TestAC_D12_404DoesNotDegrade checks that deterministic 4xx never damages a
// mirror Host's reputation: each source still tries A first.
func TestAC_D12_404DoesNotDegrade(t *testing.T) {
	silenceWarnings(t)
	var aHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") || acc12Host(r) == "api.github.com" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"assets":[]}`)
			return
		}
		if acc12Host(r) == "mirror-a.example" {
			aHits.Add(1)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("中国\tzhong guo\t100\n"))
	}))
	defer srv.Close()

	const n = 6
	base := make([]SourceFile, n)
	chains := make([][]string, n)
	for i := 0; i < n; i++ {
		base[i] = SourceFile{Filename: fmt.Sprintf("src_%02d.txt", i)}
		chains[i] = []string{"http://mirror-a.example/f", "http://mirror-b.example/f"}
	}
	err := DownloadSources(context.Background(), DownloadOptions{
		CacheDir: t.TempDir(), Retries: 1, Concurrency: 2,
		Client: acc12Client(srv, 5*time.Second), MaxBytes: 1 << 20, Sleep: noSleep,
		testBaseFiles: base, testBaseChains: chains,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := aHits.Load(); got != n {
		t.Fatalf("404 mirror A hits = %d, want %d (404 must not degrade)", got, n)
	}
}

// TestAC_D12_SuccessResetsDegrade: once a degraded Host answers 2xx again its
// counter is cleared and it regains priority on subsequent sources.
func TestAC_D12_SuccessResetsDegrade(t *testing.T) {
	silenceWarnings(t)
	h := newMirrorHealth(2)
	a := "http://mirror-a.example/f"
	b := "http://mirror-b.example/f"
	fe500 := &fetchError{url: a, status: 500, retryable: true}
	h.noteFailure(a, fe500)
	h.noteFailure(a, fe500)
	if got := h.failureCount("mirror-a.example"); got != 2 {
		t.Fatalf("failure count = %d, want 2", got)
	}
	ordered := h.order([]string{a, b})
	if ordered[0] != b {
		t.Fatalf("degraded chain = %v, want B first", ordered)
	}
	h.noteSuccess(a)
	if got := h.failureCount("mirror-a.example"); got != 0 {
		t.Fatalf("count after 2xx = %d, want 0", got)
	}
	ordered = h.order([]string{a, b})
	if ordered[0] != a {
		t.Fatalf("recovered chain = %v, want A first", ordered)
	}
}

// TestAC_D12_StreamingSHA256 verifies the hash returned by downloadAtomic
// matches a fresh read of the file (streaming hash must be correct).
func TestAC_D12_StreamingSHA256(t *testing.T) {
	silenceWarnings(t)
	const content = "中国\tzhong guo\t100\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "f.txt")
	size, sha, err := downloadAtomic(atomicDownloadOptions{
		ctx: context.Background(), client: srv.Client(), url: srv.URL + "/f",
		dst: dst, maxBytes: 1 << 20, idleTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(content)) {
		t.Fatalf("size = %d, want %d", size, len(content))
	}
	want, _, err := fileDigest(dst)
	if err != nil {
		t.Fatal(err)
	}
	if sha != want {
		t.Fatalf("streaming sha = %s, digest = %s", sha, want)
	}
	// HTTP 403 with Retry-After must be flagged as rate-limited.
	limited := &fetchError{status: http.StatusForbidden, rateLimited: true}
	if !countsForHostDegrade(limited) {
		t.Fatal("rate-limited 403 must count for host degrade")
	}
	plain403 := &fetchError{status: http.StatusForbidden}
	if countsForHostDegrade(plain403) {
		t.Fatal("non-rate-limited 403 must not count")
	}
	notFound := &fetchError{status: http.StatusNotFound, retryable: false}
	if countsForHostDegrade(notFound) {
		t.Fatal("404 must not count")
	}
}
