package format

import "testing"

func TestVAliasCodeTable(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		alias string
		ok    bool
	}{
		{"ju", "ju", "jv", true},
		{"jue", "jue", "jve", true},
		{"juan", "juan", "jvan", true},
		{"jun", "jun", "jvn", true},
		{"qu", "qu", "qv", true},
		{"que", "que", "qve", true},
		{"xu", "xu", "xv", true},
		{"xue", "xue", "xve", true},
		{"yu", "yu", "yv", true},
		{"yuan", "yuan", "yvan", true},
		{"yue", "yue", "yve", true},
		{"yun", "yun", "yvn", true},
		{"apostrophe", "ju'an", "jv'an", true},
		{"multi_syllable", "juedui", "jvedui", true},
		{"multi_occurrence_single_alias", "quju", "qvjv", true},
		{"gu_unchanged", "gu", "", false},
		{"ku_unchanged", "ku", "", false},
		{"hu_unchanged", "hu", "", false},
		{"lu_unchanged", "lu", "", false},
		{"nu_unchanged", "nu", "", false},
		{"lv_unchanged", "lv", "", false},
		{"nv_unchanged", "nv", "", false},
		{"lve_unchanged", "lve", "", false},
		{"nve_unchanged", "nve", "", false},
		{"jv_idempotent", "jv", "", false},
		{"jve_idempotent", "jve", "", false},
		{"invalid_digits", "T2hangzhanlou", "", false},
		{"invalid_ascii_digits", "abc123", "", false},
		{"invalid_empty", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := VAliasCode(tc.in)
			if ok != tc.ok || got != tc.alias {
				t.Fatalf("VAliasCode(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.alias, tc.ok)
			}
		})
	}
}

func TestCanDeriveVAliasTable(t *testing.T) {
	cases := []struct {
		name string
		word string
		want bool
	}{
		{"single_han", "举", true},
		{"multi_han", "微软探针甲", true},
		{"han_with_digits", "T2航站楼", false},
		{"latin_and_han", "Jupyter笔记", false},
		{"fullwidth_latin_and_han", "Ｊｕｐｙｔｅｒ笔记", false},
		{"latin_space_han", "Query优化", false},
		{"latin_only", "abc", false},
		{"digits_only", "123", false},
		{"empty", "", false},
		{"emoji_only", "😀", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanDeriveVAlias(tc.word); got != tc.want {
				t.Fatalf("CanDeriveVAlias(%q) = %v, want %v", tc.word, got, tc.want)
			}
		})
	}
}
