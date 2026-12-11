package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestTemplate(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tmpl.md")
	tmpl := "## {{TAG}}\n\n{{CHANGES}}\n\n{{TABLE_HEADER}}\n{{TABLE}}\n"
	if err := os.WriteFile(p, []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeMainlineDat(t *testing.T, dir, name string) {
	t.Helper()
	// A minimal valid mschxudp file produced via the parser's own builder is
	// overkill here; use the existing sample fixture copied in.
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mschxudp_wubi_sample.dat"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildReleasesFileSuffix(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	if err := os.WriteFile(fullTxt, []byte("中国\tzhongguo\t500\tbase\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(root, "dist")
	if err := BuildReleases(ReleaseOptions{
		Input:      fullTxt,
		OutputDir:  dist,
		Profiles:   []string{"lite"},
		Timestamp:  1700000000,
		VAlias:     true,
		FileSuffix: "-valias",
		NoValidate: true,
	}); err != nil {
		t.Fatalf("BuildReleases with suffix failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dist, "msp_lite-valias.dat")); err != nil {
		t.Fatalf("variant DAT missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dist, "msp_lite.dat")); !os.IsNotExist(err) {
		t.Fatalf("mainline DAT must not be produced in variant-only build: %v", err)
	}
}

func TestGenReleaseNotesVAliasSectionAndMainlineUnchanged(t *testing.T) {
	root := t.TempDir()
	datDir := filepath.Join(root, "dat")
	if err := os.MkdirAll(datDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"} {
		writeMainlineDat(t, datDir, name)
	}
	tmpl := writeTestTemplate(t)

	// 1) No --valias-summary: baseline output captured as literal-independent
	// reference (generated once, then compared to a second run).
	baseOut := filepath.Join(root, "base.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v1", DatDir: datDir, Template: tmpl, Output: baseOut, NoCompare: true,
	}); err != nil {
		t.Fatal(err)
	}
	baseBytes, err := os.ReadFile(baseOut)
	if err != nil {
		t.Fatal(err)
	}
	base2 := filepath.Join(root, "base2.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v1", DatDir: datDir, Template: tmpl, Output: base2, NoCompare: true,
		VAliasSummary: filepath.Join(root, "nonexistent.json"), // must be ignored
	}); err != nil {
		t.Fatal(err)
	}
	base2Bytes, _ := os.ReadFile(base2)
	if string(baseBytes) != string(base2Bytes) {
		t.Fatal("mainline release notes changed when a missing --valias-summary was supplied")
	}
	if strings.Contains(string(baseBytes), "Experimental") {
		t.Fatal("mainline release notes must not contain Experimental section")
	}

	// 2) With a valid variant summary: section appended.
	summary := filepath.Join(root, "build_summary_valias.json")
	payload := map[string]any{
		"profiles": []map[string]any{
			{"file": "msp_lite-valias.dat", "entries": 199980, "build": map[string]any{"aliases": 29980}},
			{"file": "msp_standard-valias.dat", "entries": 799900, "build": map[string]any{"aliases": 120000}},
		},
	}
	b, _ := json.Marshal(payload)
	if err := os.WriteFile(summary, b, 0o644); err != nil {
		t.Fatal(err)
	}
	variantOut := filepath.Join(root, "variant.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v1", DatDir: datDir, Template: tmpl, Output: variantOut, NoCompare: true,
		VAliasSummary: summary,
	}); err != nil {
		t.Fatal(err)
	}
	variantBytes, _ := os.ReadFile(variantOut)
	text := string(variantBytes)
	for _, frag := range []string{
		"## 可选变体（Experimental / *-valias.dat）",
		"msp_lite-valias.dat",
		"199,980",
		"29,980",
		"仅 `jv` 已 Windows 实机验证",
		"不参与整句连打",
	} {
		if !strings.Contains(text, frag) {
			t.Fatalf("variant section missing %q", frag)
		}
	}
	// Mainline body must be a prefix (append-only).
	if !strings.HasPrefix(text, string(baseBytes)) {
		t.Fatal("variant notes must append to, not replace, mainline notes")
	}
}
