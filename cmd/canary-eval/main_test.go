package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func makeCases(cs ...Case) CaseSet {
	return CaseSet{Version: 1, Cases: cs}
}

func TestEvaluateTop1Top3MRR(t *testing.T) {
	cs := makeCases(
		Case{ID: "a", Category: "anchor", Pinyin: "py", Expected: "w1"},    // rank 1
		Case{ID: "b", Category: "boundary", Pinyin: "py2", Expected: "w2"}, // rank 3
		Case{ID: "c", Category: "boundary", Pinyin: "py3", Expected: "w3"}, // rank 0 (miss)
	)
	cand := map[string][]string{
		"py":  {"w1", "x", "y"},
		"py2": {"x", "y", "w2"},
		"py3": {"a", "b"},
	}
	m := evaluate(cs, cand, nil, false)
	if m.top1 != 1 {
		t.Fatalf("Top-1 count = %d, want 1", m.top1)
	}
	if m.top3 != 2 {
		t.Fatalf("Top-3 count = %d, want 2", m.top3)
	}
	// MRR = (1/1 + 1/3 + 0) / 3 = 0.4444
	want := (1.0 + 1.0/3.0) / 3.0
	if diff := m.mrr - want; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("MRR = %v, want %v", m.mrr, want)
	}
	if len(m.results) != 3 || m.results[2].candRank != 0 {
		t.Fatalf("miss rank not recorded: %+v", m.results)
	}
}

func TestEvaluateWinLossTie(t *testing.T) {
	cs := makeCases(
		Case{ID: "win-absent", Category: "boundary", Pinyin: "p1", Expected: "w"},
		Case{ID: "loss-absent", Category: "boundary", Pinyin: "p2", Expected: "w"},
		Case{ID: "win-up", Category: "boundary", Pinyin: "p3", Expected: "w"},
		Case{ID: "loss-down", Category: "boundary", Pinyin: "p4", Expected: "w"},
		Case{ID: "tie", Category: "boundary", Pinyin: "p5", Expected: "w"},
	)
	base := map[string][]string{
		"p2": {"w"}, "p3": {"x", "w"}, "p4": {"w", "x"}, "p5": {"w"},
	}
	cand := map[string][]string{
		"p1": {"w"}, "p3": {"w", "x"}, "p4": {"x", "w"}, "p5": {"w"},
	}
	m := evaluate(cs, cand, base, true)
	if m.win != 2 || m.loss != 2 || m.tie != 1 {
		t.Fatalf("win/loss/tie = %d/%d/%d, want 2/2/1", m.win, m.loss, m.tie)
	}
	if m.win-m.loss != 0 {
		t.Fatalf("net = %d, want 0", m.win-m.loss)
	}
}

func TestEvaluateAnchorRedLines(t *testing.T) {
	base := map[string][]string{
		"pmiss": {"x", "y", "z", "w"},
		"pdeep": {"w", "a", "b", "c", "d", "e"},
		"pok":   {"w"},
	}
	cand := map[string][]string{
		"pmiss":      {"x", "y", "z"},                // w absent -> red line
		"pdeep":      {"a", "b", "c", "d", "e", "w"}, // rank 6 vs base 1 -> +5 > 2
		"pok":        {"w"},                          // fine
		"pnonanchor": {"y", "x", "z", "w"},           // non-anchor rank 4 must not trigger
	}
	cs := makeCases(
		Case{ID: "anc-miss", Category: "anchor", Pinyin: "pmiss", Expected: "w"},
		Case{ID: "anc-deep", Category: "anchor", Pinyin: "pdeep", Expected: "w"},
		Case{ID: "anc-ok", Category: "anchor", Pinyin: "pok", Expected: "w"},
		Case{ID: "non-anchor", Category: "high_conflict", Pinyin: "pnonanchor", Expected: "w"},
	)
	m := evaluate(cs, cand, base, true)
	violations := map[string]string{}
	for _, r := range m.results {
		if r.redLineMsg != "" {
			violations[r.c.ID] = r.redLineMsg
		}
	}
	if len(violations) != 2 {
		t.Fatalf("want 2 red lines, got %d: %v", len(violations), violations)
	}
	if _, ok := violations["anc-miss"]; !ok {
		t.Fatal("missing red line for absent anchor")
	}
	if _, ok := violations["anc-deep"]; !ok {
		t.Fatal("missing red line for regressed anchor")
	}
	if _, ok := violations["non-anchor"]; ok {
		t.Fatal("non-anchor must not trigger red line")
	}
}

func TestEvaluateCustomMaxRank(t *testing.T) {
	cs := makeCases(Case{ID: "anc", Category: "anchor", Pinyin: "p", Expected: "w", MaxRank: 1})
	m := evaluate(cs, map[string][]string{"p": {"x", "w"}}, nil, false)
	if m.results[0].redLineMsg == "" {
		t.Fatal("custom max_rank=1 must flag rank=2 as red line")
	}
}

