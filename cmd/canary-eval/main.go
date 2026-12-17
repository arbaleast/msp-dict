// Command canary-eval evaluates candidate-tier DAT dictionaries against a
// canary ranking sample set, using the same mschxudp parser as the main CLI.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

const defaultCasesPath = "testdata/canary_ranking.json"

// Case is one labeled ranking assertion in the sample set.
type Case struct {
	ID       string `json:"id"`
	Category string `json:"category"`
	Pinyin   string `json:"pinyin"`
	Expected string `json:"expected"`
	MaxRank  int    `json:"max_rank,omitempty"`
	Note     string `json:"note,omitempty"`
}

// CaseSet is the top-level sample-set document.
type CaseSet struct {
	Version int    `json:"version"`
	Cases   []Case `json:"cases"`
}

// result is one case's measured candidate/base ranks and outcome.
type result struct {
	c          Case
	candRank   int // 0 means not found
	baseRank   int // 0 means not found or no baseline
	limit      int
	redLineMsg string
}

const (
	categoryAnchor       = "anchor"
	categoryAdversarial  = "adversarial"
	categoryHighConflict = "high_conflict"
	categoryBoundary     = "boundary"
)

var categoryOrder = []string{categoryAnchor, categoryAdversarial, categoryHighConflict, categoryBoundary}

var validCategories = map[string]struct{}{
	categoryAnchor:       {},
	categoryAdversarial:  {},
	categoryHighConflict: {},
	categoryBoundary:     {},
}

// categoryMetrics holds aggregated counts and MRR for a group of cases.
type categoryMetrics struct {
	total int
	top1  int
	top3  int
	mrr   float64
	win   int
	loss  int
	tie   int
}

// metrics aggregates the evaluation, matching dev/validate.md §8.2 and §8.4.
type metrics struct {
	results []result
	top1    int
	top3    int
	mrr     float64
	win     int
	loss    int
	tie     int
	hasBase bool
	byCat   map[string]categoryMetrics
}

// loadCases reads and validates the sample set.
func loadCases(path string) (CaseSet, error) {
	var cs CaseSet
	b, err := os.ReadFile(path)
	if err != nil {
		return cs, fmt.Errorf("读取样本集失败: %w", err)
	}
	if err := json.Unmarshal(b, &cs); err != nil {
		return cs, fmt.Errorf("样本集 JSON 非法: %w", err)
	}
	if cs.Version != 1 {
		return cs, fmt.Errorf("样本集 version 必须为 1，实际为 %d", cs.Version)
	}
	if len(cs.Cases) == 0 {
		return cs, fmt.Errorf("样本集为空")
	}
	seen := make(map[string]struct{}, len(cs.Cases))
	for _, c := range cs.Cases {
		if strings.TrimSpace(c.ID) == "" {
			return cs, fmt.Errorf("样本 id 不能为空")
		}
		if _, dup := seen[c.ID]; dup {
			return cs, fmt.Errorf("样本 id 重复: %s", c.ID)
		}
		seen[c.ID] = struct{}{}
		if _, ok := validCategories[c.Category]; !ok {
			return cs, fmt.Errorf("样本 %s 的 category 非法: %q", c.ID, c.Category)
		}
		if c.Pinyin == "" || c.Expected == "" {
			return cs, fmt.Errorf("样本 %s 缺少 pinyin 或 expected", c.ID)
		}
	}
	return cs, nil
}

// loadDat parses a DAT into pinyin -> words buckets. Bucket order follows the
// DAT candidate positions exactly: sorted by rank ascending, ties keep file order.
func loadDat(path string) (map[string][]string, error) {
	p := mschxudp.NewParser()
	if _, err := p.Load(path, false); err != nil {
		return nil, fmt.Errorf("解析 DAT 失败 %s: %w", path, err)
	}
	type entry struct {
		word string
		rank int
		idx  int
	}
	bucketsRaw := make(map[string][]entry)
	for i, e := range p.Entries {
		py := mschxudpParserNormalize(e.Pinyin)
		bucketsRaw[py] = append(bucketsRaw[py], entry{word: e.Text, rank: e.Rank, idx: i})
	}
	out := make(map[string][]string, len(bucketsRaw))
	for py, es := range bucketsRaw {
		sort.SliceStable(es, func(i, j int) bool {
			if es[i].rank != es[j].rank {
				return es[i].rank < es[j].rank
			}
			return es[i].idx < es[j].idx
		})
		words := make([]string, 0, len(es))
		for _, e := range es {
			words = append(words, e.word)
		}
		out[py] = words
	}
	return out, nil
}

// mschxudpParserNormalize keeps bucket keys aligned with sample pinyin: lower
// case and whitespace removed, matching the builder's normalization contract.
func mschxudpParserNormalize(py string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(py)), " ", "")
}

// rankOf returns the 1-based position of word in the bucket, or 0 if absent.
func rankOf(bucket []string, word string) int {
	for i, w := range bucket {
		if w == word {
			return i + 1
		}
	}
	return 0
}

// recordRank updates a categoryMetrics bucket with one case's ranks.
func recordRank(cm *categoryMetrics, candRank, baseRank int, hasBase bool) {
	cm.total++
	if candRank == 1 {
		cm.top1++
	}
	if candRank > 0 && candRank <= 3 {
		cm.top3++
	}
	if candRank > 0 {
		cm.mrr += 1.0 / float64(candRank)
	}
	if hasBase {
		switch {
		case baseRank == 0 && candRank > 0:
			cm.win++ // from absent to present
		case baseRank > 0 && candRank == 0:
			cm.loss++ // from present to absent
		case candRank > 0 && baseRank > 0 && candRank < baseRank:
			cm.win++
		case candRank > 0 && baseRank > 0 && candRank > baseRank:
			cm.loss++
		default:
			cm.tie++
		}
	}
}

