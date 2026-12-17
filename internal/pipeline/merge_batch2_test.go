package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func writeBatch2ExtCache(t *testing.T, cacheDir string) {
	t.Helper()
	writeBaseFixtures(t, cacheDir, "中国\tzhong guo\t500\n长三角\tchang san jiao\t300\n")
	for name, content := range map[string]string{
		"ext-moegirl.dict.yaml": "---\nname: moegirl\n...\n明日方舟\tming ri fang zhou\n",
		"ext-zhwiki.dict.yaml":  "---\nname: zhwiki\n...\n维基词条\twei ji ci tiao\n",
	} {
		if err := os.WriteFile(filepath.Join(cacheDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	scelDir := filepath.Join(cacheDir, "scel")
	if err := os.MkdirAll(scelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	scelBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "valid_mock.scel"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scelDir, "mock.scel"), scelBytes, 0o644); err != nil {
		t.Fatal(err)
	}
}

func batch2RunMerge(t *testing.T, mode string) (warns string, sources []string, dropped float64, words []string) {
	t.Helper()
	cacheDir := t.TempDir()
	outDir := t.TempDir()
	writeBatch2ExtCache(t, cacheDir)
	buf := captureWarnings(t)
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, FreqMode: mode}); err != nil {
		t.Fatalf("RunMerge(%s) failed: %v", mode, err)
	}
	warns = buf.String()
	raw, err := os.ReadFile(filepath.Join(outDir, "msp_full.meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	for _, s := range meta["sources"].([]any) {
		entry, _ := s.(map[string]any)
		if name, _ := entry["file"].(string); name != "" {
			sources = append(sources, name)
		}
	}
	if stats, ok := meta["merge_stats"].(map[string]any); ok {
		dropped, _ = stats["dropped_ext_bad_reading"].(float64)
	}
	full, err := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(full)), "\n") {
		if line == "" {
			continue
		}
		words = append(words, strings.Split(line, "\t")[0])
	}
	sort.Strings(words)
	sort.Strings(sources)
	return
}

func TestBatch2ExtendedLoadingParityAcrossModes(t *testing.T) {
	baseWarns, baseSources, baseDropped, baseWords := batch2RunMerge(t, FreqModeB1)
	for _, mode := range []string{FreqModeB2, FreqModeRRF} {
		t.Run(mode, func(t *testing.T) {
			gotWarns, gotSources, gotDropped, gotWords := batch2RunMerge(t, mode)
			if gotWarns != baseWarns {
				t.Errorf("warnings differ from b1:\nb1:  %q\n%s: %q", baseWarns, mode, gotWarns)
			}
			if strings.Join(gotSources, ",") != strings.Join(baseSources, ",") {
				t.Errorf("sources differ:\nb1:  %v\n%s: %v", baseSources, mode, gotSources)
			}
			if gotDropped != baseDropped {
				t.Errorf("dropped_ext_bad_reading = %v, want %v", gotDropped, baseDropped)
			}
			if strings.Join(gotWords, ",") != strings.Join(baseWords, ",") {
				t.Errorf("word set differs:\nb1:  %v\n%s: %v", baseWords, mode, gotWords)
			}
		})
	}
}

func TestBatch2StrictExtWarningsParity(t *testing.T) {
	for _, mode := range []string{FreqModeB1, FreqModeB2, FreqModeRRF} {
		t.Run(mode, func(t *testing.T) {
			cacheDir := t.TempDir()
			outDir := t.TempDir()
			writeBaseFixtures(t, cacheDir, "中国\tzhong guo\t500\n")
			if err := os.WriteFile(filepath.Join(cacheDir, "ext-zhwiki.dict.yaml"),
				[]byte("---\nname: zhwiki\n...\n维基词条\twei ji ci tiao\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			scelDir := filepath.Join(cacheDir, "scel")
			if err := os.MkdirAll(scelDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(scelDir, "corrupt.scel"), []byte("broken"), 0o644); err != nil {
				t.Fatal(err)
			}
			buf := captureWarnings(t)
			if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, FreqMode: mode}); err != nil {
				t.Fatal(err)
			}
			warns := buf.String()
			if !strings.Contains(warns, "ext-moegirl.dict.yaml 缺失或为空") ||
				!strings.Contains(warns, "跳过损坏 SCEL corrupt.scel") {
				t.Fatalf("warnings missing expected text: %q", warns)
			}
			raw, err := os.ReadFile(filepath.Join(outDir, "msp_full.meta.json"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "ext-moegirl.dict.yaml") {
				t.Error("missing extended source must not appear in meta sources")
			}
		})
	}
}
