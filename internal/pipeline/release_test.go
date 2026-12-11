package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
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

	// AC-B17: UpdateReadme fallback to build_summary.json and missing anchor error
	sumRoot := t.TempDir()
	_ = os.WriteFile(filepath.Join(sumRoot, "build_summary.json"), []byte(`{
		"profiles": [
			{"file": "msp_lite.dat", "entries": 100, "size_bytes": 1024},
			{"file": "msp_full.dat", "entries": 20000, "size_bytes": 2048}
		]
	}`), 0o644)
	readmeFallback := filepath.Join(sumRoot, "README.md")
	_ = os.WriteFile(readmeFallback, []byte("<!-- TAGLINE:START -->old<!-- TAGLINE:END -->\n<!-- STATS:START -->old<!-- STATS:END -->\n<!-- BUILD_DATE: 2020-01-01 -->\n"), 0o644)
	if err := UpdateReadme(sumRoot, readmeFallback); err != nil {
		t.Fatalf("AC-B17 UpdateReadme fallback failed: %v", err)
	}
	gotFallback, _ := os.ReadFile(readmeFallback)
	if !strings.Contains(string(gotFallback), "msp_lite.dat") {
		t.Fatalf("AC-B17 fallback README missing stats:\n%s", string(gotFallback))
	}

	readmeNoAnchor := filepath.Join(sumRoot, "README_no_anchor.md")
	_ = os.WriteFile(readmeNoAnchor, []byte("# Missing markers\n"), 0o644)
	if err := UpdateReadme(sumRoot, readmeNoAnchor); err == nil {
		t.Error("AC-B17 expected error when STATS anchor is missing")
	}

	// AC-B18: GenReleaseNotes --no-compare, missing dat-parse fallback, and missing template placeholder
	notesRoot := t.TempDir()
	fullTxt := filepath.Join(notesRoot, "msp_full.txt")
	_ = os.WriteFile(fullTxt, []byte("中国\tzhongguo\t500\tbase\n"), 0o644)
	distDir := filepath.Join(notesRoot, "dist")
	if err := BuildReleases(ReleaseOptions{Input: fullTxt, OutputDir: distDir, Timestamp: 1700000000}); err != nil {
		t.Fatal(err)
	}
	validTmpl := filepath.Join(notesRoot, "tmpl.md")
	_ = os.WriteFile(validTmpl, []byte("# {{TAG}}\n\n{{CHANGES}}\n\n{{TABLE_HEADER}}\n{{TABLE}}\n"), 0o644)

	noCompOut := filepath.Join(notesRoot, "no_comp.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v2026.12.01", DatDir: distDir, Template: validTmpl, Output: noCompOut, NoCompare: true,
	}); err != nil {
		t.Fatalf("AC-B18 NoCompare failed: %v", err)
	}
	if raw, _ := os.ReadFile(noCompOut); strings.Contains(string(raw), "较上版") {
		t.Error("AC-B18 NoCompare must not include 较上版 column")
	}

	noProvPrev := filepath.Join(notesRoot, "prev_no_prov.md")
	_ = os.WriteFile(noProvPrev, []byte("| **msp_lite.dat** | 999 | 1 MB | desc |\n"), 0o644)
	noProvOut := filepath.Join(notesRoot, "no_prov.md")
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v2026.12.01", DatDir: distDir, PreviousBody: noProvPrev, Template: validTmpl, Output: noProvOut,
	}); err != nil {
		t.Fatalf("AC-B18 missing dat-parse fallback failed: %v", err)
	}
	if raw, _ := os.ReadFile(noProvOut); strings.Contains(string(raw), "较上版") {
		t.Error("AC-B18 without dat-parse provenance must fall back to non-compare")
	}

	badPhTmpl := filepath.Join(notesRoot, "bad_ph.md")
	_ = os.WriteFile(badPhTmpl, []byte("# {{TAG}}\n{{CHANGES}}\n"), 0o644)
	if err := GenReleaseNotes(ReleaseNotesOptions{
		Tag: "v2026.12.01", DatDir: distDir, Template: badPhTmpl, Output: filepath.Join(notesRoot, "err.md"),
	}); err == nil {
		t.Error("AC-B18 expected error on missing template placeholder")
	}
}

func TestBuildReleasesCanaryOnlyAndLimitReservation(t *testing.T) {
	root := t.TempDir()
	// Generate 200,005 valid 2-char entries with unique pinyins to trigger lite limit (200,000)
	fullTxt := filepath.Join(root, "msp_full_200k.txt")
	var sb strings.Builder
	sb.Grow(200005 * 22)
	for i := 0; i < 200005; i++ {
		var py [6]byte
		v := i
		for j := 5; j >= 0; j-- {
			py[j] = byte('a' + (v % 26))
			v /= 26
		}
		sb.WriteString("测试\t")
		sb.Write(py[:])
		sb.WriteString("\t100\tbase\n")
	}
	if err := os.WriteFile(fullTxt, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	distDir := filepath.Join(root, "dist")
	summaryPath := filepath.Join(distDir, "build_summary_canary.json")
	if err := BuildReleases(ReleaseOptions{
		Input:       fullTxt,
		OutputDir:   distDir,
		Profiles:    []string{"lite"},
		SummaryPath: summaryPath,
		Timestamp:   1700000000,
		WithCanary:  true,
		CanaryOnly:  true,
	}); err != nil {
		t.Fatalf("AC-B13 CanaryOnly BuildReleases failed: %v", err)
	}

	for _, formal := range []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"} {
		if _, err := os.Stat(filepath.Join(distDir, formal)); !os.IsNotExist(err) {
			t.Fatalf("AC-B13 CanaryOnly must not generate %s", formal)
		}
	}

	manRaw, err := os.ReadFile(filepath.Join(distDir, "msp_lite_canary.json"))
	if err != nil {
		t.Fatalf("AC-B13 msp_lite_canary.json missing: %v", err)
	}
	var man struct {
		SelectedEntryCount int `json:"selected_entry_count"`
		CanaryEntryCount   int `json:"canary_entry_count"`
		TotalEntryCount    int `json:"total_entry_count"`
	}
	if err := json.Unmarshal(manRaw, &man); err != nil {
		t.Fatal(err)
	}
	if man.SelectedEntryCount != 199998 || man.CanaryEntryCount != 2 || man.TotalEntryCount != 200000 {
		t.Fatalf("AC-B13 quota reservation mismatch: %+v (want selected=199998 canary=2 total=200000)", man)
	}

	sumRaw, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatalf("AC-B13 build_summary_canary.json missing: %v", err)
	}
	var sum struct {
		Profiles []any `json:"profiles"`
	}
	if err := json.Unmarshal(sumRaw, &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Profiles) != 0 {
		t.Fatalf("AC-B13 CanaryOnly summary profiles len = %d, want 0", len(sum.Profiles))
	}
}

