package mschxudp

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/format"
)

func TestNewBuilderValidation(t *testing.T) {
	if _, err := NewBuilder(0, RankMode("invalid")); err == nil {
		t.Fatal("expected error for invalid rank mode")
	}
	b, err := NewBuilder(1700000000, "")
	if err != nil || b.RankMode != RankModeFrequency {
		t.Fatalf("expected default frequency rank mode, got %v, err=%v", b.RankMode, err)
	}
}

func TestBuilderFrequencyAndPositionModes(t *testing.T) {
	t.Run("frequency_mode_base_before_extended_and_determinism", func(t *testing.T) {
		buildOnce := func() ([]byte, BuildStats) {
			b, err := NewBuilder(1700000000, RankModeFrequency)
			if err != nil {
				t.Fatal(err)
			}
			b.AddWord("中国", "zhongguo", 100, "base")
			b.AddWord("忠国", "zhongguo", 50, "base")
			b.AddWord("扩展词", "zhongguo", 99999, "moegirl")
			b.AddWord("😀表情", "biaoqing", 10, "base")
			// Duplicate with higher freq should win
			b.AddWord("忠国", "zhongguo", 200, "base")
			return mustBuildChecked(b), b.Stats
		}

		d1, st1 := buildOnce()
		d2, _ := buildOnce()
		if !bytes.Equal(d1, d2) {
			t.Fatalf("expected deterministic binary output")
		}
		if st1.Reasons["duplicate"] != 1 || st1.Accepted != 4 {
			t.Fatalf("unexpected stats: %+v", st1)
		}

		p := NewParser()
		cnt, err := p.ParseBytes(d1, true)
		if err != nil || cnt != 4 {
			t.Fatalf("strict parse failed: cnt=%d err=%v", cnt, err)
		}
		var zg []DictEntry
		for _, e := range p.Entries {
			if e.Pinyin == "zhongguo" {
				zg = append(zg, e)
			}
		}
		if len(zg) != 3 || zg[0].Text != "忠国" || zg[1].Text != "中国" || zg[2].Text != "扩展词" {
			t.Fatalf("unexpected zhongguo ordering: %+v", zg)
		}
	})

	t.Run("position_mode_explicit_and_errors", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModePosition)
		if err != nil {
			t.Fatal(err)
		}
		b.AddWord("甲", "jia", 2, "base")
		b.AddWord("乙", "jia", 1, "base")
		b.AddWord("零位", "jia", 0, "base")
		b.AddWord("十位", "jia", 10, "base")
		b.AddWord("冲突", "jia", 2, "base")

		data := mustBuildChecked(b)
		if b.Stats.Accepted != 2 {
			t.Fatalf("expected 2 accepted, got %d", b.Stats.Accepted)
		}
		if b.Stats.Reasons["invalid_position"] != 1 ||
			b.Stats.Reasons["candidate_overflow"] != 1 ||
			b.Stats.Reasons["duplicate_position"] != 1 {
			t.Fatalf("unexpected position reasons: %+v", b.Stats.Reasons)
		}

		p := NewParser()
		if _, err := p.ParseBytes(data, true); err != nil {
			t.Fatal(err)
		}
		if p.Entries[0].Text != "乙" || p.Entries[0].Rank != 1 || p.Entries[1].Text != "甲" || p.Entries[1].Rank != 2 {
			t.Fatalf("unexpected position ordering: %+v", p.Entries)
		}
	})
}

func TestBuilderCleaningTable(t *testing.T) {
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("", "kong", 1, "base")
	b.AddWord("无拼音", "", 1, "base")
	b.AddWord("非法拼音", "abc123", 1, "base")
	b.AddWord("控制\x00词", "kongzhi", 1, "base")
	b.AddWord("代理", string([]byte{0xFF}), 1, "base")
	b.AddWord("拼音超长", strings.Repeat("a", 33), 1, "base")
	b.AddWord(strings.Repeat("字", 65), "zichang", 1, "base")
	for i := 0; i < 11; i++ {
		b.AddWord(string(rune('词'+i)), "ci", 100-i, "base")
	}

	mustBuildChecked(b)
	wantReasons := map[string]int{
		"empty_word":         1,
		"empty_pinyin":       1,
		"invalid_pinyin":     1,
		"illegal_char":       1,
		"unpaired_surrogate": 1,
		"code_too_long":      1,
		"word_too_long":      1,
		"candidate_overflow": 2,
	}
	for k, want := range wantReasons {
		if b.Stats.Reasons[k] != want {
			t.Errorf("reason %q = %d, want %d", k, b.Stats.Reasons[k], want)
		}
	}
	if b.Stats.Accepted != 9 {
		t.Errorf("Accepted = %d, want 9", b.Stats.Accepted)
	}
	if !strings.Contains(b.Stats.Summary(), "接收 9 条") {
		t.Errorf("unexpected summary: %s", b.Stats.Summary())
	}
}

