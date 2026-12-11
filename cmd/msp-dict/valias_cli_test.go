package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func TestCLIVAliasFlag(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "words.txt")
	if err := os.WriteFile(input, []byte("举\tju\t100\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	off := filepath.Join(dir, "off.dat")
	if code, _, stderr := captureRun(t, "build", input, "-o", off, "--timestamp", "1700000000"); code != 0 {
		t.Fatalf("default build exit=%d stderr=%s", code, stderr)
	}
	offParser := mschxudp.NewParser()
	if _, err := offParser.Load(off, false); err != nil {
		t.Fatal(err)
	}
	if len(offParser.Entries) != 1 || offParser.Entries[0].Pinyin != "ju" {
		t.Fatalf("default build must stay single-code, got %+v", offParser.Entries)
	}

	on := filepath.Join(dir, "on.dat")
	if code, _, stderr := captureRun(t, "build", input, "-o", on, "--timestamp", "1700000000", "--v-alias"); code != 0 {
		t.Fatalf("--v-alias build exit=%d stderr=%s", code, stderr)
	}
	onParser := mschxudp.NewParser()
	if _, err := onParser.Load(on, false); err != nil {
		t.Fatal(err)
	}
	codes := make(map[string]bool)
	for _, e := range onParser.Entries {
		codes[e.Pinyin] = true
	}
	if len(onParser.Entries) != 2 || !codes["ju"] || !codes["jv"] {
		t.Fatalf("--v-alias build entries=%+v", onParser.Entries)
	}

	dist := filepath.Join(dir, "dist")
	summary := filepath.Join(dist, "build_summary.json")
	if code, _, stderr := captureRun(t, "build-releases", "--input", input, "--output-dir", dist,
		"--profiles", "full", "--summary", summary, "--timestamp", "1700000000", "--v-alias"); code != 0 {
		t.Fatalf("build-releases --v-alias exit=%d stderr=%s", code, stderr)
	}
	raw, err := os.ReadFile(summary)
	if err != nil {
		t.Fatal(err)
	}
	var sum map[string]any
	if err := json.Unmarshal(raw, &sum); err != nil {
		t.Fatal(err)
	}
	profiles := sum["profiles"].([]any)
	build := profiles[0].(map[string]any)["build"].(map[string]any)
	if got, _ := build["aliases"].(float64); got != 1 {
		t.Fatalf("build_summary aliases = %v, want 1", build["aliases"])
	}
}