func TestBuildReleasesVAliasSummary(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	if err := os.WriteFile(fullTxt, []byte(
		"举\tju\t500\tbase\n"+
			"语\tyu\t400\tbase\n"+
			"词\tci\t300\tbase\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	distDir := filepath.Join(root, "dist")
	summaryPath := filepath.Join(distDir, "build_summary.json")
	if err := BuildReleases(ReleaseOptions{
		Input:       fullTxt,
		OutputDir:   distDir,
		Profiles:    []string{"standard"},
		SummaryPath: summaryPath,
		Timestamp:   1700000000,
		VAlias:      true,
	}); err != nil {
		t.Fatalf("BuildReleases with VAlias failed: %v", err)
	}

	raw, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	var sum map[string]any
	if err := json.Unmarshal(raw, &sum); err != nil {
		t.Fatal(err)
	}
	profiles, ok := sum["profiles"].([]any)
	if !ok || len(profiles) != 1 {
		t.Fatalf("unexpected profiles: %v", sum["profiles"])
	}
	rec, ok := profiles[0].(map[string]any)
	if !ok {
		t.Fatalf("unexpected profile record: %T", profiles[0])
	}
	build, ok := rec["build"].(map[string]any)
	if !ok {
		t.Fatalf("unexpected build stats: %T", rec["build"])
	}
	if got, _ := build["aliases"].(float64); got != 2 {
		t.Fatalf("build.aliases = %v, want 2", build["aliases"])
	}
	if got, _ := rec["entries"].(float64); got != 5 {
		t.Fatalf("entries = %v, want 5", rec["entries"])
	}
}

func TestBuildReleasesVAliasCanaryExceedsLimit(t *testing.T) {
	root := t.TempDir()
	fullTxt := filepath.Join(root, "msp_full.txt")
	var sb strings.Builder
	for i := 0; i < 200000; i++ {
		n := i
		suffix := make([]byte, 4)
		for j := 3; j >= 0; j-- {
			suffix[j] = byte('a' + n%26)
			n /= 26
		}
		sb.WriteString("测")
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString("\tju")
		sb.Write(suffix)
		sb.WriteString("\t100\tbase\n")
	}
	if err := os.WriteFile(fullTxt, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	distDir := filepath.Join(root, "dist")
	summaryPath := filepath.Join(distDir, "build_summary.json")
	if err := BuildReleases(ReleaseOptions{
		Input:       fullTxt,
		OutputDir:   distDir,
		Profiles:    []string{"lite"},
		SummaryPath: summaryPath,
		Timestamp:   1700000000,
		WithCanary:  true,
		VAlias:      true,
	}); err != nil {
		t.Fatalf("BuildReleases with canary+v-alias failed: %v", err)
	}

	raw, _ := os.ReadFile(summaryPath)
	var sum map[string]any
	if err := json.Unmarshal(raw, &sum); err != nil {
		t.Fatal(err)
	}
	rec := sum["profiles"].([]any)[0].(map[string]any)
	entries, _ := rec["entries"].(float64)
	// With lite.MaxTotalEntries=200000 the packing budget now caps the total,
	// even with aliases + canary probes. This replaces the old "exceeds limit"
	// expectation (which was the pre-budget behavior).
	if entries > 200000 {
		t.Fatalf("entries = %v, want <= 200000 (MaxTotalEntries budget)", entries)
	}
	if entries <= 0 {
		t.Fatalf("entries = %v, want > 0", entries)
	}
	if build, ok := rec["build"].(map[string]any); !ok {
		t.Fatalf("missing build stats: %T", rec["build"])
	} else if aliases, _ := build["aliases"].(float64); aliases <= 0 {
		t.Fatalf("aliases = %v, want > 0 under --v-alias", aliases)
	}

	manifestRaw, err := os.ReadFile(filepath.Join(distDir, "msp_lite_canary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	total, _ := manifest["total_entry_count"].(float64)
	normal, _ := manifest["normal_entry_count"].(float64)
	canarySelected, _ := manifest["selected_entry_count"].(float64)
	if canarySelected <= 0 || canarySelected > 200000 {
		t.Fatalf("selected_entry_count = %v, want in (0, 200000]", canarySelected)
	}
	// Canary deducts len(probes) from the budget so the final total (incl.
	// probes) must also stay within the cap.
	if total > 200000 {
		t.Fatalf("canary total_entry_count = %v, want <= 200000 (budget minus probes)", total)
	}
	if normal > total || total-normal != 2 {
		t.Fatalf("normal=%v total=%v, want exactly 2 canary probes", normal, total)
	}
}
