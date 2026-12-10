package mschxudp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
)

func TestDiffAC01_Identical(t *testing.T) {
	entries := []DictEntry{
		{Text: "中国", Pinyin: "zhongguo", Rank: 1},
		{Text: "中华", Pinyin: "zhonghua", Rank: 1},
		{Text: "北京", Pinyin: "beijing", Rank: 1},
	}
	rep := DiffEntries(entries, entries, DefaultDiffOptions())
	if rep.SchemaVersion != DiffSchemaVersion {
		t.Fatalf("schema_version = %d, want %d", rep.SchemaVersion, DiffSchemaVersion)
	}
	if rep.Summary.Retained != 3 || rep.Summary.Added != 0 || rep.Summary.Removed != 0 || rep.Summary.NetDelta != 0 || rep.Summary.RankChanged != 0 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
	if rep.Churn.ChurnPct != 0 || rep.Churn.RemovedPct != 0 || rep.Churn.AddedPct != 0 {
		t.Fatalf("unexpected churn: %+v", rep.Churn)
	}
	if rep.Rank1Flips.TotalFlips != 0 || rep.Rank1Flips.FlipRatePct != 0 {
		t.Fatalf("unexpected rank1 flips: %+v", rep.Rank1Flips)
	}
	if rep.ReadingChanges.TotalWords != 0 {
		t.Fatalf("unexpected reading changes: %+v", rep.ReadingChanges)
	}
}

func TestDiffAC02_EmptyDivisionByZeroGuards(t *testing.T) {
	cases := []struct {
		name           string
		oldEntries     []DictEntry
		newEntries     []DictEntry
		wantChurn      float64
		wantRemovedPct float64
		wantAddedPct   float64
	}{
		{
			name:           "both_empty",
			oldEntries:     nil,
			newEntries:     nil,
			wantChurn:      0,
			wantRemovedPct: 0,
			wantAddedPct:   0,
		},
		{
			name:           "old_empty",
			oldEntries:     nil,
			newEntries:     []DictEntry{{Text: "测试", Pinyin: "ceshi", Rank: 1}},
			wantChurn:      100,
			wantRemovedPct: 0,
			wantAddedPct:   100,
		},
		{
			name:           "new_empty",
			oldEntries:     []DictEntry{{Text: "测试", Pinyin: "ceshi", Rank: 1}},
			newEntries:     nil,
			wantChurn:      100,
			wantRemovedPct: 100,
			wantAddedPct:   0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := DiffEntries(tc.oldEntries, tc.newEntries, DefaultDiffOptions())
			if rep.Churn.ChurnPct != tc.wantChurn || rep.Churn.RemovedPct != tc.wantRemovedPct || rep.Churn.AddedPct != tc.wantAddedPct {
				t.Fatalf("churn = %+v, want churn=%.1f removed=%.1f added=%.1f",
					rep.Churn, tc.wantChurn, tc.wantRemovedPct, tc.wantAddedPct)
			}
		})
	}
}

func TestDiffAC03_EqualChurnMath(t *testing.T) {
	oldEntries := make([]DictEntry, 0, 100)
	newEntries := make([]DictEntry, 0, 100)
	for i := 0; i < 100; i++ {
		py := fmt.Sprintf("py%03d", i)
		oldEntries = append(oldEntries, DictEntry{Text: fmt.Sprintf("旧词%03d", i), Pinyin: py, Rank: 1})
		if i < 80 {
			newEntries = append(newEntries, DictEntry{Text: fmt.Sprintf("旧词%03d", i), Pinyin: py, Rank: 1})
		} else {
			newEntries = append(newEntries, DictEntry{Text: fmt.Sprintf("新词%03d", i), Pinyin: py, Rank: 1})
		}
	}

	rep := DiffEntries(oldEntries, newEntries, DefaultDiffOptions())
	if rep.Summary.Retained != 80 || rep.Summary.Added != 20 || rep.Summary.Removed != 20 || rep.Summary.NetDelta != 0 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
	if rep.Churn.ChurnPct != 20.0 || rep.Churn.RemovedPct != 20.0 || rep.Churn.AddedPct != 20.0 {
		t.Fatalf("churn = %+v, want 20.0/20.0/20.0", rep.Churn)
	}
}

