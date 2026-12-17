package crawler

import (
	"strings"

	"github.com/arbaleast/msp-dict/internal/format"
	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

// ResolvePinyin resolves pinyin for pure word strings using known character/word
// mappings. Words that cannot be reliably resolved are returned in unresolved
// rather than fabricating placeholder syllables.
func ResolvePinyin(words []string, extraMap map[string]string) (map[string]string, []string) {
	resolved := make(map[string]string)
	var unresolved []string

	lookup := func(key string) (string, bool) {
		if extraMap != nil {
			if py, ok := extraMap[key]; ok {
				return py, true
			}
		}
		if py, ok := mschxudp.CommonPinyinOf(key); ok {
			return py, true
		}
		return "", false
	}

	for _, w := range words {
		if w == "" {
			continue
		}
		if py, ok := lookup(w); ok {
			norm := format.NormalizePinyin(py)
			if format.IsValidPinyin(norm) {
				resolved[w] = norm
				continue
			}
		}
		var b strings.Builder
		allOK := true
		for _, r := range w {
			py, ok := lookup(string(r))
			if !ok {
				allOK = false
				break
			}
			b.WriteString(py)
		}
		if !allOK {
			unresolved = append(unresolved, w)
			continue
		}
		norm := format.NormalizePinyin(b.String())
		if !format.IsValidPinyin(norm) {
			unresolved = append(unresolved, w)
			continue
		}
		resolved[w] = norm
	}

	return resolved, unresolved
}