func TestLoadCasesValidation(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{"version":2,"cases":[]}`), 0o644)
	if _, err := loadCases(bad); err == nil {
		t.Fatal("bad version must be rejected")
	}
	badCat := filepath.Join(dir, "cat.json")
	_ = os.WriteFile(badCat, []byte(`{"version":1,"cases":[{"id":"x","category":"unknown","pinyin":"p","expected":"w"}]}`), 0o644)
	if _, err := loadCases(badCat); err == nil {
		t.Fatal("unknown category must be rejected")
	}
	if _, err := loadCases(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing file must be rejected")
	}
}

type tinyWord struct {
	word, py string
	rank     int
}

// buildTinyDat creates a minimal DAT with one word per (pinyin, rank).
func buildTinyDat(t *testing.T, path string, words []tinyWord) {
	t.Helper()
	b, err := mschxudp.NewBuilder(1700000000, mschxudp.RankModePosition)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range words {
		b.AddWord(w.word, w.py, w.rank, "base")
	}
	data, err := b.BuildChecked()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEndToEndLoadDatAndEvaluate(t *testing.T) {
	dir := t.TempDir()
	type w = tinyWord
	basePath := filepath.Join(dir, "base.dat")
	candPath := filepath.Join(dir, "cand.dat")
	buildTinyDat(t, basePath, []w{
		{"知道", "zhidao", 1}, {"其他", "zhidao", 2},
		{"中国", "zhongguo", 1},
	})
	buildTinyDat(t, candPath, []w{
		{"其他", "zhidao", 1}, {"知道", "zhidao", 2}, // swap: anchor drops to rank 2
		{"中国", "zhongguo", 1},
	})

	base, err := loadDat(basePath)
	if err != nil {
		t.Fatal(err)
	}
	cand, err := loadDat(candPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := rankOf(base["zhidao"], "知道"); got != 1 {
		t.Fatalf("base rank = %d, want 1", got)
	}
	if got := rankOf(cand["zhidao"], "知道"); got != 2 {
		t.Fatalf("cand rank = %d, want 2", got)
	}
	// anchor with max_rank=1 -> red line; boundary rank 2 with default limit 3 -> fine
	cs := makeCases(
		Case{ID: "anc", Category: "anchor", Pinyin: "zhidao", Expected: "知道", MaxRank: 1},
		Case{ID: "bnd", Category: "boundary", Pinyin: "zhongguo", Expected: "中国"},
	)
	m := evaluate(cs, cand, base, true)
	if m.results[0].redLineMsg == "" {
		t.Fatal("swapped anchor must trigger red line")
	}
	if m.results[1].redLineMsg != "" {
		t.Fatal("boundary must not trigger red line")
	}
	if m.tie == 0 || m.loss == 0 {
		t.Fatalf("expected tie/loss from swap, got win/loss/tie=%d/%d/%d", m.win, m.loss, m.tie)
	}
}

func TestRunExitCodes(t *testing.T) {
	dir := t.TempDir()
	cases := filepath.Join(dir, "cases.json")
	_ = os.WriteFile(cases, []byte(`{"version":1,"cases":[{"id":"x","category":"anchor","pinyin":"p","expected":"w"}]}`), 0o644)

	// missing --cand -> 2
	if code := run([]string{}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("missing --cand code = %d, want 2", code)
	}
	// missing cases file -> 2
	var errBuf bytes.Buffer
	if code := run([]string{"--cand", cases, "--cases", filepath.Join(dir, "none.json")}, io.Discard, &errBuf); code != 2 {
		t.Fatalf("missing cases code = %d, want 2", code)
	}
	// invalid dat -> 2
	if code := run([]string{"--cand", cases, "--cases", cases}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("invalid dat code = %d, want 2", code)
	}
}

func TestSampleSetFile(t *testing.T) {
	cs, err := loadCases(filepath.Join("..", "..", "testdata", "canary_ranking.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cs.Cases) < 8 || len(cs.Cases) > 12 {
		t.Fatalf("sample cases = %d, want 8-12", len(cs.Cases))
	}
	seen := map[string]bool{}
	for _, c := range cs.Cases {
		seen[c.Category] = true
	}
	for _, cat := range []string{"anchor", "adversarial", "high_conflict", "boundary"} {
		if !seen[cat] {
			t.Fatalf("sample set missing category %s", cat)
		}
	}
}

func TestReportFormat(t *testing.T) {
	var out bytes.Buffer
	printReport(&out, metrics{hasBase: true, top1: 1, top3: 2, mrr: 0.5, win: 3, loss: 1, tie: 2}, 4)
	text := out.String()
	for _, frag := range []string{"Total: 4", "Top-1:", "Top-3:", "MRR: 0.5000", "Win: 3", "Loss: 1", "Tie: 2", "Net (Win-Loss): 2"} {
		if !strings.Contains(text, frag) {
			t.Fatalf("report missing %q: %s", frag, text)
		}
	}
}
