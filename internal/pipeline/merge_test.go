package pipeline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRimeAndExtendedClean(t *testing.T) {
	rime := "---\nname: base\n...\n# comment\n中国\tzhong guo\t100\n纯词频\t50\n词\tci\nbad\t-1\n"
	parsed := ParseRimeContent(rime)
	if len(parsed) != 3 {
		t.Fatalf("expected 3 parsed entries, got %d: %+v", len(parsed), parsed)
	}

	ext := "---\nname: ext\n...\n# c\n明日方舟\tming ri fang zhou\n单\tdan\n"
	extParsed := ParseExtendedDict(ext)
	if len(extParsed) != 2 {
		t.Fatalf("expected 2 extended entries, got %d", len(extParsed))
	}

	cases := []struct {
		word, py string
		ok       bool
		wantCode string
	}{
		{"明日方舟", "ming ri fang zhou", true, "mingrifangzhou"},
		{"单", "dan", false, ""},
		{"七个字的超长词条", "qigezi", false, ""},
		{"English", "english", false, ""},
		{"中文", "123", false, ""},
	}
	for _, tc := range cases {
		code, ok := CleanExtended(tc.word, tc.py)
		if ok != tc.ok || code != tc.wantCode {
			t.Errorf("CleanExtended(%q, %q) = (%q, %v), want (%q, %v)", tc.word, tc.py, code, ok, tc.wantCode, tc.ok)
		}
	}
}

func TestFlattenConstantFreqB1AndMergeBase(t *testing.T) {
	tencent := FlattenConstantFreq("rime-ice_tencent.txt", []RawEntry{
		{Word: "中国", Pinyin: "zhong guo", Freq: 100},
	})
	if tencent[0].Freq != ConstantFreqFallback {
		t.Fatalf("expected constant freq downgraded to 1, got %d", tencent[0].Freq)
	}

	nonConst := FlattenConstantFreq("rime-ice_base.txt", []RawEntry{
		{Word: "中国", Pinyin: "zhong guo", Freq: 500},
	})
	if nonConst[0].Freq != 500 {
		t.Fatalf("non-constant source freq altered: %d", nonConst[0].Freq)
	}

	base := []RawEntry{
		{Word: "银行", Pinyin: "yin hang", Freq: 500},
		{Word: "银行", Pinyin: "yin xing", Freq: 200},
	}
	merged := MergeBase([][]RawEntry{base, tencent})
	if len(merged) != 3 {
		t.Fatalf("expected 3 entries (2 for 银行 + 1 for 中国), got %d", len(merged))
	}
	if merged[0].Word != "银行" || merged[0].Freq != 500 {
		t.Fatalf("expected 银行 with max freq 500 first, got %+v", merged[0])
	}
}

func TestMergeBasePolyphonicAndASafeAuthority(t *testing.T) {
	base := []RawEntry{
		{Word: "银行", Pinyin: "yin hang", Freq: 500, Source: "base"},
		{Word: "银行", Pinyin: "yin xing", Freq: 500, Source: "base"},
		{Word: "长三角", Pinyin: "chang san jiao", Freq: 300, Source: "base"},
		{Word: "纯词频词", Pinyin: "", Freq: 200, Source: "base"},
		{Word: "零频词", Pinyin: "ling pin ci", Freq: 0, Source: "base"},
	}
	readings := BuildBaseReadings(base)
	if ConflictsWithBaseReading("银行", "yinhang", readings) {
		t.Error("valid reading yinhang should not conflict")
	}
	if ConflictsWithBaseReading("银行", "yinxing", readings) {
		t.Error("valid polyphonic reading yinxing should not conflict")
	}
	if !ConflictsWithBaseReading("长三角", "zhangsanjiao", readings) {
		t.Error("bad reading zhangsanjiao should conflict with base")
	}
	if ConflictsWithBaseReading("纯词频词", "chuncipinci", readings) {
		t.Error("word without base reading should not conflict")
	}
	if ConflictsWithBaseReading("零频词", "other", readings) {
		t.Error("freq < WRITABLE_MIN_FREQ must not establish reading authority")
	}
	if ConflictsWithBaseReading("未收录新词", "weishouluxinci", readings) {
		t.Error("OOV word should not conflict")
	}

	cw := BuildCharWeight([][]RawEntry{base})
	bg := NewBigramModel()
	for _, e := range base {
		bg.AddWord(e.Word)
	}

	ext := []RawEntry{
		{Word: "长三角", Pinyin: "zhangsanjiao", Freq: 1, Source: "wiki"},
		{Word: "明日方舟", Pinyin: "mingrifangzhou", Freq: 1, Source: "moegirl"},
		{Word: "银行", Pinyin: "yin hang", Freq: 1, Source: "wiki"}, // duplicate of base
	}
	stats := make(map[string]int)
	merged := MergeExtended(base, ext, cw, bg, readings, stats)
	if stats["dropped_ext_bad_reading"] != 1 {
		t.Fatalf("expected 1 dropped bad reading, got %d", stats["dropped_ext_bad_reading"])
	}
	foundOOV := false
	for _, e := range merged {
		if e.Word == "明日方舟" {
			foundOOV = true
		}
		if e.Word == "长三角" && e.Pinyin == "zhangsanjiao" {
			t.Error("bad reading should have been dropped")
		}
	}
	if !foundOOV {
		t.Error("OOV extended word should be preserved")
	}
}

