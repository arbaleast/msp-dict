// Package pipeline implements source downloading, dictionary merging,
// tiered DAT release building, README updating, and release note generation.
package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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
		Filename:    "ext-zhwiki.dict.yaml",
		Repo:        "felixonmars/fcitx5-pinyin-zhwiki",
		Matcher:     func(name string) bool { return strings.HasPrefix(name, "zhwiki-") && strings.HasSuffix(name, ".dict.yaml") },
		FallbackURL: "https://github.com/felixonmars/fcitx5-pinyin-zhwiki/releases/download/0.3.1/zhwiki-20261018.dict.yaml",
	},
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

// DownloadOptions configures DownloadSources.
type DownloadOptions struct {
	CacheDir  string
	Force     bool
	Retries   int
	StrictExt bool
	Client    *http.Client
}

// DownloadSources fetches base and extended sources into opts.CacheDir with atomic .part writes.
func DownloadSources(opts DownloadOptions) error {
	if opts.CacheDir == "" {
		opts.CacheDir = ".cache"
	}
	if opts.Retries <= 0 {
		opts.Retries = 3
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: 60 * time.Second}
	}
	if err := os.MkdirAll(opts.CacheDir, 0o755); err != nil {
		return err
	}

	var failures []string
	manifest := make(map[string]any)

	for _, sf := range BaseFiles {
		dst := filepath.Join(opts.CacheDir, sf.Filename)
		if !opts.Force {
			if info, err := os.Stat(dst); err == nil && info.Size() > 0 {
				continue
			}
		}
		if err := downloadWithMirrors(opts.Client, MirrorURLs(sf.URL), dst, opts.Retries); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", sf.Filename, err))
			continue
		}
		if sha, size, err := fileDigest(dst); err == nil {
			manifest[sf.Filename] = map[string]any{"url": sf.URL, "sha256": sha, "size": size}
		}
	}

	if len(failures) > 0 {
		return fmt.Errorf("基础源下载失败 (%d 个):\n  %s", len(failures), strings.Join(failures, "\n  "))
	}

	for _, ext := range ExtendedSources {
		dst := filepath.Join(opts.CacheDir, ext.Filename)
		if !opts.Force {
			if info, err := os.Stat(dst); err == nil && info.Size() > 0 {
				continue
			}
		}
		url := resolveExtendedURL(opts.Client, ext)
		if err := downloadWithMirrors(opts.Client, []string{url, ext.FallbackURL}, dst, opts.Retries); err != nil {
			if opts.StrictExt {
				return fmt.Errorf("扩展源 %s 下载失败: %w", ext.Filename, err)
			}
			fmt.Fprintf(os.Stderr, "Warning: 扩展源 %s 下载失败（已降级跳过）: %v\n", ext.Filename, err)
			continue
		}
		if sha, size, err := fileDigest(dst); err == nil {
			manifest[ext.Filename] = map[string]any{"url": url, "sha256": sha, "size": size, "kind": "extended"}
		}
	}

	if len(manifest) > 0 {
		b, _ := json.MarshalIndent(map[string]any{
			"updated_at": time.Now().UTC().Format(time.RFC3339),
			"files":      manifest,
		}, "", "  ")
		_ = os.WriteFile(filepath.Join(opts.CacheDir, "manifest.json"), b, 0o644)
	}
	return nil
}

func resolveExtendedURL(client *http.Client, ext ExtendedSource) string {
	api := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", ext.Repo)
	req, err := http.NewRequest(http.MethodGet, api, nil)
	if err != nil {
		return ext.FallbackURL
	}
	req.Header.Set("User-Agent", "msp-dict-build")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return ext.FallbackURL
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ext.FallbackURL
	}
	var payload struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return ext.FallbackURL
	}
	for _, a := range payload.Assets {
		if ext.Matcher(a.Name) && a.BrowserDownloadURL != "" {
			return a.BrowserDownloadURL
		}
	}
	return ext.FallbackURL
}

func downloadWithMirrors(client *http.Client, urls []string, dst string, retries int) error {
	var lastErr error
	for attempt := 0; attempt < retries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
		for _, u := range urls {
			if u == "" {
				continue
			}
			if err := downloadAtomic(client, u, dst); err != nil {
				lastErr = err
				continue
			}
			return nil
		}
	}
	return lastErr
}

func downloadAtomic(client *http.Client, url, dst string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "msp-dict-build")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}

	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return closeErr
	}
	if n == 0 {
		_ = os.Remove(part)
		return fmt.Errorf("empty response from %s", url)
	}
	return os.Rename(part, dst)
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
