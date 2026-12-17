package mschxudp

import (
	"os"
	"testing"
)

// BenchmarkAddFromText measures the thin file wrapper over the reader API on the
// 2M-line corpus prepared in /tmp/msp-dict-batch3-baseline/input.
func BenchmarkAddFromText(b *testing.B) {
	path := os.Getenv("MSP_B3_CORPUS")
	if path == "" {
		b.Skip("MSP_B3_CORPUS is not set")
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		builder, err := NewBuilder(1700000000, RankModeFrequency)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := builder.AddFromTextFile(path, TextFilterOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}