func TestDiffAC04_DuplicateKeysFirstWins(t *testing.T) {
	oldEntries := []DictEntry{
		{Text: "甲", Pinyin: "jia", Rank: 1},
		{Text: "甲", Pinyin: "jia", Rank: 9}, // duplicate, must be ignored
		{Text: "乙", Pinyin: "jia", Rank: 2},
	}
	newEntries := []DictEntry{
		{Text: "甲", Pinyin: "jia", Rank: 1},
		{Text: "丙", Pinyin: "bing", Rank: 1},
		{Text: "丙", Pinyin: "bing", Rank: 5}, // duplicate in new added
	}
	rep := DiffEntries(oldEntries, newEntries, DefaultDiffOptions())
	if rep.Old.Entries != 3 || rep.Old.UniqueKeys != 2 || rep.Old.DuplicateKeys != 1 {
		t.Fatalf("old summary = %+v", rep.Old)
	}
	if rep.New.Entries != 3 || rep.New.UniqueKeys != 2 || rep.New.DuplicateKeys != 1 {
		t.Fatalf("new summary = %+v", rep.New)
	}
	// First occurrence Rank=1 in old matches Rank=1 in new, so rank_changed must be 0.
	if rep.Summary.RankChanged != 0 {
		t.Fatalf("rank_changed = %d, want 0 (first occurrence should win)", rep.Summary.RankChanged)
	}
}

func TestDiffAC05_Rank1Causes(t *testing.T) {
	oldEntries := []DictEntry{
		// old_winner_removed: "alpha" removed from new
		{Text: "旧一", Pinyin: "alpha", Rank: 1},
		{Text: "旧二", Pinyin: "alpha", Rank: 2},
		// new_winner_added: "新霸" added at rank 1, "常驻" stays at rank 2
		{Text: "常驻", Pinyin: "beta", Rank: 1},
		// reordered_existing: both exist in both, rank swapped
		{Text: "原首", Pinyin: "gamma", Rank: 1},
		{Text: "原次", Pinyin: "gamma", Rank: 2},
		// stable (no flip)
		{Text: "稳固", Pinyin: "eps", Rank: 1},
	}
	newEntries := []DictEntry{
		{Text: "旧二", Pinyin: "alpha", Rank: 1},
		{Text: "新霸", Pinyin: "beta", Rank: 1},
		{Text: "常驻", Pinyin: "beta", Rank: 2},
		{Text: "原次", Pinyin: "gamma", Rank: 1},
		{Text: "原首", Pinyin: "gamma", Rank: 2},
		{Text: "稳固", Pinyin: "eps", Rank: 1},
	}

	rep := DiffEntries(oldEntries, newEntries, DefaultDiffOptions())
	if rep.Rank1Flips.CommonPinyins != 4 {
		t.Fatalf("common_pinyins = %d, want 4", rep.Rank1Flips.CommonPinyins)
	}
	if rep.Rank1Flips.TotalFlips != 3 {
		t.Fatalf("total_flips = %d, want 3", rep.Rank1Flips.TotalFlips)
	}
	if rep.Rank1Flips.ByCause.OldWinnerRemoved != 1 {
		t.Fatalf("old_winner_removed = %d, want 1", rep.Rank1Flips.ByCause.OldWinnerRemoved)
	}
	if rep.Rank1Flips.ByCause.NewWinnerAdded != 1 {
		t.Fatalf("new_winner_added = %d, want 1", rep.Rank1Flips.ByCause.NewWinnerAdded)
	}
	if rep.Rank1Flips.ByCause.ReorderedExisting != 1 {
		t.Fatalf("reordered_existing = %d, want 1", rep.Rank1Flips.ByCause.ReorderedExisting)
	}
	if rep.Rank1Flips.FlipRatePct != 75.0 {
		t.Fatalf("flip_rate_pct = %.2f, want 75.0", rep.Rank1Flips.FlipRatePct)
	}
	wantSamples := []Rank1FlipSample{
		{Pinyin: "alpha", OldWord: "旧一", NewWord: "旧二", Cause: FlipCauseOldWinnerRemoved, IsShortWord: true},
		{Pinyin: "beta", OldWord: "常驻", NewWord: "新霸", Cause: FlipCauseNewWinnerAdded, IsShortWord: true},
		{Pinyin: "gamma", OldWord: "原首", NewWord: "原次", Cause: FlipCauseReorderedExisting, IsShortWord: true},
	}
	if len(rep.Rank1Flips.Samples) != len(wantSamples) {
		t.Fatalf("samples len = %d, want %d", len(rep.Rank1Flips.Samples), len(wantSamples))
	}
	for i, w := range wantSamples {
		got := rep.Rank1Flips.Samples[i]
		if got.Pinyin != w.Pinyin || got.OldWord != w.OldWord || got.NewWord != w.NewWord || got.Cause != w.Cause || got.IsShortWord != w.IsShortWord {
			t.Fatalf("sample[%d] = %+v, want %+v", i, got, w)
		}
	}
}

