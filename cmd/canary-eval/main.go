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

// metrics aggregates the evaluation, matching dev/validate.md §8.2.
type metrics struct {
	results []result
	top1    int
	top3    int
	mrr     float64
	win     int
	loss    int
	tie     int
	hasBase bool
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
	for _, c := range cs.Cases {
		switch c.Category {
		case "anchor", "adversarial", "high_conflict", "boundary":
		default:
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

// evaluate computes all metrics and red-line violations. hasBase enables
// Win/Loss/Tie and the relative-regression red line.
func evaluate(cs CaseSet, cand, base map[string][]string, hasBase bool) metrics {
	m := metrics{hasBase: hasBase}
	if len(cs.Cases) == 0 {
		return m
	}
	for _, c := range cs.Cases {
		r := result{c: c}
		r.candRank = rankOf(cand[mschxudpParserNormalize(c.Pinyin)], c.Expected)
		if hasBase {
			r.baseRank = rankOf(base[mschxudpParserNormalize(c.Pinyin)], c.Expected)
		}
		r.limit = c.MaxRank
		if c.Category == "anchor" && r.limit <= 0 {
			r.limit = 3
		}
		// Top-1 / Top-3 / MRR are over the candidate ranks only.
		if r.candRank == 1 {
			m.top1++
		}
		if r.candRank > 0 && r.candRank <= 3 {
			m.top3++
		}
		if r.candRank > 0 {
			m.mrr += 1.0 / float64(r.candRank)
		}
		// Win/Loss/Tie compares base and candidate ranks.
		if hasBase {
			switch {
			case r.baseRank == 0 && r.candRank > 0:
				m.win++ // from absent to present
			case r.baseRank > 0 && r.candRank == 0:
				m.loss++ // from present to absent
			case r.candRank > 0 && r.baseRank > 0 && r.candRank < r.baseRank:
				m.win++
			case r.candRank > 0 && r.baseRank > 0 && r.candRank > r.baseRank:
				m.loss++
			default:
				m.tie++
			}
		}
		// High-frequency anchor red lines only.
		if c.Category == "anchor" {
			if r.candRank == 0 || r.candRank > r.limit {
				r.redLineMsg = fmt.Sprintf("%s (%s) expected=%s 跌出 Top-%d（实际 rank=%d）", c.ID, c.Pinyin, c.Expected, r.limit, r.candRank)
			} else if hasBase && r.baseRank > 0 && r.candRank-r.baseRank > 2 {
				r.redLineMsg = fmt.Sprintf("%s (%s) expected=%s 相对基线退步 %d 位（base=%d cand=%d）", c.ID, c.Pinyin, c.Expected, r.candRank-r.baseRank, r.baseRank, r.candRank)
			}
		}
		m.results = append(m.results, r)
	}
	m.mrr /= float64(len(cs.Cases))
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
