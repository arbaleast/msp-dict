package mschxudp

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mustBuildChecked keeps the old Build() test semantics (panic on impossible
// builder errors) while all production callers use the explicit error path.
func mustBuildChecked(b *Builder) []byte {
	out, err := b.BuildChecked()
	if err != nil {
		panic(err)
	}
	return out
}

func TestBatch1BuildCheckedRejectsOutOfRangeTimestamp(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.Timestamp = math.MaxInt64
	if _, err := b.BuildChecked(); err == nil {
		t.Fatal("expected error for timestamp beyond uint32 range")
	}

	good, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	good.AddWord("中国", "zhongguo", 1, "base")
	data, err := good.BuildChecked()
	if err != nil || len(data) == 0 {
		t.Fatalf("unexpected build failure: err=%v len=%d", err, len(data))
	}
}

func TestBatch1LocatedProbeLocation(t *testing.T) {
	idx, off, rank := 3, 16, 7
	nilIdx := 0
	tests := []struct {
		name             string
		probe            LocatedProbe
		wantOK           bool
		wantIdx, wantOff int
		wantRank         int
	}{
		{
			name:     "found_with_all_pointers",
			probe:    LocatedProbe{Found: true, PhysicalIndex: &idx, ByteOffset: &off, Rank: &rank},
			wantOK:   true,
			wantIdx:  idx,
			wantOff:  off,
			wantRank: rank,
		},
		{
			name:  "not_found_is_not_ok",
			probe: LocatedProbe{Found: false, PhysicalIndex: &idx, ByteOffset: &off, Rank: &rank},
		},
		{
			name:  "found_with_nil_pointer_is_not_ok",
			probe: LocatedProbe{Found: true, PhysicalIndex: &nilIdx, ByteOffset: &off, Rank: nil},
		},
		{
			name:  "zero_value_is_not_ok",
			probe: LocatedProbe{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotIdx, gotOff, gotRank, ok := tt.probe.Location()
			if ok != tt.wantOK || gotIdx != tt.wantIdx || gotOff != tt.wantOff || gotRank != tt.wantRank {
				t.Fatalf("Location() = (%d, %d, %d, %v), want (%d, %d, %d, %v)",
					gotIdx, gotOff, gotRank, ok, tt.wantIdx, tt.wantOff, tt.wantRank, tt.wantOK)
			}
		})
	}
}

func TestBatch1CanaryCheckReadErrorDetail(t *testing.T) {
	dir := t.TempDir()
	rep := NewCanaryChecker(0).Check(dir, "")
	if len(rep.Dimensions) == 0 {
		t.Fatal("expected a STRUCT dimension")
	}
	d := rep.Dimensions[0]
	if d.Name != "STRUCT" || d.Status != "FAIL" {
		t.Fatalf("expected STRUCT FAIL, got %s/%s", d.Name, d.Status)
	}
	if !strings.Contains(d.Detail, "DAT 文件读取失败") {
		t.Fatalf("detail should carry the read error: %q", d.Detail)
	}
}

func TestBatch1ImporterOutcomeAndCSVShortRow(t *testing.T) {
	t.Run("apply_outcome", func(t *testing.T) {
		b := &BatchImporter{}
		b.reset()
		b.applyOutcome("第 1 行", "甲", OutcomeAdded, "")
		b.applyOutcome("第 2 行", "乙", OutcomeDuplicate, "词条已存在")
		b.applyOutcome("第 3 行", "丙", OutcomeEmptyPinyin, "缺少拼音")
		if b.ImportedCount != 1 || b.SkippedCount != 1 || b.ErrorCount != 1 {
			t.Fatalf("unexpected counts: %+v", b.GetStats())
		}
		if b.ErrorReasons["缺少拼音"] != 1 || !strings.Contains(strings.Join(b.ErrorMessages, "\n"), "第 3 行") {
			t.Fatalf("unexpected error records: %+v", b.GetStats())
		}
	})

	t.Run("csv_short_row", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "short.csv")
		if err := os.WriteFile(p, []byte("text,pinyin\n短行\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		b := &BatchImporter{}
		_, _, errCount, err := b.ImportCSV(p, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		if errCount != 1 || b.ErrorReasons["缺少列"] != 1 {
			t.Fatalf("unexpected error stats: %+v", b.GetStats())
		}
		want := fmt.Sprintf("第 1 行: 列数不足 -> 缺少拼音列")
		if len(b.ErrorMessages) != 1 || b.ErrorMessages[0] != want {
			t.Fatalf("error messages = %q, want %q", b.ErrorMessages, want)
		}
	})
}

func TestBatch1GenerateRimeDictBytes(t *testing.T) {
	entries := []RimeEntry{
		{Text: "中国", Pinyin: "zhongguo"},
		{Text: "北京", Pinyin: "beijing"},
	}
	for _, includePinyin := range []bool{true, false} {
		p := filepath.Join(t.TempDir(), "out.txt")
		n, err := GenerateRimeDict(entries, p, includePinyin)
		if err != nil {
			t.Fatal(err)
		}
		if n != len(entries) {
			t.Fatalf("count = %d, want %d", n, len(entries))
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var want strings.Builder
		want.WriteString("# Rime 词库\n# 格式: 词条\t拼音\n# 来源: MSPinyin Dict\n\n")
		for _, e := range entries {
			want.WriteString(e.Text)
			if includePinyin && e.Pinyin != "" {
				want.WriteString("\t")
				want.WriteString(e.Pinyin)
			}
			want.WriteString("\n")
		}
		if string(b) != want.String() {
			t.Fatalf("output mismatch:\n got %q\nwant %q", b, want.String())
		}
	}

	if _, err := GenerateRimeDict(entries, t.TempDir(), true); err == nil {
		t.Fatal("expected error when output path is a directory")
	}
}
