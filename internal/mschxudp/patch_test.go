package mschxudp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func buildTestBaseDAT(t *testing.T, dir, name string, entries []DictEntry) string {
	t.Helper()
	p := filepath.Join(dir, name)
	data, err := serializePatchEntries(entries, 1700000000)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeRuleFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPatchAC01_NoOpDropMissing(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "中国", Pinyin: "zhongguo", Rank: 1},
		{Text: "北京", Pinyin: "beijing", Rank: 1},
	})
	dropFile := writeRuleFile(t, dir, "drop.txt", "不存在词条\nnonexistent\t不存在\n")
	out := filepath.Join(dir, "out.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.DropFiles = []string{dropFile}

	rep, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if rep.Output.Entries != 2 || rep.Summary.Inserted != 0 || rep.Summary.DroppedGlobal != 0 || rep.Summary.DroppedExact != 0 || rep.Summary.NetDelta != 0 {
		t.Fatalf("unexpected report: %+v", rep.Summary)
	}
	if code := NewDatValidator(0).Validate(out).ExitCode(); code != 0 {
		t.Fatalf("validator exit code = %d, want 0", code)
	}
}

func TestPatchAC02_AddTwoColInsertAndUpdate(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "中国", Pinyin: "zhongguo", Rank: 3},
	})
	addFile := writeRuleFile(t, dir, "add.txt", "zhongguo\t中国\ncikutanzhen\t词库探针\n")
	out := filepath.Join(dir, "out.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.AddFiles = []string{addFile}

	rep, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if rep.Summary.Inserted != 1 || rep.Summary.Updated != 1 || rep.Output.Entries != 2 {
		t.Fatalf("unexpected summary: %+v (out=%d)", rep.Summary, rep.Output.Entries)
	}

	p := NewParser()
	if _, err := p.Load(out, true); err != nil {
		t.Fatal(err)
	}
	if p.Entries[0].Text != "中国" || p.Entries[0].Rank != 1 {
		t.Fatalf("updated entry = %+v, want Rank=1", p.Entries[0])
	}
	if p.Entries[1].Text != "词库探针" || p.Entries[1].Rank != 1 {
		t.Fatalf("inserted entry = %+v, want Rank=1", p.Entries[1])
	}
}

func TestPatchAC03_AddThreeColExplicitRank(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "北京", Pinyin: "beijing", Rank: 1},
	})
	addFile := writeRuleFile(t, dir, "add.txt", "shuju\t书局\t4\n")
	out := filepath.Join(dir, "out.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.AddFiles = []string{addFile}
	opts.PinRank = 1

	if _, err := PatchFile(opts); err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	p := NewParser()
	if _, err := p.Load(out, true); err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 2 || p.Entries[1].Text != "书局" || p.Entries[1].Rank != 4 {
		t.Fatalf("unexpected entries: %+v", p.Entries)
	}
}

func TestPatchAC04_DemoteExistingSwitch(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "数据", Pinyin: "shuju", Rank: 1},
	})
	addFile := writeRuleFile(t, dir, "add.txt", "shuju\t书局\n")

	// DemoteExisting = true -> peer demoted to Rank 2
	outTrue := filepath.Join(dir, "out_true.dat")
	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = outTrue
	opts.AddFiles = []string{addFile}
	opts.DemoteExisting = true

	repTrue, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("DemoteExisting=true failed: %v", err)
	}
	if repTrue.Summary.Demoted != 1 {
		t.Fatalf("demoted = %d, want 1", repTrue.Summary.Demoted)
	}
	p1 := NewParser()
	if _, err := p1.Load(outTrue, true); err != nil {
		t.Fatal(err)
	}
	if p1.Entries[0].Text != "书局" || p1.Entries[0].Rank != 1 || p1.Entries[1].Text != "数据" || p1.Entries[1].Rank != 2 {
		t.Fatalf("DemoteExisting=true entries = %+v", p1.Entries)
	}

	// DemoteExisting = false -> peer keeps Rank 1, but pinned word comes first
	outFalse := filepath.Join(dir, "out_false.dat")
	opts.OutputPath = outFalse
	opts.DemoteExisting = false
	repFalse, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("DemoteExisting=false failed: %v", err)
	}
	if repFalse.Summary.Demoted != 0 {
		t.Fatalf("demoted = %d, want 0", repFalse.Summary.Demoted)
	}
	p2 := NewParser()
	if _, err := p2.Load(outFalse, true); err != nil {
		t.Fatal(err)
	}
	if p2.Entries[0].Text != "书局" || p2.Entries[0].Rank != 1 || p2.Entries[1].Text != "数据" || p2.Entries[1].Rank != 1 {
		t.Fatalf("DemoteExisting=false entries = %+v", p2.Entries)
	}
}

func TestPatchAC05_DropGlobalAndExact(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "噪音词", Pinyin: "zaoyin", Rank: 1},
		{Text: "噪音词", Pinyin: "zaoci", Rank: 1},
		{Text: "阿房宫", Pinyin: "afanggong", Rank: 1},
		{Text: "阿房宫", Pinyin: "epanggong", Rank: 1},
	})
	dropFile := writeRuleFile(t, dir, "drop.txt", "噪音词\nafanggong\t阿房宫\n")
	out := filepath.Join(dir, "out.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.DropFiles = []string{dropFile}

	rep, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if rep.Summary.DroppedGlobal != 2 || rep.Summary.DroppedExact != 1 || rep.Output.Entries != 1 {
		t.Fatalf("unexpected summary: %+v (out=%d)", rep.Summary, rep.Output.Entries)
	}
	p := NewParser()
	if _, err := p.Load(out, true); err != nil {
		t.Fatal(err)
	}
	if p.Entries[0].Pinyin != "epanggong" || p.Entries[0].Text != "阿房宫" {
		t.Fatalf("remaining entry = %+v", p.Entries[0])
	}
}

