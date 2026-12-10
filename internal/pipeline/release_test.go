package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildReleasesUpdateReadmeReleaseNotesAndSamples(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	_ = os.WriteFile(fullTxt, []byte(
		"中国\tzhongguo\t500\tbase\n"+
			"北京\tbeijing\t400\tbase\n"+
			"上海\tshanghai\t300\tbase\n"+
			"的\tde\t999\tbase\n",
	), 0o644)

	distDir := filepath.Join(root, ".tmp", "dist")
	summaryPath := filepath.Join(distDir, "build_summary.json")
	if err := BuildReleases(ReleaseOptions{
		Input:       fullTxt,
		OutputDir:   distDir,
		SummaryPath: summaryPath,
		Timestamp:   1700000000,
		WithCanary:  true,
	}); err != nil {
		t.Fatalf("BuildReleases failed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(distDir, "msp_lite.dat")); err != nil {
		t.Fatal("msp_lite.dat missing")
	}
	if _, err := os.Stat(filepath.Join(distDir, "msp_win10.dat")); !os.IsNotExist(err) {
		t.Fatal("msp_win10.dat must not be generated")
	}

	var sum map[string]any
	sumRaw, _ := os.ReadFile(summaryPath)
	if err := json.Unmarshal(sumRaw, &sum); err != nil {
		t.Fatal(err)
	}
	if _, ok := sum["profiles"]; !ok {
		t.Fatal("build_summary.json missing profiles")
	}

	// UpdateReadme using parsed DAT files
	readmePath := filepath.Join(root, "README.md")
	readmeInit := "# Title\n[![词条数](https://img.shields.io/badge/词条-0万+-blue)](url)\n" +
		"<!-- TAGLINE:START -->old<!-- TAGLINE:END -->\n" +
		"<!-- STATS:START -->old<!-- STATS:END -->\n" +
		"<!-- BUILD_DATE: 2020-01-01 -->\n"
	_ = os.WriteFile(readmePath, []byte(readmeInit), 0o644)
	if err := UpdateReadme(root, readmePath); err != nil {
		t.Fatalf("UpdateReadme failed: %v", err)
	}
	updatedReadme, _ := os.ReadFile(readmePath)
	if !strings.Contains(string(updatedReadme), "msp_lite.dat") || strings.Contains(string(updatedReadme), "2020-01-01") {
		t.Fatalf("README not updated properly:\n%s", string(updatedReadme))
	}

	// GenReleaseNotes with previous body comparison
	tmpl := filepath.Join(root, "tmpl.md")
	_ = os.WriteFile(tmpl, []byte("# {{TAG}}\n\n{{CHANGES}}\n\n{{TABLE_HEADER}}\n{{TABLE}}\n"), 0o644)
	prevBody := filepath.Join(root, "prev.md")
	_ = os.WriteFile(prevBody, []byte("| **msp_lite.dat** | 2 | 1 MB | desc |\n| msp_full.dat | 3 | 1 MB | desc |\n<!-- entries: dat-parse -->\n"), 0o644)
	changelog := filepath.Join(root, "CHANGELOG.md")
	_ = os.WriteFile(changelog, []byte("| 去重后总词条 | 4 |\n| 可写入 DAT（有拼音） | 4 |\n"), 0o644)

	notesOut := filepath.Join(root, "release_notes.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag:          "v2026.12.01",
		DatDir:       distDir,
		PreviousBody: prevBody,
		Changelog:    changelog,
		Template:     tmpl,
		Output:       notesOut,
	}); err != nil {
		t.Fatalf("GenReleaseNotes failed: %v", err)
	}
	notes, _ := os.ReadFile(notesOut)
	if !strings.Contains(string(notes), "较上版") || !strings.Contains(string(notes), "v2026.12.01") {
		t.Fatalf("unexpected release notes:\n%s", string(notes))
	}

	// MakeScaleSamples
	samplesDir := filepath.Join(root, "samples")
	outs, err := MakeScaleSamples(fullTxt, samplesDir, []int{2, 4})
	if err != nil || len(outs) != 2 {
		t.Fatalf("MakeScaleSamples failed: outs=%v err=%v", outs, err)
	}
}

func TestUpdateReadmeAndReleaseNotesErrors(t *testing.T) {
	emptyRoot := t.TempDir()
	if err := UpdateReadme(emptyRoot, filepath.Join(emptyRoot, "README.md")); err == nil {
		t.Error("expected error when no DAT or summary exists")
	}

	badTmpl := filepath.Join(emptyRoot, "bad.md")
	_ = os.WriteFile(badTmpl, []byte("missing placeholders"), 0o644)
	if err := GenReleaseNotes(ReleaseNotesOptions{DatDir: emptyRoot, Template: badTmpl}); err == nil {
		t.Error("expected error when DATs are missing")
	}
}
