package crawler

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func TestResolvePinyinTable(t *testing.T) {
	extra := map[string]string{"萌": "meng", "娘": "niang"}
	words := []string{"中国", "萌娘", "未知生僻词XYZ", ""}
	resolved, unresolved := ResolvePinyin(words, extra)

	if resolved["中国"] != "zhongguo" {
		t.Errorf("中国 = %q, want zhongguo", resolved["中国"])
	}
	if resolved["萌娘"] != "mengniang" {
		t.Errorf("萌娘 = %q, want mengniang", resolved["萌娘"])
	}
	if len(unresolved) != 1 || unresolved[0] != "未知生僻词XYZ" {
		t.Errorf("unresolved = %v, want [未知生僻词XYZ]", unresolved)
	}
	if _, forged := resolved["未知生僻词XYZ"]; forged {
		t.Fatal("unresolved word must never receive a forged placeholder pinyin")
	}
}

type pipeRT func(*http.Request) (*http.Response, error)

func (f pipeRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPipelineFetchAndUpdateDAT(t *testing.T) {
	client := &http.Client{
		Transport: pipeRT(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			switch {
			case strings.Contains(u, "api.bilibili.com"):
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(strings.NewReader(`{"data":{"trending":{"list":[{"keyword":"中国"},{"keyword":"生僻词ABC"}]}}}`)),
				}, nil
			case strings.Contains(u, "sogou.com"):
				return &http.Response{
					StatusCode: 200,
					Body:       io.NopCloser(strings.NewReader("中国\n北京\n")),
				}, nil
			default:
				return &http.Response{
					StatusCode: 500,
					Body:       io.NopCloser(strings.NewReader("error")),
				}, nil
			}
		}),
	}

	pipe := NewPipeline(client)

	t.Run("fetch_dedup_and_error_isolation", func(t *testing.T) {
		words, errs := pipe.Fetch([]string{"bilibili", "sogou", "zhihu", "unknown_src"}, 10)
		// zhihu returns 500, unknown_src errors, but bilibili + sogou still succeed!
		if len(errs) != 2 {
			t.Errorf("expected 2 errors (zhihu + unknown_src), got %v", errs)
		}
		// 中国 is in both bilibili and sogou -> deduped to 1; total 3: 中国, 生僻词ABC, 北京
		if len(words) != 3 {
			t.Fatalf("expected 3 deduped words, got %d: %+v", len(words), words)
		}
	})

	t.Run("update_missing_dat_fails", func(t *testing.T) {
		if _, err := pipe.UpdateDAT([]string{"sogou"}, 10, filepath.Join(t.TempDir(), "nope.dat"), ""); err == nil {
			t.Fatal("expected error when target DAT does not exist")
		}
	})

	t.Run("update_existing_dat_and_write_unresolved", func(t *testing.T) {
		dir := t.TempDir()
		datPath := filepath.Join(dir, "target.dat")
		unresolvedPath := filepath.Join(dir, "unresolved.txt")

		b, _ := mschxudp.NewBuilder(1700000000, mschxudp.RankModeFrequency)
		b.AddWord("中国", "zhongguo", 1, "base") // already exists -> skipped
		if err := b.Save(datPath); err != nil {
			t.Fatal(err)
		}

		res, err := pipe.UpdateDAT([]string{"bilibili", "sogou"}, 10, datPath, unresolvedPath)
		if err != nil {
			t.Fatalf("UpdateDAT failed: %v", err)
		}
		if res.FetchedCount != 3 || res.ResolvedCount != 2 || res.UnresolvedCount != 1 || res.ImportedCount != 1 || res.SkippedCount != 1 {
			t.Fatalf("unexpected UpdateDAT result: %+v", res)
		}
		unresBytes, err := os.ReadFile(unresolvedPath)
		if err != nil || strings.TrimSpace(string(unresBytes)) != "生僻词ABC" {
			t.Fatalf("unexpected unresolved.txt: %q, err=%v", string(unresBytes), err)
		}
	})
}

func TestScheduleState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "state.json")

	st, err := LoadScheduleState(path)
	if err != nil || st.LastRun != "" {
		t.Fatalf("missing file should return zero state, got %+v, err=%v", st, err)
	}

	if err := SaveScheduleState(path, ScheduleState{FetchedCount: 10, ImportedCount: 5}); err != nil {
		t.Fatalf("SaveScheduleState failed: %v", err)
	}
	loaded, err := LoadScheduleState(path)
	if err != nil || loaded.FetchedCount != 10 || loaded.ImportedCount != 5 || loaded.LastRun == "" {
		t.Fatalf("unexpected loaded state: %+v, err=%v", loaded, err)
	}
}
