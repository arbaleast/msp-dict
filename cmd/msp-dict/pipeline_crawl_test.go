package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIPipelineOfflineEndToEnd(t *testing.T) {
	root := t.TempDir()
	cacheDir := filepath.Join(root, ".cache")
	outDir := filepath.Join(root, ".tmp")
	distDir := filepath.Join(outDir, "dist")
	samplesDir := filepath.Join(outDir, "samples")
	changelog := filepath.Join(outDir, "CHANGELOG.md")
	writeSyntheticCache(t, cacheDir)

	// 1. merge (happy + missing cache error + bad flag)
	if code, _, _ := captureRun(t, "merge", "--bad"); code != 2 {
		t.Errorf("merge bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "merge", "--cache", filepath.Join(root, "nope"), "--output", outDir); code != 1 {
		t.Errorf("merge missing cache = %d, want 1", code)
	}
	if code, out, _ := captureRun(t, "merge", "--cache", cacheDir, "--output", outDir, "--changelog", changelog); code != 0 || !strings.Contains(out, "合并完成:") {
		t.Fatalf("merge failed: code=%d out=%s", code, out)
	}

	fullTxt := filepath.Join(outDir, "msp_full.txt")

	// 2. build-releases --with-canary (happy + errors)
	if code, _, _ := captureRun(t, "build-releases", "--bad"); code != 2 {
		t.Errorf("build-releases bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "build-releases", "--input", filepath.Join(root, "nope.txt"), "--output-dir", distDir); code != 1 {
		t.Errorf("build-releases missing input = %d, want 1", code)
	}
	if code, out, _ := captureRun(t, "build-releases",
		"--input", fullTxt, "--output-dir", distDir,
		"--profiles", "lite,standard,full", "--timestamp", "1700000000"); code != 0 || !strings.Contains(out, "三档产物构建完成") {
		t.Fatalf("build-releases failed: code=%d out=%s", code, out)
	}
	// AC-B24: full 档不支持 Canary，必须显式拒绝。
	if code, _, errOut := captureRun(t, "build-releases",
		"--input", fullTxt, "--output-dir", distDir,
		"--profiles", "full", "--with-canary"); code != 1 || !strings.Contains(errOut, "full") {
		t.Fatalf("full canary must be rejected: code=%d err=%s", code, errOut)
	}

	// 3. make-scale-samples (happy + errors)
	if code, _, _ := captureRun(t, "make-scale-samples", "--bad"); code != 2 {
		t.Errorf("make-scale-samples bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "make-scale-samples", "--input", filepath.Join(root, "nope.txt"), "--output-dir", samplesDir); code != 1 {
		t.Errorf("make-scale-samples missing input = %d, want 1", code)
	}
	if code, _, _ := captureRun(t, "make-scale-samples", "--input", fullTxt, "--output-dir", samplesDir); code != 0 {
		t.Fatalf("make-scale-samples failed: %d", code)
	}

	// 4. update-readme (temp copy only, happy + errors)
	readmePath := filepath.Join(root, "README.md")
	readmeInit := "# Title\n[![词条数](https://img.shields.io/badge/词条-0万+-blue)](url)\n" +
		"<!-- TAGLINE:START -->old<!-- TAGLINE:END -->\n" +
		"<!-- STATS:START -->old<!-- STATS:END -->\n" +
		"<!-- BUILD_DATE: 2020-01-01 -->\n"
	_ = os.WriteFile(readmePath, []byte(readmeInit), 0o644)

	if code, _, _ := captureRun(t, "update-readme", "--bad"); code != 2 {
		t.Errorf("update-readme bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "update-readme", "--root", filepath.Join(root, "empty"), "--readme", readmePath); code != 1 {
		t.Errorf("update-readme empty root = %d, want 1", code)
	}
	if code, _, _ := captureRun(t, "update-readme", "--root", root, "--readme", readmePath); code != 0 {
		t.Fatalf("update-readme failed: %d", code)
	}
	updated, _ := os.ReadFile(readmePath)
	if !strings.Contains(string(updated), "msp_lite.dat") {
		t.Errorf("README copy was not updated:\n%s", string(updated))
	}

	// 5. gen-release-notes (happy + errors)
	tmplPath := filepath.Join(root, "tmpl.md")
	_ = os.WriteFile(tmplPath, []byte("# {{TAG}}\n\n{{CHANGES}}\n\n{{TABLE_HEADER}}\n{{TABLE}}\n"), 0o644)
	notesOut := filepath.Join(outDir, "release_notes.md")

	if code, _, _ := captureRun(t, "gen-release-notes", "--bad"); code != 2 {
		t.Errorf("gen-release-notes bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "gen-release-notes", "--dat-dir", filepath.Join(root, "empty"), "--template", tmplPath, "--output", notesOut); code != 1 {
		t.Errorf("gen-release-notes missing dats = %d, want 1", code)
	}
	if code, out, _ := captureRun(t, "gen-release-notes",
		"--tag", "v2.0.0", "--dat-dir", distDir,
		"--changelog", changelog, "--template", tmplPath,
		"--output", notesOut, "--no-compare"); code != 0 || !strings.Contains(out, "已生成") {
		t.Fatalf("gen-release-notes failed: code=%d out=%s", code, out)
	}
	notes, _ := os.ReadFile(notesOut)
	if !strings.Contains(string(notes), "v2.0.0") {
		t.Errorf("release notes missing v2.0.0:\n%s", string(notes))
	}
}

func TestCLIDownloadAndCrawlOfflineBranches(t *testing.T) {
	dir := t.TempDir()

	// download: bad flag -> 2 (never hits network)
	if code, _, _ := captureRun(t, "download", "--bad-flag"); code != 2 {
		t.Errorf("download bad flag = %d, want 2", code)
	}
	// AC-D13: --idle-timeout <= 0 and --concurrency <= 0 -> exit 2
	if code, _, errOut := captureRun(t, "download", "--idle-timeout=0"); code != 2 || !strings.Contains(errOut, "idle-timeout") {
		t.Errorf("download --idle-timeout=0: code=%d err=%s", code, errOut)
	}
	if code, _, errOut := captureRun(t, "download", "--concurrency=0"); code != 2 || !strings.Contains(errOut, "concurrency") {
		t.Errorf("download --concurrency=0: code=%d err=%s", code, errOut)
	}

	// crawl top-level help & unknown subcommand
	if code, out, _ := captureRun(t, "crawl"); code != 0 || !strings.Contains(out, "子命令:") {
		t.Errorf("crawl no-arg: code=%d out=%s", code, out)
	}
	if code, _, _ := captureRun(t, "crawl", "--help"); code != 0 {
		t.Errorf("crawl --help = %d, want 0", code)
	}
	if code, _, errOut := captureRun(t, "crawl", "unknown-sub"); code != 2 || !strings.Contains(errOut, "未知 crawl 子命令") {
		t.Errorf("crawl unknown: code=%d err=%s", code, errOut)
	}

	// crawl sources
	if code, out, _ := captureRun(t, "crawl", "sources"); code != 0 || !strings.Contains(out, "wikipedia") {
		t.Errorf("crawl sources: code=%d out=%s", code, out)
	}

	// crawl fetch: bad flag -> 2; unknown source -> 0 with warning on stderr (offline)
	if code, _, _ := captureRun(t, "crawl", "fetch", "--bad"); code != 2 {
		t.Errorf("crawl fetch bad flag = %d, want 2", code)
	}
	fetchOut := filepath.Join(dir, "fetched.json")
	if code, _, errOut := captureRun(t, "crawl", "fetch", "--sources", "nonexistent_src", "--output", fetchOut); code != 0 || !strings.Contains(errOut, "未知数据源") {
		t.Errorf("crawl fetch unknown src: code=%d err=%s", code, errOut)
	}

	// crawl update: bad flag -> 2, missing --mspinyin -> 2, nonexistent dat -> 1
	if code, _, _ := captureRun(t, "crawl", "update", "--bad"); code != 2 {
		t.Errorf("crawl update bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "crawl", "update", "--all"); code != 2 {
		t.Errorf("crawl update missing mspinyin = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "crawl", "update", "--sources", "nonexistent_src", "--mspinyin", filepath.Join(dir, "nope.dat")); code != 1 {
		t.Errorf("crawl update missing dat = %d, want 1", code)
	}

	// crawl scel: bad flag -> 2, missing arg -> 2, corrupt/missing file -> 1, valid fixture -> 0
	if code, _, _ := captureRun(t, "crawl", "scel", "--bad"); code != 2 {
		t.Errorf("crawl scel bad flag = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "crawl", "scel"); code != 2 {
		t.Errorf("crawl scel no-arg = %d, want 2", code)
	}
	if code, _, _ := captureRun(t, "crawl", "scel", filepath.Join(dir, "missing.scel")); code != 1 {
		t.Errorf("crawl scel missing = %d, want 1", code)
	}
	scelOut := filepath.Join(dir, "scel.txt")
	if code, _, _ := captureRun(t, "crawl", "scel", filepath.Join("..", "..", "testdata", "valid_mock.scel"), "-o", scelOut); code != 0 {
		t.Errorf("crawl scel valid failed: %d", code)
	}
}

// AC-B2-02（CLI 侧）：非法 --freq-mode 必须以退出码 2 拒绝，且不产生产物。
func TestAC_B2_02_CLIInvalidFreqMode(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(root, "out")
	for _, mode := range []string{"b3", "B2"} {
		code, _, errOut := captureRun(t, "merge", "--cache", filepath.Join(root, ".cache"),
			"--output", outDir, "--freq-mode", mode)
		if code != 2 {
			t.Fatalf("merge --freq-mode %s code = %d, want 2 (stderr=%s)", mode, code, errOut)
		}
		if !strings.Contains(errOut, "b1, b2") {
			t.Fatalf("stderr should list valid modes, got %q", errOut)
		}
		if _, err := os.Stat(filepath.Join(outDir, "msp_full.txt")); err == nil {
			t.Fatalf("invalid freq-mode must not write msp_full.txt")
		}
	}
}
