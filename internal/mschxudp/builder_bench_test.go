package mschxudp

import (
	"strconv"
	"testing"
)

// BenchmarkBuilderExpandVAliases measures the prepareEntries pipeline (dedupe,
// rank assignment, v-alias expansion) on deterministic synthetic data where
// ~15% of the entries carry a [jqxy]u code, matching the real full corpus.
func BenchmarkBuilderExpandVAliases(b *testing.B) {
	cases := []struct {
		name  string
		words []WordInput
	}{
		{"fresh_target_groups", benchWordsFreshTargets(100000)},
		{"pre_existing_target_groups", benchWordsExistingTargets(100000)},
		{"multi_source_collision", benchWordsMultiSource(100000)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			builder, err := NewBuilder(1700000000, RankModeFrequency)
			if err != nil {
				b.Fatal(err)
			}
			builder.AliasV = true
			builder.Words = tc.words
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = builder.prepareEntries()
			}
		})
	}
}

func benchWord(i int) string { return "表" + strconv.Itoa(i) }

func benchSuffix(i int) string {
	// Four base-26 letters keep every synthetic code unique and valid pinyin.
	var buf [4]byte
	v := i
	for j := 3; j >= 0; j-- {
		buf[j] = byte('a' + v%26)
		v /= 26
	}
	return string(buf[:])
}

// benchWordsFreshTargets is the regular full-corpus shape: one source entry per
// alias code, no pre-existing target group.
func benchWordsFreshTargets(n int) []WordInput {
	words := make([]WordInput, 0, n)
	for i := 0; i < n; i++ {
		code := "ci" + benchSuffix(i)
		if i%7 == 0 {
			code = "ju" + benchSuffix(i)
		}
		words = append(words, WordInput{Word: benchWord(i), Pinyin: code, Rank: n - i, Source: "base"})
	}
	return words
}

// benchWordsExistingTargets pairs every alias source with a hand-written jv
// entry, forcing the rankGroup merge path for each target group.
func benchWordsExistingTargets(n int) []WordInput {
	words := make([]WordInput, 0, 2*n)
	for i := 0; i < n; i++ {
		suffix := benchSuffix(i)
		words = append(words, WordInput{Word: benchWord(i), Pinyin: "ju" + suffix, Rank: n - i, Source: "base"})
		words = append(words, WordInput{Word: "作" + strconv.Itoa(i), Pinyin: "jv" + suffix, Rank: n / 2, Source: "base"})
	}
	return words
}

// benchWordsMultiSource makes juqu... and jvqu... both derive jvqv..., the
// collision that forces multi-source merging inside one target group.
func benchWordsMultiSource(n int) []WordInput {
	words := make([]WordInput, 0, 2*n)
	for i := 0; i < n; i++ {
		suffix := benchSuffix(i)
		words = append(words, WordInput{Word: benchWord(i), Pinyin: "juqu" + suffix, Rank: n - i, Source: "base"})
		words = append(words, WordInput{Word: "作" + strconv.Itoa(i), Pinyin: "jvqu" + suffix, Rank: n - i, Source: "base"})
	}
	return words
}
