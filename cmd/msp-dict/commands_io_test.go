package main

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/format"
	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func TestCLIParseStatsAddRemoveImportExportConvert(t *testing.T) {
	dir := t.TempDir()
	dat := writeSyntheticDAT(t, dir, "dict.dat")

	t.Run("parse_ok_and_errors", func(t *testing.T) {
		code, out, _ := captureRun(t, "parse", dat, "-v", "-l")
		if code != 0 || !strings.Contains(out, "词条数量: 4") || !strings.Contains(out, "四字词: 1") {
			t.Fatalf("parse failed: code=%d out=%s", code, out)
		}
		if code, _, _ := captureRun(t, "parse"); code != 2 {
			t.Errorf("parse no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "parse", filepath.Join(dir, "missing.dat")); code != 1 {
			t.Errorf("parse missing = %d, want 1", code)
		}
		if code, _, _ := captureRun(t, "parse", "--bad"); code != 2 {
			t.Errorf("parse bad flag = %d, want 2", code)
		}
	})

	t.Run("stats_ok_and_errors", func(t *testing.T) {
		code, out, _ := captureRun(t, "stats", dat)
		if code != 0 || !strings.Contains(out, "单字词: 1") {
			t.Fatalf("stats failed: code=%d out=%s", code, out)
		}
		if code, _, _ := captureRun(t, "stats"); code != 2 {
			t.Errorf("stats no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "stats", filepath.Join(dir, "missing.dat")); code != 1 {
			t.Errorf("stats missing = %d, want 1", code)
		}
	})

	t.Run("add_and_remove_branches", func(t *testing.T) {
		if code, _, _ := captureRun(t, "add"); code != 2 {
			t.Errorf("add no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "add", filepath.Join(dir, "missing.dat"), "词", "-p", "ci"); code != 1 {
			t.Errorf("add missing = %d, want 1", code)
		}
		code, out, _ := captureRun(t, "add", dat, "上海", "-p", "shanghai", "-r", "1")
		if code != 0 || !strings.Contains(out, "添加词条: 上海") {
			t.Errorf("add new failed: code=%d out=%s", code, out)
		}
		// Duplicate add
		code, out, _ = captureRun(t, "add", dat, "上海", "-p", "shanghai")
		if code != 0 || !strings.Contains(out, "添加失败") {
			t.Errorf("add duplicate: code=%d out=%s", code, out)
		}
		// Invalid pinyin rejected by builder
		code, out, _ = captureRun(t, "add", dat, "坏词", "-p", "123")
		if code != 0 || !strings.Contains(out, "未写入") {
			t.Errorf("add bad pinyin: code=%d out=%s", code, out)
		}

		if code, _, _ := captureRun(t, "remove"); code != 2 {
			t.Errorf("remove no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "remove", filepath.Join(dir, "missing.dat"), "上海"); code != 1 {
			t.Errorf("remove missing file = %d, want 1", code)
		}
		code, out, _ = captureRun(t, "remove", dat, "上海")
		if code != 0 || !strings.Contains(out, "删除词条: 上海") {
			t.Errorf("remove existing failed: code=%d out=%s", code, out)
		}
		code, out, _ = captureRun(t, "remove", dat, "不存在")
		if code != 0 || !strings.Contains(out, "删除失败") {
			t.Errorf("remove missing word: code=%d out=%s", code, out)
		}
	})

	t.Run("import_txt_csv_rime_and_errors", func(t *testing.T) {
		if code, _, _ := captureRun(t, "import"); code != 2 {
			t.Errorf("import no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "import", filepath.Join(dir, "missing.dat"), "x.txt"); code != 1 {
			t.Errorf("import missing dat = %d, want 1", code)
		}

		csvIn := filepath.Join(dir, "in.csv")
		_ = os.WriteFile(csvIn, []byte("text,pinyin\n深圳,shenzhen\n"), 0o644)
		if code, out, _ := captureRun(t, "import", dat, csvIn); code != 0 || !strings.Contains(out, "成功: 1") {
			t.Errorf("import csv failed: code=%d out=%s", code, out)
		}

		rimeIn := filepath.Join(dir, "in.dict.yaml")
		_ = os.WriteFile(rimeIn, []byte("---\nname: t\n...\n广州\tguangzhou\n"), 0o644)
		if code, out, _ := captureRun(t, "import", dat, rimeIn); code != 0 || !strings.Contains(out, "成功: 1") {
			t.Errorf("import rime failed: code=%d out=%s", code, out)
		}

		txtIn := filepath.Join(dir, "in.txt")
		_ = os.WriteFile(txtIn, []byte("无拼音\n"), 0o644)
		if code, out, _ := captureRun(t, "import", dat, txtIn); code != 0 || !strings.Contains(out, "错误: 1") {
			t.Errorf("import txt failed: code=%d out=%s", code, out)
		}
		if code, _, _ := captureRun(t, "import", dat, filepath.Join(dir, "nope.txt")); code != 1 {
			t.Errorf("import missing input = %d, want 1", code)
		}
	})

	t.Run("export_all_formats_and_errors", func(t *testing.T) {
		if code, _, _ := captureRun(t, "export"); code != 2 {
			t.Errorf("export no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "export", filepath.Join(dir, "missing.dat")); code != 1 {
			t.Errorf("export missing dat = %d, want 1", code)
		}
		if code, _, _ := captureRun(t, "export", dat, "-f", "xml"); code != 2 {
			t.Errorf("export bad format = %d, want 2", code)
		}
		for _, fmtName := range []string{"txt", "csv", "json"} {
			outP := filepath.Join(dir, "exp."+fmtName)
			if code, _, _ := captureRun(t, "export", dat, "-f", fmtName, "-o", outP); code != 0 {
				t.Errorf("export %s failed: %d", fmtName, code)
			}
		}
	})

	t.Run("convert_rime_msp_and_errors", func(t *testing.T) {
		if code, _, _ := captureRun(t, "convert"); code != 2 {
			t.Errorf("convert no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "convert", dat, "out", "-f", "bad"); code != 2 {
			t.Errorf("convert bad format = %d, want 2", code)
		}
		rimeOut := filepath.Join(dir, "conv.dict.yaml")
		if code, _, _ := captureRun(t, "convert", dat, rimeOut, "-f", "rime"); code != 0 {
			t.Errorf("convert to rime failed: %d", code)
		}
		mspOut := filepath.Join(dir, "conv.txt")
		if code, _, _ := captureRun(t, "convert", rimeOut, mspOut, "-f", "msp"); code != 0 {
			t.Errorf("convert to msp failed: %d", code)
		}
		if code, _, _ := captureRun(t, "convert", filepath.Join(dir, "missing.dat"), rimeOut, "-f", "rime"); code != 1 {
			t.Errorf("convert missing input = %d, want 1", code)
		}
	})
}

func TestCLIBuildValidateAndCheckCanary(t *testing.T) {
	dir := t.TempDir()
	inTxt := filepath.Join(dir, "words.txt")
	_ = os.WriteFile(inTxt, []byte("中国\tzhongguo\t100\n北京\tbeijing\t90\n"), 0o644)

	t.Run("build_and_error_branches", func(t *testing.T) {
		if code, _, _ := captureRun(t, "build"); code != 2 {
			t.Errorf("build no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "build", inTxt, "--profile", "bad"); code != 2 {
			t.Errorf("build bad profile = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "build", inTxt, "--with-canary", "--canary-pinyin", "onlyone"); code != 2 {
			t.Errorf("build mismatched canary = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "build", filepath.Join(dir, "missing.txt")); code != 1 {
			t.Errorf("build missing input = %d, want 1", code)
		}

		customDat := filepath.Join(dir, "custom_canary.dat")
		customMan := filepath.Join(dir, "custom_canary.json")
		code, _, _ := captureRun(t, "build", inTxt, "-o", customDat,
			"--profile", "lite", "--limit", "10", "--min-freq", "1", "--max-word-chars", "8",
			"--exclude-single", "--timestamp", "1700000000", "--with-canary",
			"--canary-pinyin", "zidingyi", "--canary-word", "自定义探针",
			"--manifest", customMan)
		if code != 0 {
			t.Fatalf("build custom canary failed: %d", code)
		}
	})

	t.Run("validate_all_exit_codes", func(t *testing.T) {
		if code, _, _ := captureRun(t, "validate"); code != 2 {
			t.Errorf("validate no-arg = %d, want 2", code)
		}
		if code, _, _ := captureRun(t, "validate", filepath.Join(dir, "missing.dat")); code != 2 {
			t.Errorf("validate missing = %d, want 2", code)
		}

		dat := writeSyntheticDAT(t, dir, "val.dat")
		if code, out, _ := captureRun(t, "validate", "--strict", dat); code != 0 {
			t.Errorf("validate --strict ok = %d, out=%s", code, out)
		}

		// Exit 3 (corruption)
		raw, _ := os.ReadFile(dat)
		corrupt := filepath.Join(dir, "corrupt.dat")
		_ = os.WriteFile(corrupt, raw[:len(raw)-4], 0o644)
		if code, _, _ := captureRun(t, "validate", corrupt); code != 3 {
			t.Errorf("validate corrupt = %d, want 3", code)
		}

		// Exit 4 (content: position 0)
		badPos := append([]byte(nil), raw...)
		ps := binary.LittleEndian.Uint32(badPos[format.OffPhraseStart:])
		badPos[ps+6] = 0
		pos0 := filepath.Join(dir, "pos0.dat")
		_ = os.WriteFile(pos0, badPos, 0o644)
		if code, _, _ := captureRun(t, "validate", pos0); code != 4 {
			t.Errorf("validate pos0 = %d, want 4", code)
		}

		// AC-B15: warning-only DAT (position_sequence: only Rank=2 for ceshi) -> 0 normally, 4 with --strict
		warnBuilder, err := mschxudp.NewBuilder(1700000000, mschxudp.RankModePosition)
		if err != nil {
			t.Fatal(err)
		}
		warnBuilder.AddWord("测试", "ceshi", 2, "base")
		warnDat := filepath.Join(dir, "warn_only.dat")
		if err := warnBuilder.Save(warnDat); err != nil {
			t.Fatal(err)
		}
		if code, out, _ := captureRun(t, "validate", warnDat); code != 0 {
			t.Errorf("AC-B15 validate warning-only = %d, want 0, out=%s", code, out)
		}
		if code, out, _ := captureRun(t, "validate", "--strict", warnDat); code != 4 {
			t.Errorf("AC-B15 validate --strict warning-only = %d, want 4, out=%s", code, out)
		}
	})

	t.Run("check_canary_pass_and_failures", func(t *testing.T) {
		if code, _, _ := captureRun(t, "check-canary"); code != 2 {
			t.Errorf("check-canary no-arg = %d, want 2", code)
		}
		cDat := filepath.Join(dir, "can.dat")
		cMan := filepath.Join(dir, "can.json")
		if code, _, _ := captureRun(t, "build", inTxt, "-o", cDat, "--profile", "lite", "--with-canary", "--manifest", cMan); code != 0 {
			t.Fatalf("build canary failed: %d", code)
		}
		if code, out, _ := captureRun(t, "check-canary", cDat, "--manifest", cMan); code != 0 || !strings.Contains(out, "[CANARY] ✅ PASS") {
			t.Errorf("check-canary text failed: code=%d out=%s", code, out)
		}

		// Tamper manifest sha256 -> exit 1
		b, _ := os.ReadFile(cMan)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		m["sha256"] = strings.Repeat("0", 64)
		badMan := filepath.Join(dir, "bad_can.json")
		nb, _ := json.Marshal(m)
		_ = os.WriteFile(badMan, nb, 0o644)
		if code, _, _ := captureRun(t, "check-canary", cDat, "--manifest", badMan); code != 1 {
			t.Errorf("check-canary tampered sha = %d, want 1", code)
		}
	})
}
