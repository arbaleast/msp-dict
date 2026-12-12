package format

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestSpecConstants(t *testing.T) {
	if Magic != "mschxudp" {
		t.Fatalf("Magic = %q, want mschxudp", Magic)
	}
	if HeaderSize != 0x40 || PhraseOffsetStart != 0x40 {
		t.Fatalf("HeaderSize/PhraseOffsetStart mismatch: 0x%x / 0x%x", HeaderSize, PhraseOffsetStart)
	}
	if HeaderFlag != 0x00600002 || HeaderVersion != 1 {
		t.Fatalf("HeaderFlag/Version mismatch: 0x%x / %d", HeaderFlag, HeaderVersion)
	}
	if EntryMagic != 0x00100010 || EntryFlag != 0x06 || EntryHeadBase != 16 || EntryHanziOffsetBase != 18 {
		t.Fatalf("Entry constants mismatch")
	}
	if MaxCodeUnits != 32 || MaxWordUnits != 64 || MaxCandidatePosition != 9 {
		t.Fatalf("Limits mismatch")
	}
}

func TestUTF16UnitsTable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"empty", "", 0},
		{"ascii", "abc", 3},
		{"bmp_cjk", "中国北京", 4},
		{"ext_a", "㐀㐁", 2},
		{"smp_emoji", "😀", 2},
		{"smp_cjk_ext_b", "\U00020000", 2},
		{"mixed_bmp_smp", "a😀b中\U00020000", 7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := UTF16Units(tc.in); got != tc.want {
				t.Errorf("UTF16Units(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestEncodeDecodeUTF16LETable(t *testing.T) {
	t.Run("valid_roundtrip", func(t *testing.T) {
		inputs := []string{"", "zhongguo", "中国", "测试😀词库\U00020000"}
		for _, in := range inputs {
			enc := EncodeUTF16LE(in)
			dec, ok := DecodeUTF16LE(enc)
			if !ok || dec != in {
				t.Errorf("roundtrip(%q): ok=%v dec=%q", in, ok, dec)
			}
		}
	})

	t.Run("invalid_bytes", func(t *testing.T) {
		bad := []struct {
			name string
			raw  []byte
		}{
			{"odd_length_1", []byte{0x41}},
			{"odd_length_3", []byte{0x41, 0x00, 0x42}},
			{"unpaired_high_surrogate", []byte{0x00, 0xD8}},
			{"unpaired_low_surrogate", []byte{0x00, 0xDC}},
			{"reversed_surrogate_pair", []byte{0x00, 0xDC, 0x00, 0xD8}},
			{"high_followed_by_bmp", []byte{0x00, 0xD8, 0x41, 0x00}},
		}
		for _, tc := range bad {
			t.Run(tc.name, func(t *testing.T) {
				if dec, ok := DecodeUTF16LE(tc.raw); ok {
					t.Errorf("expected failure for %s, got ok=true dec=%q", tc.name, dec)
				}
			})
		}
	})

	t.Run("valid_surrogate_pair_bytes", func(t *testing.T) {
		// U+1F600 = D83D DE00 in UTF-16
		var buf [4]byte
		binary.LittleEndian.PutUint16(buf[0:], 0xD83D)
		binary.LittleEndian.PutUint16(buf[2:], 0xDE00)
		dec, ok := DecodeUTF16LE(buf[:])
		if !ok || dec != "😀" {
			t.Fatalf("expected 😀, got ok=%v dec=%q", ok, dec)
		}
		if !bytes.Equal(EncodeUTF16LE("😀"), buf[:]) {
			t.Fatalf("EncodeUTF16LE mismatch")
		}
	})
}

func TestNormalizeAndValidatePinyinTable(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		norm  string
		valid bool
	}{
		{"plain", "zhongguo", "zhongguo", true},
		{"spaces_and_upper", "  Zhong Guo ", "zhongguo", true},
		{"consecutive_ascii_spaces", "zhong   guo", "zhongguo", true},
		{"tab_separator_not_folded", "zhong\tguo", "zhong\tguo", false},
		{"fullwidth_latin_rejected", "ｚｈｏｎｇ", "ｚｈｏｎｇ", false},
		{"tones_all", "zhōng guó lǚ yóu dà", "zhongguolvyouda", true},
		{"umlaut_tones", "ǖǘǚǜü", "vvvvv", true},
		{"apostrophe_separator", "xi'an", "xi'an", true},
		{"empty", "", "", false},
		{"whitespace_only", "   \t ", "", false},
		{"leading_quote", "'xian", "'xian", false},
		{"trailing_quote", "xian'", "xian'", false},
		{"double_quote", "xi''an", "xi''an", false},
		{"digits", "abc123", "abc123", false},
		{"punctuation", "zhong-guo", "zhong-guo", false},
		{"non_ascii_letter", "zhong国", "zhong国", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			norm := NormalizePinyin(tc.in)
			if norm != tc.norm {
				t.Errorf("NormalizePinyin(%q) = %q, want %q", tc.in, norm, tc.norm)
			}
			if got := IsValidPinyin(norm); got != tc.valid {
				t.Errorf("IsValidPinyin(%q) = %v, want %v", norm, got, tc.valid)
			}
		})
	}
}

func TestForbiddenAndSurrogateTable(t *testing.T) {
	t.Run("forbidden_chars", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
			want bool
		}{
			{"nul", "a\x00b", true},
			{"tab", "a\tb", true},
			{"lf", "a\nb", true},
			{"cr", "a\rb", true},
			{"unit_sep", "a\x1fb", true},
			{"del_0x7f", "a\x7fb", true},
			{"space_ok", "a b", false},
			{"cjk_ok", "正常词条", false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := HasForbiddenChar(tc.in); got != tc.want {
					t.Errorf("HasForbiddenChar(%q) = %v, want %v", tc.in, got, tc.want)
				}
			})
		}
	})

	t.Run("unpaired_surrogates", func(t *testing.T) {
		cases := []struct {
			name string
			in   string
			want bool
		}{
			{"valid_ascii", "hello", false},
			{"valid_cjk", "测试", false},
			{"valid_emoji", "😀", false},
			{"literal_fffd", "\uFFFD", false},
			{"invalid_utf8_ff", string([]byte{0xFF}), true},
			{"invalid_utf8_truncated", string([]byte{0xE4, 0xB8}), true},
			{"raw_utf8_surrogate_d800", string([]byte{0xED, 0xA0, 0x80}), true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := HasUnpairedSurrogate(tc.in); got != tc.want {
					t.Errorf("HasUnpairedSurrogate(%q) = %v, want %v", tc.name, got, tc.want)
				}
			})
		}
	})
}