// evaluate computes all metrics and red-line violations. hasBase enables
// Win/Loss/Tie and the relative-regression red line.
func evaluate(cs CaseSet, cand, base map[string][]string, hasBase bool) metrics {
	m := metrics{
		hasBase: hasBase,
		byCat:   make(map[string]categoryMetrics, len(categoryOrder)),
	}
	if len(cs.Cases) == 0 {
		return m
	}
	var overall categoryMetrics
	for _, c := range cs.Cases {
		r := result{c: c}
		r.candRank = rankOf(cand[mschxudpParserNormalize(c.Pinyin)], c.Expected)
		if hasBase {
			r.baseRank = rankOf(base[mschxudpParserNormalize(c.Pinyin)], c.Expected)
		}
		r.limit = c.MaxRank
		if c.Category == categoryAnchor && r.limit <= 0 {
			r.limit = 3
		}
		recordRank(&overall, r.candRank, r.baseRank, hasBase)
		cm := m.byCat[c.Category]
		recordRank(&cm, r.candRank, r.baseRank, hasBase)
		m.byCat[c.Category] = cm
		// High-frequency anchor red lines only.
		if c.Category == categoryAnchor {
			if r.candRank == 0 || r.candRank > r.limit {
				r.redLineMsg = fmt.Sprintf("%s (%s) expected=%s 跌出 Top-%d（实际 rank=%d）", c.ID, c.Pinyin, c.Expected, r.limit, r.candRank)
			} else if hasBase && r.baseRank > 0 && r.candRank-r.baseRank > 2 {
				r.redLineMsg = fmt.Sprintf("%s (%s) expected=%s 相对基线退步 %d 位（base=%d cand=%d）", c.ID, c.Pinyin, c.Expected, r.candRank-r.baseRank, r.baseRank, r.candRank)
			}
		}
		m.results = append(m.results, r)
	}
	m.top1 = overall.top1
	m.top3 = overall.top3
	m.mrr = overall.mrr / float64(len(cs.Cases))
	m.win = overall.win
	m.loss = overall.loss
	m.tie = overall.tie
	for cat, cm := range m.byCat {
		if cm.total > 0 {
			cm.mrr /= float64(cm.total)
			m.byCat[cat] = cm
		}
	}
	return m
}

// printReport writes the human-readable metrics to stdout.
func printReport(w io.Writer, m metrics, total int) {
	fmt.Fprintf(w, "Total: %d\n", total)
	if total > 0 {
		fmt.Fprintf(w, "Top-1: %.2f%% (%d/%d)\n", 100*float64(m.top1)/float64(total), m.top1, total)
		fmt.Fprintf(w, "Top-3: %.2f%% (%d/%d)\n", 100*float64(m.top3)/float64(total), m.top3, total)
	}
	fmt.Fprintf(w, "MRR: %.4f\n", m.mrr)
	if m.hasBase {
		fmt.Fprintf(w, "Win: %d\nLoss: %d\nTie: %d\nNet (Win-Loss): %d\n", m.win, m.loss, m.tie, m.win-m.loss)
	}
	hasCats := false
	for _, cat := range categoryOrder {
		if m.byCat[cat].total > 0 {
			hasCats = true
			break
		}
	}
	if !hasCats {
		return
	}
	fmt.Fprintln(w, "By Category:")
	for _, cat := range categoryOrder {
		cm := m.byCat[cat]
		if cm.total == 0 {
			continue
		}
		top1Pct := 100 * float64(cm.top1) / float64(cm.total)
		top3Pct := 100 * float64(cm.top3) / float64(cm.total)
		if m.hasBase {
			fmt.Fprintf(w, "  %-14s Total: %d  Top-1: %.2f%% (%d/%d)  Top-3: %.2f%% (%d/%d)  MRR: %.4f  Win: %d  Loss: %d  Tie: %d  Net: %d\n",
				cat, cm.total, top1Pct, cm.top1, cm.total, top3Pct, cm.top3, cm.total, cm.mrr, cm.win, cm.loss, cm.tie, cm.win-cm.loss)
		} else {
			fmt.Fprintf(w, "  %-14s Total: %d  Top-1: %.2f%% (%d/%d)  Top-3: %.2f%% (%d/%d)  MRR: %.4f\n",
				cat, cm.total, top1Pct, cm.top1, cm.total, top3Pct, cm.top3, cm.total, cm.mrr)
		}
	}
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("canary-eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	candPath := fs.String("cand", "", "候选 DAT 路径（必填）")
	basePath := fs.String("base", "", "基线 DAT 路径（可选）")
	casesPath := fs.String("cases", defaultCasesPath, "样本集路径")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *candPath == "" {
		fmt.Fprintln(stderr, "--cand 为必填参数")
		return 2
	}
	cs, err := loadCases(*casesPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	cand, err := loadDat(*candPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	var base map[string][]string
	hasBase := *basePath != ""
	if hasBase {
		base, err = loadDat(*basePath)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	m := evaluate(cs, cand, base, hasBase)
	printReport(stdout, m, len(cs.Cases))
	violations := 0
	for _, r := range m.results {
		if r.redLineMsg != "" {
			fmt.Fprintln(stderr, "[RED-LINE] "+r.redLineMsg)
			violations++
		}
	}
	if violations > 0 {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
