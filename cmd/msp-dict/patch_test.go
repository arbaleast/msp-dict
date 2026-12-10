package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func TestPatchAC10_CLIMixedFlagsDryRunAndJSON(t *testing.T) {
	dir := t.TempDir()
	base := writeSyntheticDAT(t, dir, "base.dat")
	addFile := filepath.Join(dir, "add.txt")
	if err := os.WriteFile(addFile, []byte("cikutanzhen\t词库探针\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// --dry-run with mixed flags and --json (no -o required, no file written)
	dryOut := filepath.Join(dir, "should_not_exist.dat")
	code, out, errOut := captureRun(t, "patch", "--dry-run", base, "--add", addFile, "--json")
	if code != 0 {
		t.Fatalf("dry-run code = %d, stderr = %s", code, errOut)
	}
	if _, err := os.Stat(dryOut); !os.IsNotExist(err) {
		t.Fatal("--dry-run must not create output file")
	}

	var rep mschxudp.PatchReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if rep.SchemaVersion != mschxudp.PatchSchemaVersion || !rep.DryRun || rep.Summary.Inserted != 1 {
		t.Fatalf("unexpected dry-run json report: %+v", rep)
	}

	// Normal write + text output + --force self-overwrite
	outPath := filepath.Join(dir, "patched.dat")
	code, out, errOut = captureRun(t, "patch", base, "--add", addFile, "-o", outPath)
	if code != 0 {
		t.Fatalf("patch write code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(out, "[RULES]") || !strings.Contains(out, "[CHANGES]") {
		t.Fatalf("unexpected text output:\n%s", out)
	}

	code, _, errOut = captureRun(t, "patch", outPath, "-o", outPath, "--add", addFile, "--force")
	if code != 0 {
		t.Fatalf("--force overwrite code = %d, stderr = %s", code, errOut)
	}
}

func TestPatchAC11_CommandErrorsExit1(t *testing.T) {
	dir := t.TempDir()
	base := writeSyntheticDAT(t, dir, "base.dat")
	outPath := filepath.Join(dir, "out.dat")
	validAdd := filepath.Join(dir, "add.txt")
	if err := os.WriteFile(validAdd, []byte("ceshi\t测试\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badAdd := filepath.Join(dir, "bad.txt")
	if err := os.WriteFile(badAdd, []byte("invalid_only_one_col\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{"missing_base", []string{"patch", "-o", outPath, "--add", validAdd}},
		{"missing_output_non_dry_run", []string{"patch", base, "--add", validAdd}},
		{"missing_add_and_drop", []string{"patch", base, "-o", outPath}},
		{"pin_rank_zero", []string{"patch", base, "-o", outPath, "--add", validAdd, "--pin-rank", "0"}},
		{"pin_rank_256", []string{"patch", base, "-o", outPath, "--add", validAdd, "--pin-rank", "256"}},
		{"overwrite_without_force", []string{"patch", base, "-o", base, "--add", validAdd}},
		{"strict_malformed_line", []string{"patch", base, "-o", outPath, "--add", badAdd, "--strict"}},
		{"missing_base_file", []string{"patch", filepath.Join(dir, "missing.dat"), "-o", outPath, "--add", validAdd}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, _ := captureRun(t, tc.args...)
			if code != 1 {
				t.Fatalf("%s: exit code = %d, want 1", tc.name, code)
			}
		})
	}
}
