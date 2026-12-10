// Package fetchers implements online phrase fetchers using pure Go net/http.
package fetchers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// FetchedWord represents a crawled phrase candidate.
type FetchedWord struct {
	Word   string `json:"word"`
	Pinyin string `json:"pinyin,omitempty"`
	Freq   int    `json:"freq"`
	Source string `json:"source"`
}

// Fetcher fetches trending or domain-specific phrases from an online source.
type Fetcher interface {
	Name() string
	Description() string
	Fetch(client *http.Client, limit int) ([]FetchedWord, error)
}

// Registry returns all built-in fetchers keyed by name.
func Registry() map[string]Fetcher {
	list := []Fetcher{
		&WikipediaFetcher{},
		&MoegirlFetcher{},
		&GitHubFetcher{},
		&BilibiliFetcher{},
		&ZhihuFetcher{},
		&SogouFetcher{},
		&WikidataFetcher{},
	}
	m := make(map[string]Fetcher, len(list))
	for _, f := range list {
		m[f.Name()] = f
	}
	return m
}

func defaultClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

func httpGetJSON(client *http.Client, rawURL string, headers map[string]string, dst any) error {
	if client == nil {
		client = defaultClient()
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "msp-dict-crawler/1.0")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func httpGetText(client *http.Client, rawURL string) (string, error) {
	if client == nil {
		client = defaultClient()
	}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "msp-dict-crawler/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

// WikipediaFetcher fetches Chinese Wikipedia recent/popular titles via MediaWiki API.
type WikipediaFetcher struct{}

func (f *WikipediaFetcher) Name() string        { return "wikipedia" }
func (f *WikipediaFetcher) Description() string { return "中文维基百科热门词条" }
func (f *WikipediaFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	if limit <= 0 {
		limit = 200
	}
	u := fmt.Sprintf("https://zh.wikipedia.org/w/api.php?action=query&list=mostviewed&pvimlimit=%d&format=json", limit)
	var payload struct {
		Query struct {
			Mostviewed []struct {
				Title string `json:"title"`
				Count int    `json:"count"`
			} `json:"mostviewed"`
		} `json:"query"`
	}
	if err := httpGetJSON(client, u, nil, &payload); err != nil {
		return nil, err
	}
	var out []FetchedWord
	for _, item := range payload.Query.Mostviewed {
		title := strings.TrimSpace(item.Title)
		if title == "" || strings.Contains(title, ":") {
			continue
		}
		out = append(out, FetchedWord{Word: title, Freq: item.Count, Source: f.Name()})
	}
	return out, nil
}

// MoegirlFetcher fetches ACG/subculture entries from Moegirlpedia API.
type MoegirlFetcher struct{}

func (f *MoegirlFetcher) Name() string        { return "moegirl" }
func (f *MoegirlFetcher) Description() string { return "萌娘百科 ACG 词条" }
func (f *MoegirlFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	if limit <= 0 {
		limit = 200
	}
	u := fmt.Sprintf("https://zh.moegirl.org.cn/api.php?action=query&list=random&rnnamespace=0&rnlimit=%d&format=json", limit)
	var payload struct {
		Query struct {
			Random []struct {
				Title string `json:"title"`
			} `json:"random"`
		} `json:"query"`
	}
	if err := httpGetJSON(client, u, nil, &payload); err != nil {
		return nil, err
	}
	var out []FetchedWord
	for _, item := range payload.Query.Random {
		title := strings.TrimSpace(item.Title)
		if title != "" {
			out = append(out, FetchedWord{Word: title, Freq: 1, Source: f.Name()})
		}
	}
	return out, nil
}

// GitHubFetcher fetches trending repository/topic names from GitHub Search API.
type GitHubFetcher struct{}

func (f *GitHubFetcher) Name() string        { return "github" }
func (f *GitHubFetcher) Description() string { return "GitHub 热门技术词汇" }
func (f *GitHubFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	u := fmt.Sprintf("https://api.github.com/search/repositories?q=stars:>1000&sort=updated&per_page=%d", limit)
	var payload struct {
		Items []struct {
			Name            string `json:"name"`
			StargazersCount int    `json:"stargazers_count"`
		} `json:"items"`
	}
	if err := httpGetJSON(client, u, map[string]string{"Accept": "application/vnd.github+json"}, &payload); err != nil {
		return nil, err
	}
	var out []FetchedWord
	for _, item := range payload.Items {
		if item.Name != "" {
			out = append(out, FetchedWord{Word: item.Name, Freq: item.StargazersCount, Source: f.Name()})
		}
	}
	return out, nil
}

// BilibiliFetcher fetches trending search keywords from Bilibili.
type BilibiliFetcher struct{}

func (f *BilibiliFetcher) Name() string        { return "bilibili" }
func (f *BilibiliFetcher) Description() string { return "B站热门搜索词" }
func (f *BilibiliFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	u := "https://api.bilibili.com/x/web-interface/search/square?limit=50"
	var payload struct {
		Data struct {
			Trending struct {
				List []struct {
					Keyword string `json:"keyword"`
				} `json:"list"`
			} `json:"trending"`
		} `json:"data"`
	}
	if err := httpGetJSON(client, u, nil, &payload); err != nil {
		return nil, err
	}
	var out []FetchedWord
	for idx, item := range payload.Data.Trending.List {
		if limit > 0 && idx >= limit {
			break
		}
		kw := strings.TrimSpace(item.Keyword)
		if kw != "" {
			out = append(out, FetchedWord{Word: kw, Freq: 100 - idx, Source: f.Name()})
		}
	}
	return out, nil
}

// ZhihuFetcher fetches hot search topics from Zhihu.
type ZhihuFetcher struct{}

var zhihuPunctRe = regexp.MustCompile(`^[\s，。！？、""''（）()【】\[\]]+$`)

func (f *ZhihuFetcher) Name() string        { return "zhihu" }
func (f *ZhihuFetcher) Description() string { return "知乎热榜关键词" }
func (f *ZhihuFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	u := "https://www.zhihu.com/api/v4/search/top_search"
	var payload struct {
		TopSearch struct {
			Words []struct {
				Query string `json:"query"`
			} `json:"words"`
		} `json:"top_search"`
	}
	if err := httpGetJSON(client, u, nil, &payload); err != nil {
		return nil, err
	}
	var out []FetchedWord
	for idx, item := range payload.TopSearch.Words {
		if limit > 0 && idx >= limit {
			break
		}
		kw := strings.TrimSpace(item.Query)
		if kw == "" || zhihuPunctRe.MatchString(kw) {
			continue
		}
		out = append(out, FetchedWord{Word: kw, Freq: 100 - idx, Source: f.Name()})
	}
	return out, nil
}

// SogouFetcher fetches trending search words from Sogou.
type SogouFetcher struct{}

func (f *SogouFetcher) Name() string        { return "sogou" }
func (f *SogouFetcher) Description() string { return "搜狗热搜词" }
func (f *SogouFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	u := "https://www.sogou.com/suggnew/hotwords"
	text, err := httpGetText(client, u)
	if err != nil {
		return nil, err
	}
	var out []FetchedWord
	for idx, ln := range strings.Split(text, "\n") {
		if limit > 0 && idx >= limit {
			break
		}
		kw := strings.TrimSpace(ln)
		if kw != "" {
			out = append(out, FetchedWord{Word: kw, Freq: 100 - idx, Source: f.Name()})
		}
	}
	return out, nil
}

// WikidataFetcher fetches Chinese entity labels from Wikidata SPARQL endpoint.
type WikidataFetcher struct{}

func (f *WikidataFetcher) Name() string        { return "wikidata" }
func (f *WikidataFetcher) Description() string { return "Wikidata 中文实体" }
func (f *WikidataFetcher) Fetch(client *http.Client, limit int) ([]FetchedWord, error) {
	if limit <= 0 {
		limit = 100
	}
	query := fmt.Sprintf(`SELECT ?label WHERE { ?item wdt:P31 wd:Q5 . ?item rdfs:label ?label . FILTER(LANG(?label) = "zh") } LIMIT %d`, limit)
	u := "https://query.wikidata.org/sparql?format=json&query=" + url.QueryEscape(query)
	var payload struct {
		Results struct {
			Bindings []struct {
				Label struct {
					Value string `json:"value"`
				} `json:"label"`
			} `json:"bindings"`
		} `json:"results"`
	}
	if err := httpGetJSON(client, u, map[string]string{"Accept": "application/sparql-results+json"}, &payload); err != nil {
		return nil, err
	}
	var out []FetchedWord
	for _, b := range payload.Results.Bindings {
		val := strings.TrimSpace(b.Label.Value)
		if val != "" {
			out = append(out, FetchedWord{Word: val, Freq: 1, Source: f.Name()})
		}
	}
	return out, nil
}