func TestDiffAC06_EqualRankTieBreak(t *testing.T) {
	oldEntries := []DictEntry{
		{Text: "同位甲", Pinyin: "delta", Rank: 1},
		{Text: "同位乙", Pinyin: "delta", Rank: 1},
	}
	newEntries := []DictEntry{
		{Text: "同位乙", Pinyin: "delta", Rank: 1},
		{Text: "同位甲", Pinyin: "delta", Rank: 1},
	}
	rep := DiffEntries(oldEntries, newEntries, DefaultDiffOptions())
	if rep.Rank1Flips.TotalFlips != 1 || rep.Rank1Flips.ByCause.ReorderedExisting != 1 {
		t.Fatalf("expected 1 reordered_existing flip on equal-rank tie-break, got %+v", rep.Rank1Flips)
	}
}

func TestDiffAC07_ShortWordBoundary(t *testing.T) {
	oldEntries := []DictEntry{
		{Text: "三字词", Pinyin: "san", Rank: 1},  // 3 runes -> short (default ShortMaxRunes=3)
		{Text: "四字长词", Pinyin: "si", Rank: 1},  // 4 runes
	}
	newEntries := []DictEntry{
		{Text: "四字新词", Pinyin: "san", Rank: 1}, // old is 3 runes -> short flip
		{Text: "四字替换", Pinyin: "si", Rank: 1},  // both 4 runes -> not short under 3
	}

	repDefault := DiffEntries(oldEntries, newEntries, DefaultDiffOptions())
	if repDefault.Rank1Flips.TotalFlips != 2 || repDefault.Rank1Flips.ShortWordFlips != 1 {
		t.Fatalf("default short_word_flips = %d, want 1 (total=%d)",
			repDefault.Rank1Flips.ShortWordFlips, repDefault.Rank1Flips.TotalFlips)
	}

	repCustom := DiffEntries(oldEntries, newEntries, DiffOptions{TopN: 20, ShortMaxRunes: 4})
	if repCustom.Rank1Flips.ShortWordFlips != 2 {
		t.Fatalf("custom ShortMaxRunes=4 short_word_flips = %d, want 2", repCustom.Rank1Flips.ShortWordFlips)
	}
}

func TestDiffAC08_ReadingChanges(t *testing.T) {
	oldEntries := []DictEntry{
		{Text: "改音词", Pinyin: "gaiyin", Rank: 1},
		{Text: "整词删", Pinyin: "zhengshansan", Rank: 1},
		{Text: "多音字", Pinyin: "yin1", Rank: 1},
		{Text: "多音字", Pinyin: "yin2", Rank: 2},
	}
	newEntries := []DictEntry{
		{Text: "改音词", Pinyin: "xiugai", Rank: 1},
		// "整词删" completely absent -> must NOT report as reading change
		// "多音字" lost yin1, kept yin2, added yin3 -> reading change!
		{Text: "多音字", Pinyin: "yin2", Rank: 1},
		{Text: "多音字", Pinyin: "yin3", Rank: 2},
	}

	rep := DiffEntries(oldEntries, newEntries, DefaultDiffOptions())
	if rep.ReadingChanges.TotalWords != 2 {
		t.Fatalf("reading_changes.total_words = %d, want 2 (%+v)",
			rep.ReadingChanges.TotalWords, rep.ReadingChanges.Samples)
	}
	if len(rep.ReadingChanges.Samples) != 2 {
		t.Fatalf("samples len = %d, want 2", len(rep.ReadingChanges.Samples))
	}
	// Sorted by Word ascending: "多音字" < "改音词"
	s0 := rep.ReadingChanges.Samples[0]
	if s0.Word != "多音字" || len(s0.RemovedPinyins) != 1 || s0.RemovedPinyins[0] != "yin1" || len(s0.NewPinyins) != 2 {
		t.Fatalf("unexpected sample[0]: %+v", s0)
	}
	s1 := rep.ReadingChanges.Samples[1]
	if s1.Word != "改音词" || len(s1.RemovedPinyins) != 1 || s1.RemovedPinyins[0] != "gaiyin" || s1.NewPinyins[0] != "xiugai" {
		t.Fatalf("unexpected sample[1]: %+v", s1)
	}
}

