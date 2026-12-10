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

	t.Run("ac_b04_manifest_schema_force_and_api_fallback", func(t *testing.T) {
		for _, apiStatus := range []int{403, 500} {
			cacheDir := t.TempDir()
			var fallbackHits atomic.Int32
			client := &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					u := r.URL.String()
					if strings.HasPrefix(u, "https://api.github.com/") {
						return httpResp(apiStatus, "api error"), nil
					}
					if strings.Contains(u, "releases/download/") {
						fallbackHits.Add(1)
					}
					return httpResp(200, "中国\tzhong guo\t100\n"), nil
				}),
			}
			if err := DownloadSources(DownloadOptions{CacheDir: cacheDir, Retries: 1, Client: client}); err != nil {
				t.Fatalf("apiStatus=%d DownloadSources failed: %v", apiStatus, err)
			}
			if fallbackHits.Load() < 2 {
				t.Fatalf("apiStatus=%d expected FallbackURL hits >= 2, got %d", apiStatus, fallbackHits.Load())
			}

			manifestPath := filepath.Join(cacheDir, "manifest.json")
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatalf("read manifest.json failed: %v", err)
			}
			var man struct {
				UpdatedAt string `json:"updated_at"`
				Files     map[string]struct {
					URL    string `json:"url"`
					SHA256 string `json:"sha256"`
					Size   int64  `json:"size"`
					Kind   string `json:"kind"`
				} `json:"files"`
			}
			if err := json.Unmarshal(raw, &man); err != nil {
				t.Fatalf("unmarshal manifest.json failed: %v", err)
			}
			if man.UpdatedAt == "" || len(man.Files) < len(BaseFiles)+len(ExtendedSources) {
				t.Fatalf("unexpected manifest schema: updated_at=%q files=%d", man.UpdatedAt, len(man.Files))
			}
			if extEntry, ok := man.Files["ext-moegirl.dict.yaml"]; !ok || extEntry.Kind != "extended" || len(extEntry.SHA256) != 64 || extEntry.Size == 0 {
				t.Fatalf("unexpected ext manifest entry: %+v (ok=%v)", extEntry, ok)
			}

			// Warm skip (Force=false) must NOT overwrite manifest.json
			sentinel := `{"sentinel":true}`
			if err := os.WriteFile(manifestPath, []byte(sentinel), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := DownloadSources(DownloadOptions{CacheDir: cacheDir, Force: false, Retries: 1, Client: client}); err != nil {
				t.Fatalf("warm skip failed: %v", err)
			}
			afterSkip, _ := os.ReadFile(manifestPath)
			if string(afterSkip) != sentinel {
				t.Fatalf("warm skip must not overwrite manifest.json, got %s", string(afterSkip))
			}

			// Force=true must re-download and overwrite manifest.json
			if err := DownloadSources(DownloadOptions{CacheDir: cacheDir, Force: true, Retries: 1, Client: client}); err != nil {
				t.Fatalf("Force=true failed: %v", err)
			}
			afterForce, _ := os.ReadFile(manifestPath)
			if string(afterForce) == sentinel {
				t.Fatal("Force=true must overwrite manifest.json")
			}
		}
	})
}
