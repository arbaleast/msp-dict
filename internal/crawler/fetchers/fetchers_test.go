package fetchers

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAllFetchersOfflineTable(t *testing.T) {
	reg := Registry()
	if len(reg) != 7 {
		t.Fatalf("expected 7 fetchers in Registry, got %d", len(reg))
	}

	cases := []struct {
		name      string
		validBody string
		wantWords []string
	}{
		{
			name:      "wikipedia",
			validBody: `{"query":{"mostviewed":[{"title":"人工智能","count":100},{"title":"Special:Search","count":50}]}}`,
			wantWords: []string{"人工智能"},
		},
		{
			name:      "moegirl",
			validBody: `{"query":{"random":[{"title":"初音未来"},{"title":""}]}}`,
			wantWords: []string{"初音未来"},
		},
		{
			name:      "github",
			validBody: `{"items":[{"name":"golang","stargazers_count":99999}]}`,
			wantWords: []string{"golang"},
		},
		{
			name:      "bilibili",
			validBody: `{"data":{"trending":{"list":[{"keyword":"黑神话悟空"}]}}}`,
			wantWords: []string{"黑神话悟空"},
		},
		{
			name:      "zhihu",
			validBody: `{"top_search":{"words":[{"query":"大模型"},{"query":"？！【】"}]}}`,
			wantWords: []string{"大模型"},
		},
		{
			name:      "sogou",
			validBody: "搜狗热词\n\n第二个词\n",
			wantWords: []string{"搜狗热词", "第二个词"},
		},
		{
			name:      "wikidata",
			validBody: `{"results":{"bindings":[{"label":{"value":"图灵"}}]}}`,
			wantWords: []string{"图灵"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, ok := reg[tc.name]
			if !ok {
				t.Fatalf("fetcher %q not registered", tc.name)
			}
			if f.Description() == "" {
				t.Error("Description() must be non-empty")
			}

			t.Run("200_ok", func(t *testing.T) {
				client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.validBody))}, nil
				})}
				got, err := f.Fetch(client, 10)
				if err != nil {
					t.Fatalf("Fetch failed: %v", err)
				}
				if len(got) != len(tc.wantWords) {
					t.Fatalf("got %d words (%+v), want %v", len(got), got, tc.wantWords)
				}
				for i, w := range tc.wantWords {
					if got[i].Word != w || got[i].Source != tc.name {
						t.Errorf("got[%d] = %+v, want word=%q source=%q", i, got[i], w, tc.name)
					}
				}
			})

			t.Run("http_429_and_500", func(t *testing.T) {
				for _, status := range []int{429, 500} {
					client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
						return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("rate limited"))}, nil
					})}
					if _, err := f.Fetch(client, 10); err == nil {
						t.Errorf("expected error for HTTP %d", status)
					}
				}
			})

			t.Run("timeout_or_network_error", func(t *testing.T) {
				client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
					return nil, errors.New("context deadline exceeded")
				})}
				if _, err := f.Fetch(client, 10); err == nil {
					t.Error("expected error on transport timeout")
				}
			})

			t.Run("empty_or_malformed_body", func(t *testing.T) {
				client := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil
				})}
				got, err := f.Fetch(client, 10)
				if tc.name == "sogou" {
					if err != nil || len(got) != 0 {
						t.Errorf("sogou empty body: got=%+v err=%v", got, err)
					}
				} else if err == nil {
					t.Errorf("expected JSON decode error for empty body")
				}
			})
		})
	}
}
