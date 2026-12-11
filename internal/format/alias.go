package format

import (
	"strings"
	"unicode"
)

// vAliasReplacer rewrites the four spellings where standard pinyin writes "u"
// but the syllable is actually ü. Only j/q/x/y are in the table: after n/l the
// ü is already spelled "v" upstream (see toneReplacer), and gu/ku/hu/lu/nu keep
// their real u. A single pass keeps quju -> qvjv without combinatorial blow-up.
var vAliasReplacer = strings.NewReplacer("ju", "jv", "qu", "qv", "xu", "xv", "yu", "yv")

// VAliasCode returns the v-form alias for code and whether one should be emitted.
// It is idempotent: already-v codes (jv/lv/nv) and u-only codes (gu/ku/...)
// return ("", false), and invalid pinyin never produces an alias.
func VAliasCode(code string) (string, bool) {
	if !IsValidPinyin(code) {
		return "", false
	}
	alias := vAliasReplacer.Replace(code)
	if alias == code {
		return "", false
	}
	return alias, true
}

// ContainsVAliasPattern reports whether code contains a substring that
// VAliasCode would rewrite. It is allocation-free and used only to reserve an
// upper bound on alias capacity; over-estimating is harmless.
func ContainsVAliasPattern(code string) bool {
	return strings.Contains(code, "ju") || strings.Contains(code, "qu") ||
		strings.Contains(code, "xu") || strings.Contains(code, "yu")
}

// CanDeriveVAlias reports whether word may receive a v-form alias: it must
// contain at least one Han ideograph and no Latin letters, so mixed-script
// entries such as "Jupyter笔记" or "Ｊｕｐｙｔｅｒ笔记" keep working through
// their original code.
func CanDeriveVAlias(word string) bool {
	hasHan := false
	for _, r := range word {
		if isLatinLetter(r) {
			return false
		}
		if unicode.Is(unicode.Han, r) {
			hasHan = true
		}
	}
	return hasHan
}

// isLatinLetter covers ASCII and fullwidth Latin letters: a fullwidth keyboard
// produces the latter, and both mark a word as mixed-script.
func isLatinLetter(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		return true
	case r >= '\uFF21' && r <= '\uFF3A', r >= '\uFF41' && r <= '\uFF5A':
		return true
	}
	return false
}
