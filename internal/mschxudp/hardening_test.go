package mschxudp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC-B22: an extension row seen first must not keep a higher-frequency base
// row tagged as extension after dedup. Base wins the source tag so extFlag
// ordering (base before ext) stays correct.
func TestHardeningDedupKeepsBaseSourcePriority(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	// Same (code, word) key; extension arrives first with higher rank.
	b.AddWord("银行", "yinhang", 999, "wiki")
	b.AddWord("银行", "yinhang", 1, "base")
	entries := b.prepareEntries()
	if len(entries) != 1 {
		t.Fatalf("expected 1 deduped entry, got %d", len(entries))
	}
	if entries[0].extFlag != 0 {
		t.Fatalf("base row must keep extFlag=0, got %d (source mislabeled)", entries[0].extFlag)
	}
}

// P2-2: AddFromTextFile strips a leading UTF-8 BOM so the first word is not
// polluted, matching Stage 2's input handling.
func TestHardeningAddFromTextFileStripsBOM(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in.txt")
	if err := os.WriteFile(path, []byte("\ufeff中国\tzhongguo\t100\tbase\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddFromTextFile(path, TextFilterOptions{}); err != nil {
		t.Fatal(err)
	}
	if len(b.Words) != 1 || strings.ContainsRune(b.Words[0].Word, '\ufeff') {
		t.Fatalf("BOM leaked into first word: %+v", b.Words)
	}
}

// AC-B19: BuildChecked returns an error (never panics) for oversized records
// that exceed the per-entry format limits.
func TestHardeningBuildCheckedNoPanicOnOversize(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	// Word far beyond MaxWordUnits (64) and code beyond MaxCodeUnits: cleaning
	// drops them, and BuildChecked must still succeed with a 64-byte empty DAT.
	b.AddWord(strings.Repeat("长", 100), strings.Repeat("a", 200), 1, "base")
	data, err := b.BuildChecked()
	if err != nil {
		t.Fatalf("BuildChecked returned error on cleanable oversize: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("BuildChecked produced empty data")
	}
}

// AC-V04: WriteManifest goes through a .part file and leaves no residue.
func TestHardeningWriteManifestAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "msp_lite_canary.json")
	m := CanaryManifest{
		Format: ManifestFormat, Profile: "lite", GeneratedAt: "2024-01-01T00:00:00Z",
		DatFile: "msp_lite_canary.dat", SHA256: strings.Repeat("a", 64), FileSize: 100,
	}
	if err := WriteManifest(path, m); err != nil {
		t.Fatalf("WriteManifest failed: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("manifest missing: %v", err)
	}
	parts, _ := filepath.Glob(filepath.Join(dir, "**", "*.part"))
	if len(parts) != 0 {
		t.Fatalf("leftover .part: %v", parts)
	}
}