func TestRunMergeEndToEndAndMetadata(t *testing.T) {
	cacheDir := t.TempDir()
	outDir := t.TempDir()
	changelog := filepath.Join(outDir, "CHANGELOG.md")

	// Missing required base -> error
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir}); err == nil {
		t.Fatal("expected error when base files are missing")
	}

	// Populate all required base files
	for _, name := range MergeBaseFiles {
		if OptionalMergeFiles[name] {
			continue
		}
		content := "中国\tzhong guo\t100\n"
		if name == "rime-ice_base.txt" {
			content = "中国\tzhong guo\t500\n长三角\tchang san jiao\t300\n纯词频\t200\n"
		}
		_ = os.WriteFile(filepath.Join(cacheDir, name), []byte(content), 0o644)
	}
	_ = os.WriteFile(filepath.Join(cacheDir, "ext-zhwiki.dict.yaml"),
		[]byte("---\nname: zhwiki\n...\n长三角\tzhang san jiao\n明日方舟\tming ri fang zhou\n"), 0o644)

	// Copy real SCEL fixture into .cache/scel/
	scelDir := filepath.Join(cacheDir, "scel")
	_ = os.MkdirAll(scelDir, 0o755)
	scelBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "valid_mock.scel"))
	if err == nil {
		_ = os.WriteFile(filepath.Join(scelDir, "mock.scel"), scelBytes, 0o644)
	}

	usable, err := RunMerge(MergeOptions{
		CacheDir:      cacheDir,
		OutputDir:     outDir,
		ChangelogPath: changelog,
	})
	if err != nil {
		t.Fatalf("RunMerge failed: %v", err)
	}
	if usable < 3 {
		t.Fatalf("expected >= 3 usable entries, got %d", usable)
	}

	metaRaw, err := os.ReadFile(filepath.Join(outDir, "msp_full.meta.json"))
	if err != nil {
		t.Fatalf("msp_full.meta.json missing: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		t.Fatal(err)
	}
	if meta["format"] != "msp-dict-merge-metadata/1" {
		t.Errorf("unexpected meta format: %v", meta["format"])
	}
	ms, _ := meta["merge_stats"].(map[string]any)
	if cnt, _ := ms["dropped_ext_bad_reading"].(float64); cnt < 1 {
		t.Errorf("expected dropped_ext_bad_reading >= 1 in meta, got %v", ms)
	}
	if _, err := os.Stat(changelog); err != nil {
		t.Errorf("CHANGELOG.md missing: %v", err)
	}

	// Verify 纯词频 without pinyin was not written to msp_full.txt
	fullTxt, _ := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
	if strings.Contains(string(fullTxt), "纯词频") {
		t.Errorf("entry without pinyin must not be written to msp_full.txt")
	}
}
