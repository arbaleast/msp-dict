// Package format defines constants, limits, and UTF-16LE / pinyin helpers
// for the Windows 10/11 Microsoft Pinyin user-defined phrase binary format (mschxudp).
//
// It is the single source of truth shared by builder, parser, validator, canary,
// and release pipelines.
package format

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// File header constants.
const (
	Magic             = "mschxudp"
	HeaderSize        = 0x40
	HeaderFlag        = uint32(0x00600002)
	HeaderVersion     = uint32(1)
	PhraseOffsetStart = uint32(HeaderSize)

	OffProto             = 0
	OffFlag              = 8
	OffVersion           = 12
	OffPhraseOffsetStart = 16
	OffPhraseStart       = 20
	OffPhraseEnd         = 24
	OffPhraseCount       = 28
	OffTimestamp         = 32
	OffTimestampHigh     = 36
	OffReservedStart     = 40
)

// Record constants.
const (
	EntryMagic           = uint32(0x00100010)
	EntryHeadBase        = 16 // magic(4) + hanzi_offset(2) + position(1) + flag(1) + reserved(4, must be 0) + ts(4)
	EntryFlag            = uint8(0x06)
	EntryHanziOffsetBase = 18 // EntryHeadBase + 2 (0x0000 separator after pinyin)
	EntrySplit           = uint16(0x0000)
)

// Field limits (from imewlconverter MsChxUdpExporterBase).
const (
	MaxCodeUnits         = 32 // Pinyin max UTF-16 code units
	MaxWordUnits         = 64 // Phrase max UTF-16 code units
	MaxCandidatePosition = 9  // UI candidate box only displays 1..9
)

// Epoch2000Unix is 2000-01-01 00:00:00 UTC in Unix seconds.
const Epoch2000Unix = int64(946684800)

var toneReplacer = strings.NewReplacer(
	"ā", "a", "á", "a", "ǎ", "a", "à", "a",
	"ē", "e", "é", "e", "ě", "e", "è", "e",
	"ī", "i", "í", "i", "ǐ", "i", "ì", "i",
	"ō", "o", "ó", "o", "ǒ", "o", "ò", "o",
	"ū", "u", "ú", "u", "ǔ", "u", "ù", "u",
	"ǖ", "v", "ǘ", "v", "ǚ", "v", "ǜ", "v",
	"ü", "v",
)

// UTF16Units returns the number of UTF-16 code units in s (BMP=1, supplementary=2).
func UTF16Units(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// HasUnpairedSurrogate checks whether s contains invalid UTF-8 or surrogate runes
// (U+D800..U+DFFF) that cannot be represented as valid UTF-16LE.
func HasUnpairedSurrogate(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if r >= 0xD800 && r <= 0xDFFF {
			return true
		}
	}
	return false
}

// HasForbiddenChar reports whether s contains NUL or ASCII control characters
// (< 0x20 or 0x7F) that would break 0x0000-framed records.
func HasForbiddenChar(s string) bool {
	for _, r := range s {
		if r == 0 || r < 0x20 || r == 0x7F {
			return true
		}
	}
	return false
}

// IsValidPinyin reports whether code is a valid normalized pinyin string:
// non-empty, only ASCII lowercase a-z and ', no leading/trailing ' or ''.
func IsValidPinyin(code string) bool {
	if len(code) == 0 {
		return false
	}
	if code[0] == '\'' || code[len(code)-1] == '\'' {
		return false
	}
	prevQuote := false
	for i := 0; i < len(code); i++ {
		c := code[i]
		if c == '\'' {
			if prevQuote {
				return false
			}
			prevQuote = true
			continue
		}
		prevQuote = false
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// NormalizePinyin trims whitespace, removes spaces, lowercases, strips tone marks,
// and maps ü -> v. Non-pinyin characters are preserved for IsValidPinyin to reject.
func NormalizePinyin(pinyin string) string {
	s := strings.TrimSpace(pinyin)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ToLower(s)
	return toneReplacer.Replace(s)
}

// EncodeUTF16LE encodes s into little-endian UTF-16 bytes.
func EncodeUTF16LE(s string) []byte {
	units := utf16.Encode([]rune(s))
	buf := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[i*2:], u)
	}
	return buf
}

// DecodeUTF16LE decodes little-endian UTF-16 bytes to a UTF-8 string.
// Returns an error boolean false if byte length is odd or contains unpaired surrogates.
func DecodeUTF16LE(b []byte) (string, bool) {
	if len(b)%2 != 0 {
		return "", false
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	// Validate no unpaired surrogates.
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u <= 0xDBFF {
			if i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
				return "", false
			}
			i++
		} else if u >= 0xDC00 && u <= 0xDFFF {
			return "", false
		}
	}
	return string(utf16.Decode(units)), true
}
