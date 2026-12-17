package mschxudp

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/format"
)

func TestValidatorExitCodesAndContainers(t *testing.T) {
	dir := t.TempDir()
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("中国", "zhongguo", 1, "base")
	good := mustBuildChecked(b)

	cases := []struct {
		name     string
		setup    func() string
		wantCode int
		wantSub  string
	}{
		{
			name:     "missing_file_exit_2",
			setup:    func() string { return filepath.Join(dir, "missing.dat") },
			wantCode: 2,
		},
		{
			name: "too_small_exit_2",
			setup: func() string {
				p := filepath.Join(dir, "small.dat")
				_ = os.WriteFile(p, []byte("mschx"), 0o644)
				return p
			},
			wantCode: 2,
		},
		{
			name: "self_study_55AA8881_exit_2",
			setup: func() string {
				p := filepath.Join(dir, "udl.dat")
				buf := make([]byte, 128)
				copy(buf[0:4], []byte{0x55, 0xAA, 0x88, 0x81})
				_ = os.WriteFile(p, buf, 0o644)
				return p
			},
			wantCode: 2,
			wantSub:  "自学习词汇",
		},
		{
			name: "user_store_55AA8880_exit_2",
			setup: func() string {
				p := filepath.Join(dir, "usr.dat")
				buf := make([]byte, 128)
				copy(buf[0:4], []byte{0x55, 0xAA, 0x88, 0x80})
				_ = os.WriteFile(p, buf, 0o644)
				return p
			},
			wantCode: 2,
			wantSub:  "55AA8880",
		},
		{
			name: "del_container_exit_2",
			setup: func() string {
				p := filepath.Join(dir, "del.dat")
				buf := make([]byte, 128)
				copy(buf[0:4], []byte("DEL "))
				_ = os.WriteFile(p, buf, 0o644)
				return p
			},
			wantCode: 2,
			wantSub:  "删除候选",
		},
		{
			name: "dirty_reserved_bytes_exit_2",
			setup: func() string {
				p := filepath.Join(dir, "dirty_res.dat")
				c := append([]byte(nil), good...)
				c[0x28] = 0x01
				_ = os.WriteFile(p, c, 0o644)
				return p
			},
			wantCode: 2,
		},
		{
			name: "dirty_timestamp_high_exit_2",
			setup: func() string {
				p := filepath.Join(dir, "dirty_tsh.dat")
				c := append([]byte(nil), good...)
				c[0x24] = 0x01
				_ = os.WriteFile(p, c, 0o644)
				return p
			},
			wantCode: 2,
		},
		{
			name: "truncated_file_exit_3",
			setup: func() string {
				p := filepath.Join(dir, "trunc.dat")
				_ = os.WriteFile(p, good[:len(good)-4], 0o644)
				return p
			},
			wantCode: 3,
		},
		{
			name: "dirty_entry_reserved_exit_3",
			setup: func() string {
				p := filepath.Join(dir, "dirty_ent.dat")
				c := append([]byte(nil), good...)
				ps := binary.LittleEndian.Uint32(c[format.OffPhraseStart:])
				c[ps+8] = 0x01
				_ = os.WriteFile(p, c, 0o644)
				return p
			},
			wantCode: 3,
		},
		{
			name: "zero_position_exit_4",
			setup: func() string {
				p := filepath.Join(dir, "pos0.dat")
				c := append([]byte(nil), good...)
				ps := binary.LittleEndian.Uint32(c[format.OffPhraseStart:])
				c[ps+6] = 0
				_ = os.WriteFile(p, c, 0o644)
				return p
			},
			wantCode: 4,
		},
		{
			name: "position_gt_9_exit_4",
			setup: func() string {
				p := filepath.Join(dir, "pos10.dat")
				c := append([]byte(nil), good...)
				ps := binary.LittleEndian.Uint32(c[format.OffPhraseStart:])
				c[ps+6] = 10
				_ = os.WriteFile(p, c, 0o644)
				return p
			},
			wantCode: 4,
		},
		{
			name: "bad_entry_flag_exit_4",
			setup: func() string {
				p := filepath.Join(dir, "badflag.dat")
				c := append([]byte(nil), good...)
				ps := binary.LittleEndian.Uint32(c[format.OffPhraseStart:])
				c[ps+7] = 0x05
				_ = os.WriteFile(p, c, 0o644)
				return p
			},
			wantCode: 4,
		},
		{
			name: "valid_exit_0",
			setup: func() string {
				p := filepath.Join(dir, "ok.dat")
				_ = os.WriteFile(p, good, 0o644)
				return p
			},
			wantCode: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rep := NewDatValidator(1700000000).Validate(tc.setup())
			if rep.ExitCode() != tc.wantCode {
				t.Errorf("ExitCode() = %d, want %d\n%s", rep.ExitCode(), tc.wantCode, rep.FormatText(5))
			}
			if tc.wantSub != "" && !strings.Contains(rep.FormatText(5), tc.wantSub) {
				t.Errorf("expected %q in report text:\n%s", tc.wantSub, rep.FormatText(5))
			}
		})
	}
}