func TestDiffAC09_DeterministicJSONAndTopZero(t *testing.T) {
	oldEntries := make([]DictEntry, 0, 60)
	newEntries := make([]DictEntry, 0, 60)
	for i := 0; i < 60; i++ {
		py := fmt.Sprintf("p%02d", i)
		oldEntries = append(oldEntries, DictEntry{Text: fmt.Sprintf("旧%02d", i), Pinyin: py, Rank: 1})
		newEntries = append(newEntries, DictEntry{Text: fmt.Sprintf("新%02d", i), Pinyin: py, Rank: 1})
	}

	var first []byte
	for run := 0; run < 10; run++ {
		rep := DiffEntries(oldEntries, newEntries, DiffOptions{TopN: 10, ShortMaxRunes: 3})
		raw, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		if run == 0 {
			first = raw
		} else if !bytes.Equal(first, raw) {
			t.Fatalf("run %d produced non-deterministic JSON", run)
		}
		if len(rep.Rank1Flips.Samples) != 10 || len(rep.Samples.Added) != 10 || len(rep.Samples.Removed) != 10 {
			t.Fatalf("expected truncated sample len 10, got flips=%d added=%d removed=%d",
				len(rep.Rank1Flips.Samples), len(rep.Samples.Added), len(rep.Samples.Removed))
		}
	}

	repZero := DiffEntries(oldEntries, newEntries, DiffOptions{TopN: 0, ShortMaxRunes: 3})
	if len(repZero.Rank1Flips.Samples) != 0 || len(repZero.Samples.Added) != 0 || len(repZero.Samples.Removed) != 0 {
		t.Fatalf("TopN=0 must produce empty samples, got flips=%d added=%d removed=%d",
			len(repZero.Rank1Flips.Samples), len(repZero.Samples.Added), len(repZero.Samples.Removed))
	}
}

func TestDiffFilesAndGateEvaluation(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "old.dat")
	newPath := filepath.Join(dir, "new.dat")

	bOld, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	bOld.AddWord("中国", "zhongguo", 500, "base")
	bOld.AddWord("北京", "beijing", 400, "base")
	if err := bOld.Save(oldPath); err != nil {
		t.Fatal(err)
	}

	bNew, err := NewBuilder(1700000001, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	bNew.AddWord("中国", "zhongguo", 500, "base")
	bNew.AddWord("上海", "shanghai", 400, "base")
	if err := bNew.Save(newPath); err != nil {
		t.Fatal(err)
	}

	rep, err := DiffFiles(oldPath, newPath, DefaultDiffOptions())
	if err != nil {
		t.Fatalf("DiffFiles failed: %v", err)
	}
	if rep.Old.Path != oldPath || rep.New.Path != newPath {
		t.Fatalf("paths = %q / %q", rep.Old.Path, rep.New.Path)
	}
	if rep.Summary.Retained != 1 || rep.Summary.Added != 1 || rep.Summary.Removed != 1 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}

	enabled := rep.EvaluateGates(DiffGateThresholds{MaxChurnPct: 10.0, MaxRank1Flips: -1, MaxShortFlips: -1})
	if !enabled || len(rep.GateViolations) != 1 {
		t.Fatalf("expected 1 gate violation, enabled=%v violations=%v", enabled, rep.GateViolations)
	}

	if _, err := DiffFiles(filepath.Join(dir, "missing.dat"), newPath, DefaultDiffOptions()); err == nil {
		t.Fatal("expected error for missing old file")
	}
}
