package pipeline

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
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

func TestDownloadSourcesOffline(t *testing.T) {
	t.Run("mirror_fallback_and_cache_hit", func(t *testing.T) {
		cacheDir := t.TempDir()
		var cdnHits atomic.Int32
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				u := r.URL.String()
				if strings.HasPrefix(u, "https://api.github.com/") {
					return httpResp(200, `{"assets":[{"name":"moegirl.dict.yaml","browser_download_url":"https://example.com/moegirl.dict.yaml"}]}`), nil
				}
				if strings.Contains(u, "cdn.jsdelivr.net") {
					cdnHits.Add(1)
					return httpResp(500, "upstream error"), nil
				}
				return httpResp(200, "中国\tzhong guo\t100\n"), nil
			}),
		}

		err := DownloadSources(DownloadOptions{
			CacheDir: cacheDir,
			Retries:  1,
			Client:   client,
		})
		if err != nil {
			t.Fatalf("DownloadSources failed: %v", err)
		}
		if cdnHits.Load() == 0 {
			t.Fatal("expected primary CDN to be tried first")
		}
		if _, err := os.Stat(filepath.Join(cacheDir, "manifest.json")); err != nil {
			t.Fatalf("manifest.json missing: %v", err)
		}
		// Ensure no leftover .part files
		parts, _ := filepath.Glob(filepath.Join(cacheDir, "*.part"))
		if len(parts) > 0 {
			t.Fatalf("leftover .part files: %v", parts)
		}

		// Second run with Force=false should hit cache and make 0 HTTP calls
		var secondHits atomic.Int32
		client2 := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				secondHits.Add(1)
				return httpResp(500, "should not be called"), nil
			}),
		}
		if err := DownloadSources(DownloadOptions{CacheDir: cacheDir, Retries: 1, Client: client2}); err != nil {
			t.Fatalf("cached DownloadSources failed: %v", err)
		}
		if secondHits.Load() != 0 {
			t.Errorf("expected 0 HTTP calls on warm cache, got %d", secondHits.Load())
		}
	})

	t.Run("all_mirrors_fail_and_part_cleanup", func(t *testing.T) {
		cacheDir := t.TempDir()
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return httpResp(502, "bad gateway"), nil
			}),
		}
		err := DownloadSources(DownloadOptions{
			CacheDir: cacheDir,
			Retries:  1,
			Client:   client,
		})
		if err == nil {
			t.Fatal("expected error when all mirrors fail")
		}
		parts, _ := filepath.Glob(filepath.Join(cacheDir, "*.part"))
		if len(parts) > 0 {
			t.Fatalf("leftover .part files after failure: %v", parts)
		}
	})

	t.Run("strict_ext_vs_non_strict_ext", func(t *testing.T) {
		baseOnlyClient := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				u := r.URL.String()
				if strings.Contains(u, "ext-") || strings.Contains(u, "moegirl") || strings.Contains(u, "zhwiki") || strings.Contains(u, "github.com") {
					return httpResp(404, "not found"), nil
				}
				return httpResp(200, "中国\tzhong guo\t100\n"), nil
			}),
		}

		dir1 := t.TempDir()
		if err := DownloadSources(DownloadOptions{CacheDir: dir1, Retries: 1, StrictExt: false, Client: baseOnlyClient}); err != nil {
			t.Fatalf("non-strict ext failure should not fail DownloadSources: %v", err)
		}

		dir2 := t.TempDir()
		if err := DownloadSources(DownloadOptions{CacheDir: dir2, Retries: 1, StrictExt: true, Client: baseOnlyClient}); err == nil {
			t.Fatal("strict-ext failure should fail DownloadSources")
		}
	})

	t.Run("empty_response_body_rejected_and_part_removed", func(t *testing.T) {
		dst := filepath.Join(t.TempDir(), "file.txt")
		client := &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(nil))}, nil
			}),
		}
		if err := downloadAtomic(client, "https://example.com/empty", dst); err == nil {
			t.Fatal("expected error for empty body")
		}
		if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
			t.Fatalf("expected .part to be removed")
		}
	})

	_ = json.Marshal // keep import if needed
}