func TestCanaryResolveManifestAndDimensions(t *testing.T) {
	t.Run("resolve_probes", func(t *testing.T) {
		def, err := ResolveProbes(nil, nil)
		if err != nil || len(def) != 2 {
			t.Fatalf("expected 2 default probes, got %v, err=%v", def, err)
		}
		if _, err := ResolveProbes([]string{"a"}, nil); err == nil {
			t.Error("expected mismatch count error")
		}
		if _, err := ResolveProbes([]string{"123"}, []string{"词"}); err == nil {
			t.Error("expected invalid pinyin error")
		}
		if _, err := ResolveProbes([]string{"ci"}, []string{"  "}); err == nil {
			t.Error("expected empty word error")
		}
		custom, err := ResolveProbes([]string{"Zhōng Guó"}, []string{"中国"})
		if err != nil || custom[0].Pinyin != "zhongguo" {
			t.Fatalf("expected normalized custom probe, got %+v, err=%v", custom, err)
		}
	})

	t.Run("validate_manifest_schema", func(t *testing.T) {
		if errs := ValidateManifestSchema("not-an-object"); len(errs) == 0 {
			t.Error("expected error for non-object manifest")
		}
		if errs := ValidateManifestSchema(map[string]any{"format": "wrong"}); len(errs) == 0 {
			t.Error("expected error for wrong format and missing fields")
		}
		badCounts := map[string]any{
			"format":             ManifestFormat,
			"sha256":             strings.Repeat("a", 64),
			"file_size":          100,
			"normal_entry_count": 5,
			"canary_entry_count": 2,
			"total_entry_count":  9,
			"probes":             []any{},
		}
		if errs := ValidateManifestSchema(badCounts); len(errs) == 0 {
			t.Error("expected inconsistent count error")
		}
	})

	t.Run("four_dimensions_pass_and_fail", func(t *testing.T) {
		dir := t.TempDir()
		datPath := filepath.Join(dir, "c.dat")
		mPath := filepath.Join(dir, "c.json")

		probes, _ := ResolveProbes(nil, nil)
		b, _ := NewBuilder(1700000000, RankModeFrequency)
		b.AddWord("测试", "ceshi", 10, "base")
		for _, pr := range probes {
			b.AddWord(pr.Word, pr.Pinyin, CanarySourceRank, "base")
		}
		data := mustBuildChecked(b)
		_ = os.WriteFile(datPath, data, 0o644)
		located := LocateProbes(data, probes)
		m := BuildManifest("lite", datPath, data, 1, located, "2026-12-10T00:00:00Z")
		_ = WriteManifest(mPath, m)

		rep := NewCanaryChecker(1700000000).Check(datPath, mPath)
		if !rep.OK() || rep.ExitCode() != 0 {
			t.Fatalf("expected PASS:\n%s", rep.FormatText())
		}

		// Tamper SHA256 -> MANIFEST FAIL
		m.SHA256 = strings.Repeat("0", 64)
		badMPath := filepath.Join(dir, "bad_sha.json")
		_ = WriteManifest(badMPath, m)
		rep2 := NewCanaryChecker(1700000000).Check(datPath, badMPath)
		if rep2.OK() || rep2.ExitCode() != 1 {
			t.Errorf("expected FAIL on SHA mismatch")
		}
		if d, _ := rep2.Dimension("MANIFEST"); d.Status != "FAIL" {
			t.Errorf("expected MANIFEST FAIL, got %s", d.Status)
		}

		// Missing probe in DAT -> CANARY FAIL
		bNoProbe, _ := NewBuilder(1700000000, RankModeFrequency)
		bNoProbe.AddWord("测试", "ceshi", 10, "base")
		noProbePath := filepath.Join(dir, "no_probe.dat")
		_ = os.WriteFile(noProbePath, mustBuildChecked(bNoProbe), 0o644)
		rep3 := NewCanaryChecker(1700000000).Check(noProbePath, mPath)
		if d, _ := rep3.Dimension("CANARY"); d.Status != "FAIL" {
			t.Errorf("expected CANARY FAIL, got %s", d.Status)
		}
	})
}

func TestValidatorAcceptsVAliasEntries(t *testing.T) {
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	b.AddWord("举", "ju", 100, "base")
	b.AddWord("居", "ju", 90, "base")
	path := filepath.Join(t.TempDir(), "valias.dat")
	if err := b.Save(path); err != nil {
		t.Fatal(err)
	}
	rep := NewDatValidator(0).Validate(path)
	if rep.ExitCode() != 0 {
		t.Fatalf("validator exit code = %d, issues=%+v", rep.ExitCode(), rep.Issues)
	}
	for _, issue := range rep.Issues {
		if issue.Code == "duplicate_entry" || issue.Code == "position_sequence" {
			t.Fatalf("unexpected issue %s: %s", issue.Code, issue.Message)
		}
	}
}

func TestCanaryJVProbeRoundTrip(t *testing.T) {
	probes, err := ResolveProbes([]string{"jv"}, []string{"微软探针甲"})
	if err != nil {
		t.Fatal(err)
	}
	if probes[0].Pinyin != "jv" || probes[0].Word != "微软探针甲" {
		t.Fatalf("probe resolved to %+v", probes[0])
	}
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AliasV = true
	b.AddWord("举", "ju", 9000, "base")
	for _, pr := range probes {
		b.AddWord(pr.Word, pr.Pinyin, CanarySourceRank, "base")
	}
	data := mustBuildChecked(b)

	dir := t.TempDir()
	datPath := filepath.Join(dir, "valias_canary.dat")
	manifestPath := filepath.Join(dir, "valias_canary.json")
	if err := os.WriteFile(datPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	located := LocateProbes(data, probes)
	if len(located) != 1 || !located[0].Found {
		t.Fatalf("jv probe not located: %+v", located)
	}
	manifest := BuildManifest("custom", datPath, data, 2, located, "2026-12-11T00:00:00Z")
	if err := WriteManifest(manifestPath, manifest); err != nil {
		t.Fatal(err)
	}
	rep := NewCanaryChecker(0).Check(datPath, manifestPath)
	if rep.ExitCode() != 0 || !rep.OK() {
		t.Fatalf("canary check failed: %s", rep.Verdict())
	}
}
