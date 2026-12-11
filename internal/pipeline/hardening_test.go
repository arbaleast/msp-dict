package pipeline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC-B20/B21: build outputs go through .part + rename; a nested --summary
// parent is created; no .part residue remains on success.
func TestHardeningBuildReleasesAtomicAndSummaryDir(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	if err := os.WriteFile(fullTxt, []byte("中国\tzhongguo\t500\tbase\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(root, "dist")
	nestedSummary := filepath.Join(root, "deep", "nested", "build_summary.json")
	if err := BuildReleases(ReleaseOptions{
		Input: fullTxt, OutputDir: outDir, SummaryPath: nestedSummary, Timestamp: 1700000000,
	}); err != nil {
		t.Fatalf("BuildReleases failed: %v", err)
	}
	if _, err := os.Stat(nestedSummary); err != nil {
		t.Fatalf("nested summary not created: %v", err)
	}
	for _, pattern := range []string{filepath.Join(outDir, "*.part"), filepath.Join(root, "deep", "**", "*.part")} {
		parts, _ := filepath.Glob(pattern)
		if len(parts) != 0 {
			t.Fatalf("leftover .part: %v", parts)
		}
	}
}

// AC-B24: full tier cannot build a Canary; a clear error is returned.
func TestHardeningRejectFullCanary(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	if err := os.WriteFile(fullTxt, []byte("中国\tzhongguo\t500\tbase\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := BuildReleases(ReleaseOptions{
		Input: fullTxt, OutputDir: filepath.Join(root, "dist"),
		Profiles: []string{"full"}, WithCanary: true, Timestamp: 1700000000,
	})
	if err == nil || !strings.Contains(err.Error(), "full") {
		t.Fatalf("full canary must be rejected, got %v", err)
	}
}

// AC-R01: UpdateReadme writes atomically and never leaves a .part file.
func TestHardeningUpdateReadmeAtomic(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	if err := os.WriteFile(fullTxt, []byte("中国\tzhongguo\t500\tbase\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(root, "dist")
	if err := BuildReleases(ReleaseOptions{Input: fullTxt, OutputDir: dist, Timestamp: 1700000000}); err != nil {
		t.Fatal(err)
	}
	// Copy DAT into root so UpdateReadme finds it without .tmp/dist.
	for _, n := range []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"} {
		b, _ := os.ReadFile(filepath.Join(dist, n))
		_ = os.WriteFile(filepath.Join(root, n), b, 0o644)
	}
	readme := filepath.Join(root, "README.md")
	init := "<!-- STATS:START -->old<!-- STATS:END -->\n<!-- BUILD_DATE: 2020-01-01 -->\n"
	if err := os.WriteFile(readme, []byte(init), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateReadme(root, readme); err != nil {
		t.Fatalf("UpdateReadme failed: %v", err)
	}
	if _, err := os.Stat(readme + ".part"); !os.IsNotExist(err) {
		t.Fatalf("README .part residue: %v", err)
	}
	out, _ := os.ReadFile(readme)
	if !strings.Contains(string(out), "msp_lite.dat") {
		t.Fatalf("README not updated: %s", out)
	}
}

// AC-R03/R04: release_notes.md writes atomically and the validation claim is
// driven by the NoValidate flag (no hardcoded "four tiers" claim).
func TestHardeningReleaseNotesAtomicAndDynamicClaim(t *testing.T) {
	root := t.TempDir()
	datDir := filepath.Join(root, "dat")
	if err := os.MkdirAll(datDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"} {
		writeMainlineDat(t, datDir, n)
	}
	tmpl := writeTestTemplate(t)

	out := filepath.Join(root, "release_notes.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{Tag: "v1", DatDir: datDir, Template: tmpl, Output: out, NoCompare: true}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(out)
	if strings.Contains(string(text), "四档") {
		t.Fatalf("must not claim four tiers: %s", text)
	}
	if !strings.Contains(string(text), "3 档产物均已通过") {
		t.Fatalf("expected dynamic three-tier validated claim: %s", text)
	}
	if _, err := os.Stat(out + ".part"); !os.IsNotExist(err) {
		t.Fatalf("notes .part residue: %v", err)
	}

	out2 := filepath.Join(root, "release_notes_novalidate.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{Tag: "v1", DatDir: datDir, Template: tmpl, Output: out2, NoCompare: true, NoValidate: true}); err != nil {
		t.Fatal(err)
	}
	text2, _ := os.ReadFile(out2)
	if strings.Contains(string(text2), "均已通过") {
		t.Fatalf("--no-validate must not claim validation passed: %s", text2)
	}
	if !strings.Contains(string(text2), "跳过了") {
		t.Fatalf("expected skip-validation note: %s", text2)
	}
}

// AC-R06: an explicitly supplied but missing/invalid valias summary must not
// inject a variant section (mainline body unchanged).
func TestHardeningVAliasMissingSummaryNoSection(t *testing.T) {
	root := t.TempDir()
	datDir := filepath.Join(root, "dat")
	if err := os.MkdirAll(datDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"} {
		writeMainlineDat(t, datDir, n)
	}
	tmpl := writeTestTemplate(t)
	out := filepath.Join(root, "notes.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v1", DatDir: datDir, Template: tmpl, Output: out, NoCompare: true,
		VAliasSummary: filepath.Join(root, "missing.json"),
	}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(out)
	if strings.Contains(string(text), "可选变体") {
		t.Fatalf("missing summary must not add variant section: %s", text)
	}
}
