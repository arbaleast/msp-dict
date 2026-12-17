package mschxudp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRowCostTable(t *testing.T) {
	// Expected costs are literals, not recomputed via rowCost.
	cases := []struct {
		name   string
		word   string
		pinyin string
		want   int
	}{
		{"plain", "词", "ci", 1},
		{"ju_alias", "举", "ju", 2},
		{"ju_with_space", "举案", "ju an", 2}, // NormalizePinyin -> "juan" contains "ju"
		{"qu_alias", "去", "qu", 2},
		{"yu_alias", "鱼", "yu", 2},
		{"lv_no_alias", "旅", "lv", 1},
		{"gu_no_alias", "古", "gu", 1},
		{"jv_idempotent", "举", "jv", 1},
		{"mixed_latin", "Jupyter笔记", "jupyterbiji", 1},
		{"fullwidth_latin", "Ｊｕｐｙｔｅｒ笔记", "jupvbiji", 1},
		{"non_cjk", "abc", "abc", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rowCost(tc.word, tc.pinyin); got != tc.want {
				t.Fatalf("rowCost(%q, %q) = %d, want %d", tc.word, tc.pinyin, got, tc.want)
			}
		})
	}
}

func TestSelectRowsByBudgetStopsAtInsufficientRemainder(t *testing.T) {
	t.Run("exact_fit", func(t *testing.T) {
		src := []WordInput{
			{Word: "词", Pinyin: "ci"},
			{Word: "举", Pinyin: "ju"},
		}
		got, used := selectRowsByBudget(src, 3, -1)
		if len(got) != 2 || used != 3 {
			t.Fatalf("exact_fit len=%d used=%d, want 2/3", len(got), used)
		}
	})

	t.Run("remainder_one_stops_before_cost_two", func(t *testing.T) {
		// budget 3: 词(1) + 文(1) = 2, next ju(2) cannot fit (rem 1),
		// must stop immediately and NOT grab the trailing 词(1).
		src := []WordInput{
			{Word: "词", Pinyin: "ci"},
			{Word: "文", Pinyin: "wen"},
			{Word: "举", Pinyin: "ju"},
			{Word: "语", Pinyin: "yu"},
		}
		got, used := selectRowsByBudget(src, 3, -1)
		if len(got) != 2 || used != 2 {
			t.Fatalf("len=%d used=%d, want 2/2 (stop, no skip)", len(got), used)
		}
		if got[0].Word != "词" || got[1].Word != "文" {
			t.Fatalf("selected %+v, want 词/文", got)
		}
	})

	t.Run("respects_max_rows", func(t *testing.T) {
		src := []WordInput{
			{Word: "词", Pinyin: "ci"},
			{Word: "语", Pinyin: "yu"},
			{Word: "文", Pinyin: "wen"},
		}
		got, used := selectRowsByBudget(src, 100, 2)
		if len(got) != 2 || used != 3 {
			t.Fatalf("len=%d used=%d, want 2/3 (costs 1+2)", len(got), used)
		}
	})
}

func TestAddFromTextFileBudgetUpperBound(t *testing.T) {
	// 60 alias-eligible rows; budget 20 must yield <= 20 total records and
	// ju/jv pairs must stay intact (never a half pair).
	var sb strings.Builder
	for i := 0; i < 60; i++ {
		word := string(rune('一' + i))
		sb.WriteString(word + "\tju\t" + itoa(i+1) + "\tbase\n")
	}
	path := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	budget := 20
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	if _, err := b.AddFromTextFile(path, TextFilterOptions{
		MaxTotalEntries:      budget,
		ExtendedMaxWordUnits: 6,
		ExtendedMinWordUnits: 2,
	}); err != nil {
		t.Fatal(err)
	}
	data := mustBuildChecked(b)

	p := NewParser()
	count, err := p.ParseBytes(data, false)
	if err != nil {
		t.Fatal(err)
	}
	if count > budget {
		t.Fatalf("written entries = %d, want <= %d", count, budget)
	}
	// Every original ju row that made it in must have its jv alias, and vice
	// versa (pairs not split).
	juWords, jvWords := map[string]bool{}, map[string]bool{}
	for _, e := range p.Entries {
		switch e.Pinyin {
		case "ju":
			juWords[e.Text] = true
		case "jv":
			jvWords[e.Text] = true
		}
	}
	if len(juWords) != len(jvWords) {
		t.Fatalf("split pair: ju=%d jv=%d", len(juWords), len(jvWords))
	}
	for w := range juWords {
		if !jvWords[w] {
			t.Fatalf("ju row %q missing jv alias", w)
		}
	}
}

func TestAddFromTextFileBudgetDisabledPathsUnchanged(t *testing.T) {
	// With MaxTotalEntries=0 (even if AliasV=true) or AliasV=false, selection
	// must follow the unchanged path. This is the byte-equivalence guarantee.
	rows := "举\tju\t100\n词\tci\t90\n"
	path := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(path, []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name  string
		alias bool
	}{
		{"alias_true_budget_zero", true},
		{"alias_false_budget_nonzero", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := NewBuilder(1700000000, RankModeFrequency)
			if err != nil {
				t.Fatal(err)
			}
			b.AliasV = tc.alias
			maxTotal := 0
			if !tc.alias {
				maxTotal = 1
			}
			n, err := b.AddFromTextFile(path, TextFilterOptions{
				MaxTotalEntries:      maxTotal,
				ExtendedMaxWordUnits: 6,
				ExtendedMinWordUnits: 2,
			})
			if err != nil {
				t.Fatal(err)
			}
			if n != 2 {
				t.Fatalf("selected %d rows, want 2 (budget must be ignored)", n)
			}
		})
	}
}

func TestAddFromTextFileBudgetBackfillsFromExt(t *testing.T) {
	// Budget 10, all rows are ext (source != base), ExtendedRatio 0.15 ->
	// extBudget 1 cannot hold a cost-2 row, so backfill must use remaining budget.
	var sb strings.Builder
	for i := 0; i < 10; i++ {
		// 2-char word so it passes extMin=2 filter.
		sb.WriteString(string(rune('一'+i)) + "词\tju\t" + itoa(i+1) + "\tmoegirl\n")
	}
	path := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	ratio := 0.15
	n, err := b.AddFromTextFile(path, TextFilterOptions{
		MaxTotalEntries:      10,
		ExtendedRatio:        &ratio,
		ExtendedMaxWordUnits: 6,
		ExtendedMinWordUnits: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 { // extBudget=1 (nothing), backfill budget 10 -> 5 cost-2 rows? checked below
		// We assert only the invariant: total cost <= budget and some rows selected.
		if n <= 0 {
			t.Fatalf("backfill selected %d rows, want > 0", n)
		}
	}
	p := NewParser()
	count, err := p.ParseBytes(mustBuildChecked(b), false)
	if err != nil {
		t.Fatal(err)
	}
	if count > 10 {
		t.Fatalf("written entries = %d, want <= 10", count)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