func TestPatchAC06_AddOverridesDropPriority(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "阿房宫", Pinyin: "afanggong", Rank: 1},
		{Text: "阿房宫", Pinyin: "wrong", Rank: 1},
	})
	dropFile := writeRuleFile(t, dir, "drop.txt", "阿房宫\n")
	addFile := writeRuleFile(t, dir, "add.txt", "epanggong\t阿房宫\n")
	out := filepath.Join(dir, "out.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.DropFiles = []string{dropFile}
	opts.AddFiles = []string{addFile}

	rep, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if rep.Summary.DroppedGlobal != 2 || rep.Summary.Inserted != 1 || rep.Output.Entries != 1 {
		t.Fatalf("unexpected summary: %+v", rep.Summary)
	}
	p := NewParser()
	if _, err := p.Load(out, true); err != nil {
		t.Fatal(err)
	}
	if p.Entries[0].Pinyin != "epanggong" || p.Entries[0].Text != "阿房宫" {
		t.Fatalf("final entry = %+v, want epanggong/阿房宫", p.Entries[0])
	}
}

func TestPatchAC07_MultiFilesBOMCommentsAndLastWriteWins(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "原有词", Pinyin: "yuanyou", Rank: 1},
	})
	add1 := writeRuleFile(t, dir, "add1.txt", "\xEF\xBB\xBF# comment\n\nceshi\t测试\t5\n")
	add2 := writeRuleFile(t, dir, "add2.txt", "ceshi\t测试\t2\n# invalid ignored in non-strict\nbadline\n")
	drop1 := writeRuleFile(t, dir, "drop1.txt", "\xEF\xBB\xBF# drop\n不存在\n")
	out := filepath.Join(dir, "out.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.AddFiles = []string{add1, add2}
	opts.DropFiles = []string{drop1}

	rep, err := PatchFile(opts)
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if rep.Rules.AddValid != 1 || rep.Rules.AddDeduplicated != 1 || rep.Rules.SkippedLines != 1 {
		t.Fatalf("unexpected rules summary: %+v", rep.Rules)
	}
	p := NewParser()
	if _, err := p.Load(out, true); err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != 2 || p.Entries[1].Text != "测试" || p.Entries[1].Rank != 2 {
		t.Fatalf("expected last-write-wins Rank=2, got %+v", p.Entries)
	}
}

func TestPatchAC08_AC09_DeterministicAndValidDAT(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "旧词一", Pinyin: "alpha", Rank: 1},
		{Text: "旧词二", Pinyin: "beta", Rank: 1},
		{Text: "保留词", Pinyin: "gamma", Rank: 1},
	})
	addFile := writeRuleFile(t, dir, "add.txt", "alpha\t置顶词\nbeta\t旧词二\t1\ndelta\t全新词\n")
	dropFile := writeRuleFile(t, dir, "drop.txt", "旧词一\n")

	var firstDAT, firstJSON []byte
	for i := 0; i < 10; i++ {
		out := filepath.Join(dir, "out.dat")
		opts := DefaultPatchOptions()
		opts.BasePath = base
		opts.OutputPath = out
		opts.AddFiles = []string{addFile}
		opts.DropFiles = []string{dropFile}
		opts.Timestamp = 1700000000

		rep, err := PatchFile(opts)
		if err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
		datBytes, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		jsonBytes, err := json.Marshal(rep)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstDAT = datBytes
			firstJSON = jsonBytes
			// AC-09: full mschxudp validation
			if code := NewDatValidator(0).Validate(out).ExitCode(); code != 0 {
				t.Fatalf("AC-09 validator exit code = %d, want 0", code)
			}
		} else {
			if !bytes.Equal(firstDAT, datBytes) {
				t.Fatalf("AC-08 run %d produced non-deterministic DAT bytes", i)
			}
			if !bytes.Equal(firstJSON, jsonBytes) {
				t.Fatalf("AC-08 run %d produced non-deterministic JSON bytes", i)
			}
		}
	}
}

func TestPatchAC12_DiffIntegration(t *testing.T) {
	dir := t.TempDir()
	base := buildTestBaseDAT(t, dir, "base.dat", []DictEntry{
		{Text: "旧首位", Pinyin: "alpha", Rank: 1},
		{Text: "稳固", Pinyin: "beta", Rank: 1},
	})
	addFile := writeRuleFile(t, dir, "add.txt", "alpha\t新首位\n")
	dropFile := writeRuleFile(t, dir, "drop.txt", "旧首位\n")
	out := filepath.Join(dir, "patched.dat")

	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.AddFiles = []string{addFile}
	opts.DropFiles = []string{dropFile}

	if _, err := PatchFile(opts); err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}

	diffRep, err := DiffFiles(base, out, DefaultDiffOptions())
	if err != nil {
		t.Fatalf("DiffFiles failed: %v", err)
	}
	if diffRep.Summary.Added != 1 || diffRep.Summary.Removed != 1 {
		t.Fatalf("diff summary = %+v, want added=1 removed=1", diffRep.Summary)
	}
	if diffRep.Rank1Flips.TotalFlips != 1 || diffRep.Rank1Flips.ByCause.OldWinnerRemoved != 1 {
		t.Fatalf("diff flips = %+v, want 1 old_winner_removed", diffRep.Rank1Flips)
	}
}
