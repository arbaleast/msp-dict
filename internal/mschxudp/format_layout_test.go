package mschxudp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/arbaleast/msp-dict/internal/format"
)

// AC-F20：同拼音候选位截断。第 10 条及以后必须丢弃，而不是钳位到 9。
func TestAC_F20_CandidateOverflowTruncation(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 11; i++ {
		b.AddWord(fmt.Sprintf("词%02d", i), "ci", 100-i, "base")
	}
	data := mustBuildChecked(b)

	if got := b.Stats.Reasons["candidate_overflow"]; got != 2 {
		t.Fatalf("candidate_overflow = %d, want 2", got)
	}
	if got := b.Stats.Accepted; got != format.MaxCandidatePosition {
		t.Fatalf("accepted = %d, want %d", got, format.MaxCandidatePosition)
	}

	p := NewParser()
	cnt, err := p.ParseBytes(data, true)
	if err != nil || cnt != format.MaxCandidatePosition {
		t.Fatalf("parsed = %d err=%v, want %d", cnt, err, format.MaxCandidatePosition)
	}
	for i, e := range p.Entries {
		if e.Rank != i+1 {
			t.Fatalf("entry %d rank = %d, want %d", i, e.Rank, i+1)
		}
	}
}

// AC-F21：文本过滤与配额边界——Limit 显式为 0、扩展配额不足时由基础源补足、
// 扩展长度参数的 0 值回退（2..6）。
func TestAC_F21_TextFilterBoundaries(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "input.txt")
	lines := "基础一\tjichuyi\t100\tbase\n" +
		"基础二\tjichuer\t90\tbase\n" +
		"基础三\tjichusan\t80\tbase\n" +
		"扩展一\tkuozhanyi\t1\tmoegirl\n" +
		"单\tdan\t50\tbase\n"
	if err := os.WriteFile(src, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}

	// Limit = 0 表示一条都不要（不是"不限"）。
	zero := 0
	sel, err := newTestBuilder(t).AddFromTextFile(src, TextFilterOptions{Limit: &zero})
	if err != nil {
		t.Fatal(err)
	}
	if sel != 0 {
		t.Fatalf("Limit=0 selected %d rows, want 0", sel)
	}

	// 配额 4、扩展占比 0.5 → 扩展上限 2，但扩展只有 1 条，基础补足到 3 条。
	limit := 4
	ratio := 0.5
	b := newTestBuilder(t)
	sel, err = b.AddFromTextFile(src, TextFilterOptions{
		Limit:                &limit,
		ExtendedRatio:        &ratio,
		ExtendedMinWordUnits: 0, // 回退 2
		ExtendedMaxWordUnits: 0, // 回退 6
	})
	if err != nil {
		t.Fatal(err)
	}
	if sel != 4 || len(b.Words) != 4 {
		t.Fatalf("selected=%d queued=%d, want 4/4", sel, len(b.Words))
	}

	// 单字由 ExcludeSingle 控制：开启后"单"不得进入。
	exclude := true
	sel, err = newTestBuilder(t).AddFromTextFile(src, TextFilterOptions{
		Limit:         &limit,
		ExcludeSingle: exclude,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sel != 4 {
		t.Fatalf("ExcludeSingle selected %d, want 4 (single char dropped, others fill)", sel)
	}
}

func newTestBuilder(t *testing.T) *Builder {
	t.Helper()
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
