package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func writeDiffTestDAT(t *testing.T, dir, name string, entries []mschxudp.DictEntry) string {
	t.Helper()
	p := filepath.Join(dir, name)
	b, err := mschxudp.NewBuilder(1700000000, mschxudp.RankModePosition)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b.AddWord(e.Text, e.Pinyin, e.Rank, "base")
	}
	if err := b.Save(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDiffAC10_CommandTextAndJSONMixedFlags(t *testing.T) {
	dir := t.TempDir()
	oldPath := writeDiffTestDAT(t, dir, "old.dat", []mschxudp.DictEntry{
		{Text: "旧短词", Pinyin: "alpha", Rank: 1},
		{Text: "稳固词", Pinyin: "beta", Rank: 1},
	})
	newPath := writeDiffTestDAT(t, dir, "new.dat", []mschxudp.DictEntry{
		{Text: "新长词条", Pinyin: "alpha", Rank: 1},
		{Text: "稳固词", Pinyin: "beta", Rank: 1},
		{Text: "新增词", Pinyin: "gamma", Rank: 1},
	})

	// Text mode
	code, out, errOut := captureRun(t, "diff", oldPath, newPath)
	if code != 0 {
		t.Fatalf("diff text code = %d, stderr = %s", code, errOut)
	}
	for _, want := range []string{"[ENTRIES & CHURN]", "[RANK-1 FLIPS]", "[READING CHANGES]", "[SHORT]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("text output missing %q:\n%s", want, out)
		}
	}

	// JSON mode with mixed flags order: old.dat --json new.dat --top 5
	code, out, errOut = captureRun(t, "diff", oldPath, "--json", newPath, "--top", "5")
	if code != 0 {
		t.Fatalf("diff json code = %d, stderr = %s", code, errOut)
	}
	var rep mschxudp.DiffReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if rep.SchemaVersion != mschxudp.DiffSchemaVersion {
		t.Fatalf("schema_version = %d, want %d", rep.SchemaVersion, mschxudp.DiffSchemaVersion)
	}
	if rep.Summary.Retained != 1 || rep.Summary.Removed != 1 || rep.Summary.Added != 2 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
	if rep.Rank1Flips.TotalFlips != 1 || rep.Rank1Flips.ShortWordFlips != 1 {
		t.Fatalf("unexpected flips: %+v", rep.Rank1Flips)
	}

	// --top 0 summary-only
	code, out, errOut = captureRun(t, "diff", oldPath, newPath, "--json", "--top", "0")
	if code != 0 {
		t.Fatalf("diff --top 0 code = %d, stderr = %s", code, errOut)
	}
	var repZero mschxudp.DiffReport
	if err := json.Unmarshal([]byte(out), &repZero); err != nil {
		t.Fatalf("invalid json (--top 0): %v", err)
	}
	if len(repZero.Rank1Flips.Samples) != 0 || len(repZero.Samples.Added) != 0 || len(repZero.Samples.Removed) != 0 {
		t.Fatalf("expected empty samples with --top 0, got %+v / %+v", repZero.Rank1Flips.Samples, repZero.Samples)
	}
}

func TestDiffAC11_CommandErrorExit1(t *testing.T) {
	dir := t.TempDir()
	validPath := writeSyntheticDAT(t, dir, "valid.dat")
	corruptPath := filepath.Join(dir, "corrupt.dat")
	if err := os.WriteFile(corruptPath, []byte("not-a-dat-file"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{"missing_args", []string{"diff"}},
		{"one_arg", []string{"diff", validPath}},
		{"three_args", []string{"diff", validPath, validPath, validPath}},
		{"negative_top", []string{"diff", validPath, validPath, "--top", "-1"}},
		{"zero_short_runes", []string{"diff", validPath, validPath, "--short-max-runes", "0"}},
		{"unknown_flag", []string{"diff", validPath, validPath, "--no-such-flag"}},
		{"missing_file", []string{"diff", filepath.Join(dir, "missing.dat"), validPath}},
		{"corrupt_dat", []string{"diff", validPath, corruptPath}},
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

func TestDiffAC12_CommandGates(t *testing.T) {
	dir := t.TempDir()
	oldPath := writeDiffTestDAT(t, dir, "old.dat", []mschxudp.DictEntry{
		{Text: "旧短词", Pinyin: "alpha", Rank: 1},
		{Text: "稳固", Pinyin: "beta", Rank: 1},
	})
	newPath := writeDiffTestDAT(t, dir, "new.dat", []mschxudp.DictEntry{
		{Text: "新短词", Pinyin: "alpha", Rank: 1},
		{Text: "稳固", Pinyin: "beta", Rank: 1},
	})
	// Retained=1, Added=1, Removed=1 => churn_pct = 2/4*100 = 50.0%, total_flips = 1, short_word_flips = 1

	t.Run("pass_all_gates", func(t *testing.T) {
		code, out, errOut := captureRun(t, "diff", oldPath, newPath,
			"--max-churn-pct", "50.0",
			"--max-rank1-flips", "1",
			"--max-short-flips", "1",
		)
		if code != 0 {
			t.Fatalf("code = %d, want 0, stderr = %s", code, errOut)
		}
		if !strings.Contains(out, "[GATE] PASS") {
			t.Fatalf("expected [GATE] PASS in output:\n%s", out)
		}
	})

	t.Run("fail_max_churn_pct_text", func(t *testing.T) {
		code, out, _ := captureRun(t, "diff", oldPath, newPath, "--max-churn-pct", "10.0")
		if code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
		if !strings.Contains(out, "[GATE] FAIL:") {
			t.Fatalf("expected [GATE] FAIL in output:\n%s", out)
		}
	})

	t.Run("fail_max_rank1_flips_json", func(t *testing.T) {
		code, out, _ := captureRun(t, "diff", oldPath, newPath, "--json", "--max-rank1-flips", "0")
		if code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
		var rep mschxudp.DiffReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("invalid json on gate failure: %v\n%s", err, out)
		}
		if len(rep.GateViolations) != 1 {
			t.Fatalf("gate_violations = %v, want 1", rep.GateViolations)
		}
	})

	t.Run("fail_max_short_flips_json", func(t *testing.T) {
		code, out, _ := captureRun(t, "diff", oldPath, newPath, "--json", "--max-short-flips", "0")
		if code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
		var rep mschxudp.DiffReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("invalid json on gate failure: %v\n%s", err, out)
		}
		if len(rep.GateViolations) != 1 {
			t.Fatalf("gate_violations = %v, want 1", rep.GateViolations)
		}
	})
}
