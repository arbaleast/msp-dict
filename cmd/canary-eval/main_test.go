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

	// Empty or whitespace-only id -> loadCases error and exit code 2
	for _, idVal := range []string{"", "   "} {
		emptyID := filepath.Join(dir, "empty_id.json")
		_ = os.WriteFile(emptyID, []byte(`{"version":1,"cases":[{"id":"`+idVal+`","category":"anchor","pinyin":"p","expected":"w"}]}`), 0o644)
		if _, err := loadCases(emptyID); err == nil {
			t.Fatalf("empty/whitespace id %q must be rejected", idVal)
		}
		if code := run([]string{"--cand", emptyID, "--cases", emptyID}, io.Discard, io.Discard); code != 2 {
			t.Fatalf("empty/whitespace id %q exit code = %d, want 2", idVal, code)
		}
	}

	// Duplicate id -> loadCases error and exit code 2
	dupID := filepath.Join(dir, "dup_id.json")
	_ = os.WriteFile(dupID, []byte(`{"version":1,"cases":[{"id":"anc-001","category":"anchor","pinyin":"p1","expected":"w1"},{"id":"anc-001","category":"boundary","pinyin":"p2","expected":"w2"}]}`), 0o644)
	if _, err := loadCases(dupID); err == nil {
		t.Fatal("duplicate id must be rejected")
	} else if !strings.Contains(err.Error(), "anc-001") {
		t.Fatalf("duplicate id error should mention anc-001, got: %v", err)
	}
	if code := run([]string{"--cand", dupID, "--cases", dupID}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("duplicate id exit code = %d, want 2", code)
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
	if len(cs.Cases) != 40 {
		t.Fatalf("sample cases = %d, want 40", len(cs.Cases))
	}
	counts := map[string]int{}
	ids := map[string]bool{}
	for _, c := range cs.Cases {
		if c.ID == "" {
			t.Fatal("sample case has empty id")
		}
		if ids[c.ID] {
			t.Fatalf("duplicate sample id: %s", c.ID)
		}
		ids[c.ID] = true
		counts[c.Category]++
	}
	for _, cat := range []string{"anchor", "adversarial", "high_conflict", "boundary"} {
		if counts[cat] != 10 {
			t.Fatalf("category %s count = %d, want 10", cat, counts[cat])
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

func TestByCategorySingleProduct(t *testing.T) {
	cs := makeCases(
		Case{ID: "anc-1", Category: "anchor", Pinyin: "a1", Expected: "w"},
		Case{ID: "anc-2", Category: "anchor", Pinyin: "a2", Expected: "w"},
		Case{ID: "adv-1", Category: "adversarial", Pinyin: "v1", Expected: "w"},
		Case{ID: "hcf-1", Category: "high_conflict", Pinyin: "h1", Expected: "w"},
		Case{ID: "bnd-1", Category: "boundary", Pinyin: "b1", Expected: "w"},
	)
	cand := map[string][]string{
		"a1": {"w"},                // rank 1
		"a2": {"x", "w"},           // rank 2
		"v1": {"x", "y", "w"},      // rank 3
		"h1": {"x", "y", "z", "w"}, // rank 4 (not top3)
		"b1": {"x"},                // rank 0 (miss)
	}
	m := evaluate(cs, cand, nil, false)

	sumTotal := 0
	for _, cm := range m.byCat {
		sumTotal += cm.total
	}
	if sumTotal != len(cs.Cases) {
		t.Fatalf("sum of category totals = %d, want %d", sumTotal, len(cs.Cases))
	}

	checks := []struct {
		cat   string
		total int
		top1  int
		top3  int
		mrr   float64
	}{
		{"anchor", 2, 1, 2, (1.0 + 0.5) / 2.0},
		{"adversarial", 1, 0, 1, 1.0 / 3.0},
		{"high_conflict", 1, 0, 0, 0.25},
		{"boundary", 1, 0, 0, 0.0},
	}
	for _, tc := range checks {
		got := m.byCat[tc.cat]
		if got.total != tc.total || got.top1 != tc.top1 || got.top3 != tc.top3 {
			t.Fatalf("%s counts = %+v, want total=%d top1=%d top3=%d", tc.cat, got, tc.total, tc.top1, tc.top3)
		}
		if diff := got.mrr - tc.mrr; diff > 1e-9 || diff < -1e-9 {
			t.Fatalf("%s MRR = %v, want %v", tc.cat, got.mrr, tc.mrr)
		}
	}
}

func TestByCategoryDualProductAndOrder(t *testing.T) {
	// Deliberately place cases in reverse category order to verify report order is fixed.
	cs := makeCases(
		Case{ID: "bnd-1", Category: "boundary", Pinyin: "b1", Expected: "w"},
		Case{ID: "hcf-1", Category: "high_conflict", Pinyin: "h1", Expected: "w"},
		Case{ID: "adv-1", Category: "adversarial", Pinyin: "v1", Expected: "w"},
		Case{ID: "anc-1", Category: "anchor", Pinyin: "a1", Expected: "w"},
	)
	base := map[string][]string{
		"a1": {"w"},      // tie (1 -> 1)
		"v1": {"x", "w"}, // win (2 -> 1)
		"h1": {"w", "x"}, // loss (1 -> 2)
		"b1": {"w"},      // loss (1 -> 0)
	}
	cand := map[string][]string{
		"a1": {"w"},
		"v1": {"w", "x"},
		"h1": {"x", "w"},
		"b1": {"x"},
	}
	m := evaluate(cs, cand, base, true)

	want := map[string][3]int{
		"anchor":        {0, 0, 1}, // win, loss, tie
		"adversarial":   {1, 0, 0},
		"high_conflict": {0, 1, 0},
		"boundary":      {0, 1, 0},
	}
	for cat, wlt := range want {
		got := m.byCat[cat]
		if got.win != wlt[0] || got.loss != wlt[1] || got.tie != wlt[2] {
			t.Fatalf("%s win/loss/tie = %d/%d/%d, want %d/%d/%d", cat, got.win, got.loss, got.tie, wlt[0], wlt[1], wlt[2])
		}
	}

	var out bytes.Buffer
	printReport(&out, m, len(cs.Cases))
	text := out.String()
	idxByCat := strings.Index(text, "By Category:")
	if idxByCat < 0 {
		t.Fatalf("missing By Category section:\n%s", text)
	}
	sub := text[idxByCat:]
	pAnc := strings.Index(sub, "anchor")
	pAdv := strings.Index(sub, "adversarial")
	pHcf := strings.Index(sub, "high_conflict")
	pBnd := strings.Index(sub, "boundary")
	if !(pAnc >= 0 && pAnc < pAdv && pAdv < pHcf && pHcf < pBnd) {
		t.Fatalf("categories not in fixed order anchor->adversarial->high_conflict->boundary:\n%s", sub)
	}
	for _, frag := range []string{"Win: 1", "Loss: 1", "Tie: 1", "Net: 1", "Net: -1", "Net: 0"} {
		if !strings.Contains(sub, frag) {
			t.Fatalf("dual-product By Category missing %q:\n%s", frag, sub)
		}
	}
}