func TestAddFromTextFileQuotasAndFilters(t *testing.T) {
	dir := t.TempDir()
	txt := filepath.Join(dir, "in.txt")
	content := strings.Join([]string{
		"# comment",
		"",
		"的\tde\t1000\tbase\r",
		"中国\tzhongguo\t500\tbase",
		"超长基础词条测试九字\tchaochang\t400\tbase",
		"低频\tdipin\t1\tbase",
		"萌娘一\tmengniangyi\t1\tmoegirl",
		"萌娘二\tmengnianger\t1\tmoegirl",
		"萌娘超长六字词\tmengniangliu\t1\tmoegirl",
	}, "\n")
	if err := os.WriteFile(txt, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	b, _ := NewBuilder(1700000000, RankModeFrequency)
	minFreq := 10
	maxUnits := 8
	limit := 4
	ratio := 0.5
	n, err := b.AddFromTextFile(txt, TextFilterOptions{
		MinFreq:              &minFreq,
		ExcludeSingle:        true,
		MaxWordUnits:         &maxUnits,
		Limit:                &limit,
		ExtendedRatio:        &ratio,
		ExtendedMaxWordUnits: 5,
		ExtendedMinWordUnits: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Only 中国 qualifies in base (1), plus ext filtered by MinFreq=10 (0) => 1
	if n != 1 {
		t.Fatalf("expected 1 selected with minFreq=10, got %d", n)
	}

	// Test fallback: base insufficient, ext fills remaining limit
	b2, _ := NewBuilder(1700000000, RankModeFrequency)
	limit2 := 3
	ratio2 := 0.34 // extCap=1, base has 1, so ext fills remaining 2
	n2, err := b2.AddFromTextFile(txt, TextFilterOptions{
		ExcludeSingle:        true,
		MaxWordUnits:         &maxUnits,
		Limit:                &limit2,
		ExtendedRatio:        &ratio2,
		ExtendedMaxWordUnits: 5,
		ExtendedMinWordUnits: 2,
	})
	if err != nil || n2 != 3 {
		t.Fatalf("expected 3 selected with fallback, got %d, err=%v", n2, err)
	}
}

// TestAddFromTextFileOverlongPinyin verifies the TSV ingestion path normalizes
// pinyin and drops syllables longer than MaxCodeUnits with an exact counter.
func TestAddFromTextFileOverlongPinyin(t *testing.T) {
	dir := t.TempDir()
	txt := filepath.Join(dir, "in.txt")
	content := strings.Join([]string{
		"长音节\t" + strings.Repeat("a", 33) + "\t100\tbase",
		"正常词\tzhongguo\t100\tbase",
	}, "\n")
	if err := os.WriteFile(txt, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	n, err := b.AddFromTextFile(txt, TextFilterOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Selection keeps both rows; overlong pinyin is dropped later in prepareEntries.
	if n != 2 {
		t.Fatalf("selected=%d, want 2", n)
	}
	// TSV ingestion now uses the single normalization entry point.
	if len(b.Words) != 2 || b.Words[0].Pinyin != strings.Repeat("a", 33) || b.Words[1].Pinyin != "zhongguo" {
		t.Fatalf("unexpected words after normalization: %+v", b.Words)
	}
	// Build applies the MaxCodeUnits guard: the overlong syllable is dropped.
	mustBuildChecked(b)
	if got := b.Stats.Reasons["code_too_long"]; got != 1 {
		t.Fatalf("code_too_long=%d, want 1", got)
	}
	if b.Stats.Accepted != 1 {
		t.Fatalf("Accepted=%d, want 1", b.Stats.Accepted)
	}
}

func TestParserMalformedInputsNoPanic(t *testing.T) {
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("中国", "zhongguo", 1, "base")
	b.AddWord("北京", "beijing", 1, "base")
	good := mustBuildChecked(b)

	cases := []struct {
		name     string
		mutate   func([]byte) []byte
		wantCat  string
		wantWarn bool
	}{
		{
			name:    "too_small",
			mutate:  func(d []byte) []byte { return d[:16] },
			wantCat: "format",
		},
		{
			name: "bad_magic",
			mutate: func(d []byte) []byte {
				c := append([]byte(nil), d...)
				copy(c[0:8], "badmagic")
				return c
			},
			wantCat: "format",
		},
		{
			name: "count_too_large",
			mutate: func(d []byte) []byte {
				c := append([]byte(nil), d...)
				binary.LittleEndian.PutUint32(c[format.OffPhraseCount:], 999999)
				return c
			},
			wantCat: "corruption",
		},
		{
			name: "phrase_end_overflow",
			mutate: func(d []byte) []byte {
				c := append([]byte(nil), d...)
				binary.LittleEndian.PutUint32(c[format.OffPhraseEnd:], uint32(len(c)+100))
				return c
			},
			wantCat: "corruption",
		},
		{
			name: "non_monotonic_offsets",
			mutate: func(d []byte) []byte {
				c := append([]byte(nil), d...)
				binary.LittleEndian.PutUint32(c[format.PhraseOffsetStart:], 10)
				binary.LittleEndian.PutUint32(c[format.PhraseOffsetStart+4:], 5)
				return c
			},
			wantCat: "corruption",
		},
		{
			name: "bad_entry_magic",
			mutate: func(d []byte) []byte {
				c := append([]byte(nil), d...)
				ps := binary.LittleEndian.Uint32(c[format.OffPhraseStart:])
				c[ps] = 0xFF
				return c
			},
			wantCat: "corruption",
		},
		{
			name: "trailing_bytes_non_strict_warning",
			mutate: func(d []byte) []byte {
				return append(append([]byte(nil), d...), 0xAA, 0xBB)
			},
			wantWarn: true,
		},
		{
			name: "unpaired_surrogate_in_word_utf16le",
			mutate: func(d []byte) []byte {
				c := append([]byte(nil), d...)
				ps := int(binary.LittleEndian.Uint32(c[format.OffPhraseStart:]))
				hanziOff := int(binary.LittleEndian.Uint16(c[ps+4:]))
				// Overwrite first UTF-16LE code unit of word with unpaired high surrogate 0xD800
				binary.LittleEndian.PutUint16(c[ps+hanziOff:], 0xD800)
				return c
			},
			wantCat: "corruption",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.mutate(good)
			p := NewParser()
			_, err := p.ParseBytes(data, true)
			if tc.wantCat != "" {
				if err == nil {
					t.Fatalf("expected strict error for %s", tc.name)
				}
				fe, ok := err.(*FormatError)
				if !ok || fe.Category != tc.wantCat {
					t.Fatalf("expected FormatError category %q, got %T (%v)", tc.wantCat, err, err)
				}
			} else if err != nil {
				t.Fatalf("unexpected strict error: %v", err)
			}
			if tc.wantWarn && len(p.Warnings) == 0 {
				t.Errorf("expected warning for %s", tc.name)
			}
		})
	}
}

func TestParserRealWubiSampleFixture(t *testing.T) {
	fixture := filepath.Join("..", "..", "testdata", "mschxudp_wubi_sample.dat")
	p := NewParser()
	cnt, err := p.Load(fixture, true)
	if err != nil {
		t.Fatalf("strict load of real fixture failed: %v", err)
	}
	if cnt == 0 || p.GetEntryCount() != cnt || p.GetFileSize() == 0 {
		t.Fatalf("unexpected fixture stats: cnt=%d size=%d", cnt, p.GetFileSize())
	}
	texts := p.GetAllTexts()
	if len(texts) != cnt {
		t.Fatalf("GetAllTexts len %d != %d", len(texts), cnt)
	}
	if _, ok := p.FindByText(texts[0]); !ok {
		t.Fatalf("FindByText failed for first entry %q", texts[0])
	}
	if _, ok := p.FindByText("不存在的词条XYZ"); ok {
		t.Fatalf("FindByText should return false for missing entry")
	}
}

func TestAC_F16_BuildRoundTripByteLayout(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AddWord("中国", "zhongguo", 500, "base")
	b.AddWord("测试", "ceshi", 300, "base")

	data, err := b.BuildChecked()
	if err != nil {
		t.Fatalf("BuildChecked failed: %v", err)
	}
	if got := binary.LittleEndian.Uint32(data[format.OffFlag:]); got != format.HeaderFlag {
		t.Fatalf("OffFlag = 0x%08x, want 0x%08x", got, format.HeaderFlag)
	}
	if got := binary.LittleEndian.Uint32(data[format.OffVersion:]); got != format.HeaderVersion {
		t.Fatalf("OffVersion = %d, want %d", got, format.HeaderVersion)
	}
	if got := binary.LittleEndian.Uint32(data[format.OffPhraseOffsetStart:]); got != format.PhraseOffsetStart {
		t.Fatalf("OffPhraseOffsetStart = 0x%x, want 0x%x", got, format.PhraseOffsetStart)
	}
	phraseStart := binary.LittleEndian.Uint32(data[format.OffPhraseStart:])
	if phraseStart != format.PhraseOffsetStart+4*2 {
		t.Fatalf("OffPhraseStart = 0x%x, want 0x%x", phraseStart, format.PhraseOffsetStart+8)
	}
	phraseEnd := binary.LittleEndian.Uint32(data[format.OffPhraseEnd:])
	if int(phraseEnd) != len(data) {
		t.Fatalf("OffPhraseEnd = %d, want %d", phraseEnd, len(data))
	}
	if got := binary.LittleEndian.Uint32(data[format.OffPhraseCount:]); got != 2 {
		t.Fatalf("OffPhraseCount = %d, want 2", got)
	}
	off0 := binary.LittleEndian.Uint32(data[format.PhraseOffsetStart:])
	off1 := binary.LittleEndian.Uint32(data[format.PhraseOffsetStart+4:])
	if off0 != 0 {
		t.Fatalf("offset[0] = %d, want 0", off0)
	}

	p := NewParser()
	cnt, err := p.ParseBytes(data, true)
	if err != nil || cnt != 2 {
		t.Fatalf("ParseBytes failed: cnt=%d err=%v", cnt, err)
	}
	offsets := []uint32{off0, off1, phraseEnd - phraseStart}
	for i, e := range p.Entries {
		pos := int(phraseStart + offsets[i])
		hanziOff := binary.LittleEndian.Uint16(data[pos+4:])
		wantHanziOff := uint16(format.EntryHanziOffsetBase + len(format.EncodeUTF16LE(e.Pinyin)))
		if hanziOff != wantHanziOff {
			t.Fatalf("entry[%d] hanzi_offset = %d, want %d", i, hanziOff, wantHanziOff)
		}
		entrySize := offsets[i+1] - offsets[i]
		wantSize := uint32(format.EntryHeadBase + len(format.EncodeUTF16LE(e.Pinyin)) + 2 + len(format.EncodeUTF16LE(e.Text)) + 2)
		if entrySize != wantSize {
			t.Fatalf("entry[%d] size = %d, want %d", i, entrySize, wantSize)
		}
	}
}

func TestAC_F17_EmptyDictionary64Bytes(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	data, err := b.BuildChecked()
	if err != nil {
		t.Fatalf("empty BuildChecked failed: %v", err)
	}
	if len(data) != format.HeaderSize {
		t.Fatalf("len(data) = %d, want %d", len(data), format.HeaderSize)
	}
	if got := binary.LittleEndian.Uint32(data[format.OffPhraseStart:]); got != format.HeaderSize {
		t.Fatalf("phrase_start = 0x%x, want 0x%x", got, format.HeaderSize)
	}
	if got := binary.LittleEndian.Uint32(data[format.OffPhraseEnd:]); got != format.HeaderSize {
		t.Fatalf("phrase_end = 0x%x, want 0x%x", got, format.HeaderSize)
	}
	if got := binary.LittleEndian.Uint32(data[format.OffPhraseCount:]); got != 0 {
		t.Fatalf("phrase_count = %d, want 0", got)
	}

	p := NewParser()
	cnt, err := p.ParseBytes(data, true)
	if err != nil || cnt != 0 || len(p.Warnings) != 0 {
		t.Fatalf("ParseBytes empty failed: cnt=%d warn=%v err=%v", cnt, p.Warnings, err)
	}

	emptyPath := filepath.Join(t.TempDir(), "empty.dat")
	if err := b.Save(emptyPath); err != nil {
		t.Fatal(err)
	}
	if code := NewDatValidator(1700000000).Validate(emptyPath).ExitCode(); code != 0 {
		t.Fatalf("validator empty exit code = %d, want 0", code)
	}
}

func TestAC_F18_Uint32BoundsOverflow(t *testing.T) {
	if _, _, err := validateBinaryBounds(-1, 0); err == nil {
		t.Error("expected error for negative phrase_count")
	}
	if _, _, err := validateBinaryBounds(int(math.MaxUint32), 0); err == nil {
		t.Error("expected error when offset table exceeds uint32")
	}
	if _, _, err := validateBinaryBounds(1, uint64(math.MaxUint32)); err == nil {
		t.Error("expected error when total file size exceeds uint32")
	}
	ps, pe, err := validateBinaryBounds(1, 100)
	if err != nil || ps != format.PhraseOffsetStart+4 || pe != format.PhraseOffsetStart+104 {
		t.Fatalf("unexpected valid bounds result: ps=%d pe=%d err=%v", ps, pe, err)
	}
}

func TestAC_F19_TimestampBounds(t *testing.T) {
	if _, err := NewBuilder(5000000000, RankModeFrequency); err == nil {
		t.Fatal("expected NewBuilder to reject fileTS > MaxUint32")
	}
	if _, err := NewBuilder(-1, RankModeFrequency); err == nil {
		t.Fatal("expected NewBuilder to reject negative fileTS")
	}
	mutated := &Builder{Timestamp: 5000000000, RankMode: RankModeFrequency, Stats: NewBuildStats()}
	if _, err := mutated.BuildChecked(); err == nil {
		t.Fatal("expected BuildChecked to reject mutated Timestamp > MaxUint32")
	}

	b, err := NewBuilder(int64(math.MaxUint32), RankModeFrequency)
	if err != nil {
		t.Fatalf("valid uint32 max timestamp rejected: %v", err)
	}
	b.AddWord("测试", "ceshi", 100, "base")
	p := filepath.Join(t.TempDir(), "max_ts.dat")
	if err := b.Save(p); err != nil {
		t.Fatalf("Save with MaxUint32 timestamp failed: %v", err)
	}
	rep := NewDatValidator(int64(math.MaxUint32)).Validate(p)
	if rep.ExitCode() != 0 {
		t.Fatalf("validator exit code = %d, issues=%+v", rep.ExitCode(), rep.Issues)
	}
}

func aliasPositions(t *testing.T, data []byte, codes ...string) map[string][]int {
	t.Helper()
	p := NewParser()
	if _, err := p.ParseBytes(data, false); err != nil {
		t.Fatalf("parse aliased build: %v", err)
	}
	wanted := make(map[string]bool, len(codes))
	out := make(map[string][]int, len(codes))
	for _, c := range codes {
		wanted[c] = true
		out[c] = []int{}
	}
	for _, e := range p.Entries {
		if wanted[e.Pinyin] {
			out[e.Pinyin] = append(out[e.Pinyin], e.Rank)
		}
	}
	return out
}

func TestBuilderAliasVDefaultOffByteStable(t *testing.T) {
	rows := []string{
		"微软探针乙\tju\t9000",
		"微软探针丙\tlv\t9000",
		"微软探针甲\tjv\t9000",
		"微软探针决\tjve\t9000",
		"微软探针卷\tjvan\t9000",
		"微软探针语\tyv\t9000",
		"微软探针有趣\tyouqv\t9000",
		"微软探针屈居\tqvjv\t9000",
		"微软探针丁\tju\t8000",
		"微软探针丁\tjv\t8000",
		"微软探针顺一\tjv\t7000",
		"微软探针顺二\tjv\t6000",
		"微软探针顺三\tjv\t5000",
	}
	path := filepath.Join(t.TempDir(), "probe.txt")
	if err := os.WriteFile(path, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := NewBuilder(1765324800, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	if b.AliasV {
		t.Fatal("AliasV must default to false")
	}
	if _, err := b.AddFromTextFile(path, TextFilterOptions{ExtendedMaxWordUnits: 6, ExtendedMinWordUnits: 2}); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(mustBuildChecked(b))
	const want = "9461691a699886c529e9abeed51956f0384e1febf6a2220b1abd074694054377"
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("default-off output drifted: sha256=%s want=%s", got, want)
	}
	if b.Stats.Aliases != 0 || b.Stats.Accepted != 13 {
		t.Fatalf("default-off stats = %+v, want aliases=0 accepted=13", b.Stats)
	}
}

func TestBuilderVAliasExpansion(t *testing.T) {
	build := func() ([]byte, BuildStats) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		b.AddWord("举", "ju", 100, "base")
		b.AddWord("居", "ju", 90, "base")
		return mustBuildChecked(b), b.Stats
	}
	d1, st := build()
	d2, _ := build()
	if !bytes.Equal(d1, d2) {
		t.Fatal("aliased build must be deterministic")
	}
	if st.Aliases != 2 || st.Accepted != 4 {
		t.Fatalf("stats = %+v, want aliases=2 accepted=4", st)
	}
	got := aliasPositions(t, d1, "ju", "jv")
	if len(got["ju"]) != 2 || got["ju"][0] != 1 || got["ju"][1] != 2 {
		t.Fatalf("ju positions = %v, want [1 2]", got["ju"])
	}
	if len(got["jv"]) != 2 || got["jv"][0] != 1 || got["jv"][1] != 2 {
		t.Fatalf("jv positions = %v, want [1 2]", got["jv"])
	}
}

func TestBuilderVAliasDoesNotConsumeQuota(t *testing.T) {
	rows := "举\tju\t100\n词\tci\t90\n语\tyu\t80\n"
	path := filepath.Join(t.TempDir(), "quota.txt")
	if err := os.WriteFile(path, []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	limit := 3
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	selected, err := b.AddFromTextFile(path, TextFilterOptions{
		Limit:                &limit,
		ExtendedMaxWordUnits: 6,
		ExtendedMinWordUnits: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if selected != 3 {
		t.Fatalf("selected = %d, want 3", selected)
	}
	data := mustBuildChecked(b)
	if b.Stats.Aliases != 2 || b.Stats.Accepted != 5 {
		t.Fatalf("stats = %+v, want aliases=2 accepted=5", b.Stats)
	}
	p := NewParser()
	if _, err := p.ParseBytes(data, false); err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, e := range p.Entries {
		seen[e.Pinyin+"/"+e.Text] = true
	}
	for _, key := range []string{"ju/举", "ci/词", "yu/语", "jv/举", "yv/语"} {
		if !seen[key] {
			t.Fatalf("missing entry %q in aliased build: %v", key, seen)
		}
	}
}

func TestBuilderVAliasCandidateLimits(t *testing.T) {
	t.Run("per_code_overflow_unchanged", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		words := []string{"甲", "乙", "丙", "丁", "戊", "己", "庚", "辛", "壬", "癸", "子", "丑"}
		for i, w := range words {
			b.AddWord(w+"词", "ju", 100-i, "base")
		}
		data := mustBuildChecked(b)
		got := aliasPositions(t, data, "ju", "jv")
		if len(got["ju"]) != 9 || len(got["jv"]) != 9 {
			t.Fatalf("ju=%d jv=%d, want 9/9", len(got["ju"]), len(got["jv"]))
		}
		if b.Stats.Aliases != 9 {
			t.Fatalf("aliases = %d, want 9", b.Stats.Aliases)
		}
		if b.Stats.Reasons["candidate_overflow"] != 3 {
			t.Fatalf("candidate_overflow = %d, want 3", b.Stats.Reasons["candidate_overflow"])
		}
	})

	t.Run("existing_target_pair_is_idempotent", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		b.AddWord("举", "ju", 100, "base")
		b.AddWord("举", "jv", 100, "base")
		data := mustBuildChecked(b)
		if b.Stats.Aliases != 0 || b.Stats.Accepted != 2 {
			t.Fatalf("stats = %+v, want aliases=0 accepted=2", b.Stats)
		}
		got := aliasPositions(t, data, "jv")
		if len(got["jv"]) != 1 || got["jv"][0] != 1 {
			t.Fatalf("jv positions = %v, want [1]", got["jv"])
		}
	})

	t.Run("existing_target_group_reranks", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		b.AddWord("旧词", "jv", 50, "base")
		b.AddWord("举", "ju", 100, "base")
		data := mustBuildChecked(b)
		if b.Stats.Aliases != 1 || b.Stats.Accepted != 3 {
			t.Fatalf("stats = %+v, want aliases=1 accepted=3", b.Stats)
		}
		got := aliasPositions(t, data, "jv")
		if len(got["jv"]) != 2 || got["jv"][0] != 1 || got["jv"][1] != 2 {
			t.Fatalf("jv positions = %v, want [1 2]", got["jv"])
		}
	})

	t.Run("merged_group_truncates_at_nine", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		for i, w := range []string{"旧甲", "旧乙", "旧丙", "旧丁", "旧戊", "旧己", "旧庚", "旧辛", "旧壬"} {
			b.AddWord(w, "jv", 10+i, "base")
		}
		for _, w := range []string{"新甲", "新乙", "新丙", "新丁", "新戊"} {
			b.AddWord(w, "ju", 100, "base")
		}
		data := mustBuildChecked(b)
		got := aliasPositions(t, data, "jv")
		if len(got["jv"]) != 9 {
			t.Fatalf("jv group size = %d, want 9", len(got["jv"]))
		}
		for i, pos := range got["jv"] {
			if pos != i+1 {
				t.Fatalf("jv positions = %v, want 1..9 without duplicates", got["jv"])
			}
		}
		if b.Stats.Aliases != 5 {
			t.Fatalf("surviving aliases = %d, want 5", b.Stats.Aliases)
		}
		if b.Stats.Reasons["candidate_overflow"] != 5 {
			t.Fatalf("candidate_overflow = %d, want 5", b.Stats.Reasons["candidate_overflow"])
		}
	})
}

func TestBuilderVAliasSkipsMixedScriptWords(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	b.AddWord("Jupyter笔记", "jupyterbiji", 100, "base")
	b.AddWord("Query优化", "queryyouhua", 90, "base")
	data := mustBuildChecked(b)
	got := aliasPositions(t, data, "jupyterbiji", "queryyouhua")
	if len(got["jupyterbiji"]) != 1 || len(got["queryyouhua"]) != 1 {
		t.Fatalf("mixed-script entries changed: %v", got)
	}
	if b.Stats.Aliases != 0 || b.Stats.Accepted != 2 {
		t.Fatalf("stats = %+v, want aliases=0 accepted=2", b.Stats)
	}
}

func TestBuilderVAliasPositionModeMirrors(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModePosition)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	b.AddWord("举", "ju", 1, "base")
	b.AddWord("居", "ju", 2, "base")
	data := mustBuildChecked(b)
	if b.Stats.Aliases != 2 || b.Stats.Accepted != 4 {
		t.Fatalf("stats = %+v, want aliases=2 accepted=4", b.Stats)
	}
	got := aliasPositions(t, data, "jv")
	if len(got["jv"]) != 2 || got["jv"][0] != 1 || got["jv"][1] != 2 {
		t.Fatalf("jv positions = %v, want [1 2]", got["jv"])
	}
}

func TestBuilderVAliasPositionConflictKeepsAuthoredEntries(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModePosition)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	b.AddWord("居", "ju", 1, "base")
	b.AddWord("局", "ju", 2, "base")
	b.AddWord("聚", "jv", 1, "base")
	b.AddWord("巨", "jv", 2, "base")
	data := mustBuildChecked(b)

	p := NewParser()
	if _, err := p.ParseBytes(data, false); err != nil {
		t.Fatal(err)
	}
	type pair struct {
		word string
		pos  int
	}
	var jv []pair
	for _, e := range p.Entries {
		if e.Pinyin == "jv" {
			jv = append(jv, pair{word: e.Text, pos: e.Rank})
		}
	}
	want := []pair{{"聚", 1}, {"巨", 2}}
	if len(jv) != len(want) {
		t.Fatalf("jv entries = %+v, want %+v", jv, want)
	}
	for i := range want {
		if jv[i] != want[i] {
			t.Fatalf("jv entries = %+v, want %+v", jv, want)
		}
	}
	if b.Stats.Aliases != 0 {
		t.Fatalf("aliases = %d, want 0 (conflicting aliases must be dropped)", b.Stats.Aliases)
	}
	if b.Stats.Accepted != 4 {
		t.Fatalf("accepted = %d, want 4 authored entries", b.Stats.Accepted)
	}
	if b.Stats.Reasons["candidate_overflow"] != 2 {
		t.Fatalf("candidate_overflow = %d, want 2", b.Stats.Reasons["candidate_overflow"])
	}
	if b.Stats.Reasons["duplicate_position"] != 0 {
		t.Fatalf("duplicate_position = %d, want 0 (alias drops must use candidate_overflow)", b.Stats.Reasons["duplicate_position"])
	}
}

func TestBuilderVAliasMirrorsWordOrder(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	b.AddWord("扩展词", "ju", 999, "moegirl")
	b.AddWord("举", "ju", 10, "base")
	b.AddWord("居", "ju", 5, "base")
	data := mustBuildChecked(b)

	p := NewParser()
	if _, err := p.ParseBytes(data, false); err != nil {
		t.Fatal(err)
	}
	type pair struct {
		word string
		pos  int
	}
	var ju, jv []pair
	for _, e := range p.Entries {
		switch e.Pinyin {
		case "ju":
			ju = append(ju, pair{word: e.Text, pos: e.Rank})
		case "jv":
			jv = append(jv, pair{word: e.Text, pos: e.Rank})
		}
	}
	want := []pair{{"举", 1}, {"居", 2}, {"扩展词", 3}}
	if !reflect.DeepEqual(ju, want) {
		t.Fatalf("ju (word,pos) = %+v, want %+v", ju, want)
	}
	if !reflect.DeepEqual(jv, want) {
		t.Fatalf("jv (word,pos) = %+v, want %+v (must mirror ju)", jv, want)
	}
	if b.Stats.Aliases != 3 {
		t.Fatalf("aliases = %d, want 3", b.Stats.Aliases)
	}
}

func TestBuilderVAliasFrequencyTruncatesLowRankAlias(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	for i, w := range []string{"旧甲", "旧乙", "旧丙", "旧丁", "旧戊", "旧己", "旧庚", "旧辛", "旧壬"} {
		b.AddWord(w, "jv", 100-i, "base")
	}
	b.AddWord("低词频", "ju", 1, "base")
	data := mustBuildChecked(b)

	p := NewParser()
	if _, err := p.ParseBytes(data, false); err != nil {
		t.Fatal(err)
	}
	var jvWords []string
	for _, e := range p.Entries {
		if e.Pinyin == "jv" {
			jvWords = append(jvWords, e.Text)
		}
	}
	if len(jvWords) != 9 {
		t.Fatalf("jv group = %d entries, want 9", len(jvWords))
	}
	for _, w := range jvWords {
		if w == "低词频" {
			t.Fatalf("low-rank alias must be truncated, got %v", jvWords)
		}
	}
	if b.Stats.Aliases != 0 {
		t.Fatalf("aliases = %d, want 0 (alias truncated)", b.Stats.Aliases)
	}
	if b.Stats.Reasons["candidate_overflow"] != 1 {
		t.Fatalf("candidate_overflow = %d, want 1", b.Stats.Reasons["candidate_overflow"])
	}
}

func TestBuilderVAliasMultiSourceCollision(t *testing.T) {
	t.Run("two_sources_one_alias_code", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		b.AddWord("聚趣", "juqu", 100, "base")
		b.AddWord("聚趣", "jvqu", 100, "base")
		data := mustBuildChecked(b)

		p := NewParser()
		if _, err := p.ParseBytes(data, false); err != nil {
			t.Fatal(err)
		}
		var positions []int
		for _, e := range p.Entries {
			if e.Pinyin == "jvqv" {
				positions = append(positions, e.Rank)
			}
		}
		if len(positions) != 1 || positions[0] != 1 {
			t.Fatalf("jvqv positions = %v, want [1]", positions)
		}
		if b.Stats.Aliases != 1 {
			t.Fatalf("aliases = %d, want 1", b.Stats.Aliases)
		}
		if b.Stats.Reasons["candidate_overflow"] != 0 {
			t.Fatalf("candidate_overflow = %d, want 0 (same word must dedup, not truncate)", b.Stats.Reasons["candidate_overflow"])
		}
	})

	t.Run("two_full_groups_truncate_to_nine", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		words := []string{"甲", "乙", "丙", "丁", "戊", "己", "庚", "辛", "壬"}
		for i, w := range words {
			b.AddWord(w+"聚", "juqu", 100-i, "base")
			b.AddWord(w+"局", "jvqu", 90-i, "base")
		}
		data := mustBuildChecked(b)

		p := NewParser()
		if _, err := p.ParseBytes(data, false); err != nil {
			t.Fatal(err)
		}
		var positions []int
		for _, e := range p.Entries {
			if e.Pinyin == "jvqv" {
				positions = append(positions, e.Rank)
			}
		}
		if len(positions) != 9 {
			t.Fatalf("jvqv group = %d entries, want 9", len(positions))
		}
		for i, pos := range positions {
			if pos != i+1 {
				t.Fatalf("jvqv positions = %v, want 1..9 unique", positions)
			}
		}
		if b.Stats.Reasons["candidate_overflow"] != 9 {
			t.Fatalf("candidate_overflow = %d, want 9", b.Stats.Reasons["candidate_overflow"])
		}
		if b.Stats.Aliases != 9 {
			t.Fatalf("aliases = %d, want 9 (only surviving aliases are counted)", b.Stats.Aliases)
		}

		path := filepath.Join(t.TempDir(), "multi_source.dat")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, issue := range NewDatValidator(0).Validate(path).Issues {
			t.Fatalf("aliased build must validate clean, got %s: %s", issue.Code, issue.Message)
		}
	})

	t.Run("position_mode_collision_drops_alias", func(t *testing.T) {
		b, err := NewBuilder(1700000000, RankModePosition)
		if err != nil {
			t.Fatal(err)
		}
		b.AliasV = true
		b.AddWord("聚趣", "juqu", 1, "base")
		b.AddWord("局区", "jvqu", 1, "base")
		data := mustBuildChecked(b)

		p := NewParser()
		if _, err := p.ParseBytes(data, false); err != nil {
			t.Fatal(err)
		}
		type pair struct {
			word string
			pos  int
		}
		var got []pair
		for _, e := range p.Entries {
			if e.Pinyin == "jvqv" {
				got = append(got, pair{word: e.Text, pos: e.Rank})
			}
		}
		if want := []pair{{"局区", 1}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("jvqv entries = %+v, want %+v (one slot, deterministic winner)", got, want)
		}
		if b.Stats.Aliases != 1 {
			t.Fatalf("aliases = %d, want 1", b.Stats.Aliases)
		}
		if b.Stats.Accepted != 3 {
			t.Fatalf("accepted = %d, want 3 (two sources + one surviving alias)", b.Stats.Accepted)
		}
		if b.Stats.Reasons["candidate_overflow"] != 1 {
			t.Fatalf("candidate_overflow = %d, want 1", b.Stats.Reasons["candidate_overflow"])
		}
		if b.Stats.Reasons["duplicate_position"] != 0 {
			t.Fatalf("duplicate_position = %d, want 0 (alias drops must use candidate_overflow)", b.Stats.Reasons["duplicate_position"])
		}
	})
}
