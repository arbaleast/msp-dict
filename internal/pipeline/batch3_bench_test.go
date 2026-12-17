package pipeline

import (
	"os"
	"testing"
)

func batch3Corpus(b *testing.B, env string) string {
	b.Helper()
	path := os.Getenv(env)
	if path == "" {
		b.Skipf("%s is not set", env)
	}
	return path
}

// BenchmarkParseRime measures os.Open + streaming parsing, which is the
// Batch3 RunMerge ingestion shape.
func BenchmarkParseRime(b *testing.B) {
	path := batch3Corpus(b, "MSP_B3_RIME_CORPUS")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		f, err := os.Open(path)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := ParseRimeFromReader(f); err != nil {
			b.Fatal(err)
		}
		_ = f.Close()
	}
}

// BenchmarkParseExtended measures os.Open + streaming extended-dictionary parsing.
func BenchmarkParseExtended(b *testing.B) {
	path := batch3Corpus(b, "MSP_B3_EXT_CORPUS")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		f, err := os.Open(path)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := ParseExtendedDictFromReader(f); err != nil {
			b.Fatal(err)
		}
		_ = f.Close()
	}
}
