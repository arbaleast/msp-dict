package mschxudp

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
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
			return b.Build(), b.Stats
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

		data := b.Build()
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

	b.Build()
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

func TestParserMalformedInputsNoPanic(t *testing.T) {
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("中国", "zhongguo", 1, "base")
	b.AddWord("北京", "beijing", 1, "base")
	good := b.Build()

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
