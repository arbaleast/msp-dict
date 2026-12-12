package pipeline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRimeAndExtendedClean(t *testing.T) {
	rime := "---\nname: base\n...\n# comment\n中国\tzhong guo\t100\n纯词频\t50\n词\tci\nbad\t-1\n"
	parsed, err := ParseRimeContent(rime)
	if err != nil {
		t.Fatalf("ParseRimeContent failed: %v", err)
	}
	if len(parsed) != 3 {
		t.Fatalf("expected 3 parsed entries, got %d: %+v", len(parsed), parsed)
	}

	ext := "---\nname: ext\n...\n# c\n明日方舟\tming ri fang zhou\n单\tdan\n"
	extParsed, err := ParseExtendedDict(ext)
	if err != nil {
		t.Fatalf("ParseExtendedDict failed: %v", err)
	}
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
	for _, constFile := range []string{"rime-ice_tencent.txt", "rime-ice_ext.txt", "rime-frost_luna_pinyin.txt"} {
		got := FlattenConstantFreq(constFile, []RawEntry{
			{Word: "中国", Pinyin: "zhong guo", Freq: 100},
		})
		if got[0].Freq != ConstantFreqFallback {
			t.Fatalf("%s: expected constant freq downgraded to 1, got %d", constFile, got[0].Freq)
		}
	}

	tencent := FlattenConstantFreq("rime-ice_tencent.txt", []RawEntry{
		{Word: "中国", Pinyin: "zhong guo", Freq: 100},
	})
	cwConst := BuildCharWeight([][]RawEntry{tencent})
	cwOne := BuildCharWeight([][]RawEntry{{{Word: "中国", Pinyin: "zhong guo", Freq: 1}}})
	if cwConst['中'] != cwOne['中'] {
		t.Fatalf("BuildCharWeight should use downgraded freq 1: got %v, want %v", cwConst['中'], cwOne['中'])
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

func TestRunMergeNoExtendedAndStrictExt(t *testing.T) {
	cacheDir := t.TempDir()
	outDir := t.TempDir()
	for _, name := range MergeBaseFiles {
		if OptionalMergeFiles[name] {
			continue
		}
		_ = os.WriteFile(filepath.Join(cacheDir, name), []byte("中国\tzhong guo\t500\n"), 0o644)
	}
	_ = os.WriteFile(filepath.Join(cacheDir, "ext-zhwiki.dict.yaml"),
		[]byte("---\nname: zhwiki\n...\n明日方舟\tming ri fang zhou\n"), 0o644)

	// AC-B09: NoExtended=true must skip extended sources
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, NoExtended: true}); err != nil {
		t.Fatalf("NoExtended=true failed: %v", err)
	}
	fullTxt, _ := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
	if strings.Contains(string(fullTxt), "明日方舟") {
		t.Error("NoExtended=true must not include extended entries")
	}

	// AC-M14：先补齐两个扩展 YAML，确保错误确实来自损坏的 SCEL 而不是缺源。
	_ = os.WriteFile(filepath.Join(cacheDir, "ext-moegirl.dict.yaml"),
		[]byte("---\nname: moegirl\n...\n萌娘词\tmeng niang ci\n"), 0o644)
	scelDir := filepath.Join(cacheDir, "scel")
	_ = os.MkdirAll(scelDir, 0o755)
	_ = os.WriteFile(filepath.Join(scelDir, "corrupt.scel"), []byte("bad-scel-header"), 0o644)

	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir}); err != nil {
		t.Fatalf("non-strict corrupt SCEL should warn and continue: %v", err)
	}
	_, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, StrictExt: true})
	if err == nil {
		t.Fatal("StrictExt=true should fail on corrupt .scel")
	}
	if !strings.Contains(err.Error(), "SCEL") || !strings.Contains(err.Error(), "corrupt.scel") {
		t.Fatalf("error must point at SCEL parsing, got %v", err)
	}
}

// AC-M16：扩展打分排序确定性（primary/secondary/词长/word/pinyin），且扩展行整体在基础行之后。
func TestAC_M16_ExtendedScoringOrder(t *testing.T) {
	base := []RawEntry{{Word: "基础", Pinyin: "jichu", Freq: 100, Source: "base"}}
	ext := []RawEntry{
		{Word: "甲乙", Pinyin: "yi", Freq: 1, Source: "wiki"},
		{Word: "丙丁", Pinyin: "bing", Freq: 1, Source: "wiki"},
		{Word: "乙甲", Pinyin: "er", Freq: 1, Source: "wiki"},
	}
	// 无 bigram（Total=0）时 primary 退化为 secondary，便于精确控制排序。
	charWeight := map[rune]float64{'甲': 1, '乙': 1, '丙': 2, '丁': 2}
	readings := BuildBaseReadings(base)
	merged := MergeExtended(base, ext, charWeight, NewBigramModel(), readings, map[string]int{})

	got := make([]string, 0, len(merged))
	for _, e := range merged {
		got = append(got, e.Word)
	}
	// secondary: 丙丁=2 > 乙甲=甲乙=1；同分按 word 升序（乙 0x4E59 < 甲 0x7532）。
	want := []string{"基础", "丙丁", "乙甲", "甲乙"}
	if len(got) != len(want) {
		t.Fatalf("merged = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("merged order = %v, want %v", got, want)
		}
	}
}

// AC-M17：合并阶段不注入 Canary 探针——产物里不存在 cikutanzhen / zuiweitan。
func TestAC_M17_MergeDoesNotInjectCanary(t *testing.T) {
	cacheDir := t.TempDir()
	outDir := t.TempDir()
	for _, name := range MergeBaseFiles {
		if OptionalMergeFiles[name] {
			continue
		}
		_ = os.WriteFile(filepath.Join(cacheDir, name), []byte("中国\tzhong guo\t100\n"), 0o644)
	}
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, NoExtended: true}); err != nil {
		t.Fatalf("RunMerge failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []string{"cikutanzhen", "zuiweitan", "词库探针已生效", "词库尾部已生效"} {
		if strings.Contains(string(raw), probe) {
			t.Fatalf("msp_full.txt must not contain canary probe %q", probe)
		}
	}
}

// AC-M18：4 列 TSV（词\t拼音\t频次\t来源）喂入解析器时的现状语义——逐行跳过、不报错。
func TestAC_M18_FourColumnTSVIsSkipped(t *testing.T) {
	content := "中国\tzhongguo\t100\tbase\n北京\tbeijing\t50\tbase\n"
	entries, err := ParseRimeContent(content)
	if err != nil {
		t.Fatalf("ParseRimeContent returned error: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("4-column TSV should be skipped row by row, got %d entries: %+v", len(entries), entries)
	}

	// 扩展词典同格式（>=2 列只取前两列）不受影响，锁住两者差异。
	ext, err := ParseExtendedDict("---\n...\n中国\tzhongguo\t100\tbase\n")
	if err != nil {
		t.Fatalf("ParseExtendedDict returned error: %v", err)
	}
	if len(ext) != 1 || ext[0].Word != "中国" || ext[0].Pinyin != "zhongguo" || ext[0].Freq != 1 {
		t.Fatalf("extended parser should take first two columns, got %+v", ext)
	}
}

// AC-M19：单行超过 4 MiB 必须返回错误，而不是静默丢弃后续内容。
func TestAC_M19_OverlongLineReturnsError(t *testing.T) {
	huge := strings.Repeat("长", 1_400_001) // 4.2 MB（UTF-8 3 字节/字），超过 4 MiB 上限

	rimeInput := huge + "\tci\t1\n"
	if entries, err := ParseRimeContent(rimeInput); err == nil {
		t.Fatalf("ParseRimeContent should fail on overlong line, got %d entries", len(entries))
	}

	extInput := "---\nname: ext\n...\n" + huge + "\tci\n"
	if entries, err := ParseExtendedDict(extInput); err == nil {
		t.Fatalf("ParseExtendedDict should fail on overlong line, got %d entries", len(entries))
	}
}

// meta.sources 必须稳定序列化为 []，而不是 null。
func TestAC_M_metaSourcesEmptyIsArray(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "msp_full.txt"), []byte("中国\tzhong guo\t1\tbase\n"), 0o644)
	if err := writeMergeMetadata(dir, dir, nil, 0, 0, nil, nil, FreqModeB1, nil); err != nil {
		t.Fatalf("writeMergeMetadata failed: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "msp_full.meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	sources, ok := meta["sources"].([]any)
	if !ok {
		t.Fatalf("sources should be a JSON array, got %T (%v)", meta["sources"], meta["sources"])
	}
	if len(sources) != 0 {
		t.Fatalf("sources should be empty, got %+v", sources)
	}
	if strings.Contains(string(raw), "\"sources\": null") {
		t.Fatal("sources must not serialize as null")
	}
}

func TestAC_M04_ThreeColumnNegativeFreq(t *testing.T) {
	entries, err := ParseRimeContent("好\tci\t-1\n中国\tzhong guo\t1\n")
	if err != nil {
		t.Fatalf("ParseRimeContent failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Word != "中国" {
		t.Fatalf("3-column negative freq must be skipped, got %+v", entries)
	}
}

func TestAC_M05_CrossSourceMaxFreq(t *testing.T) {
	merged := MergeBase([][]RawEntry{
		{{Word: "中国", Pinyin: "zhong guo", Freq: 100}},
		{{Word: "中国", Pinyin: "zhong guo", Freq: 500}},
	})
	if len(merged) != 1 || merged[0].Freq != 500 {
		t.Fatalf("word-level max across sources must win, got %+v", merged)
	}
}

func writeBaseFixtures(t *testing.T, cacheDir, baseContent string) {
	t.Helper()
	for _, name := range MergeBaseFiles {
		if OptionalMergeFiles[name] {
			continue
		}
		content := "中国\tzhong guo\t100\n"
		if name == "rime-ice_base.txt" {
			content = baseContent
		}
		if err := os.WriteFile(filepath.Join(cacheDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := warnWriter
	buf := &bytes.Buffer{}
	warnWriter = buf
	t.Cleanup(func() { warnWriter = old })
	return buf
}

func TestAC_M20_ChangelogDefaultAndWriteFailure(t *testing.T) {
	if DefaultMergeChangelogPath != ".tmp/merge_changelog.md" {
		t.Fatalf("default changelog = %q", DefaultMergeChangelogPath)
	}
	cacheDir := t.TempDir()
	writeBaseFixtures(t, cacheDir, "中国\tzhong guo\t100\n")

	outDir := t.TempDir()
	nested := filepath.Join(outDir, "logs", "merge_changelog.md")
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, ChangelogPath: nested, NoExtended: true}); err != nil {
		t.Fatalf("nested changelog should be created: %v", err)
	}
	if _, err := os.Stat(nested); err != nil {
		t.Fatalf("changelog missing: %v", err)
	}

	blocker := filepath.Join(outDir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	badPath := filepath.Join(blocker, "changelog.md")
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, ChangelogPath: badPath, NoExtended: true}); err == nil {
		t.Fatal("changelog write failure must be returned")
	}
}

func TestAC_M21_AtomicOutputsAndSHAErrors(t *testing.T) {
	cacheDir := t.TempDir()
	writeBaseFixtures(t, cacheDir, "中国\tzhong guo\t100\n")

	t.Run("success_no_part", func(t *testing.T) {
		outDir := t.TempDir()
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, NoExtended: true}); err != nil {
			t.Fatalf("RunMerge failed: %v", err)
		}
		parts, _ := filepath.Glob(filepath.Join(outDir, "*.part"))
		if len(parts) != 0 {
			t.Fatalf("leftover .part files: %v", parts)
		}
	})

	t.Run("txt_rename_failure_cleans_part", func(t *testing.T) {
		outDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(outDir, "msp_full.txt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, NoExtended: true}); err == nil {
			t.Fatal("rename onto a directory must fail")
		}
		parts, _ := filepath.Glob(filepath.Join(outDir, "*.part"))
		if len(parts) != 0 {
			t.Fatalf("leftover .part files: %v", parts)
		}
	})

	t.Run("meta_rename_failure_cleans_part", func(t *testing.T) {
		outDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(outDir, "msp_full.meta.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, NoExtended: true}); err == nil {
			t.Fatal("meta rename onto a directory must fail")
		}
		parts, _ := filepath.Glob(filepath.Join(outDir, "*.part"))
		if len(parts) != 0 {
			t.Fatalf("leftover .part files: %v", parts)
		}
	})

	if _, err := sha256File(filepath.Join(cacheDir, "missing.txt")); err == nil {
		t.Fatal("sha256File must return an error for a missing file")
	}
}

func TestAC_M22_NormalizeAndEncoding(t *testing.T) {
	t.Run("normalized_output_and_bom", func(t *testing.T) {
		cacheDir := t.TempDir()
		writeBaseFixtures(t, cacheDir, "\ufeff中国\tzhong guo\t100\n")
		if err := os.WriteFile(filepath.Join(cacheDir, "ext-zhwiki.dict.yaml"),
			[]byte("---\nname: zhwiki\n...\n明日方舟\tming ri fang zhou\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outDir := t.TempDir()
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir}); err != nil {
			t.Fatalf("RunMerge failed: %v", err)
		}
		full, _ := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
		text := string(full)
		if !strings.Contains(text, "中国\tzhongguo\t100\tbase") {
			t.Fatalf("base pinyin must be normalized:\n%s", text)
		}
		if !strings.Contains(text, "明日方舟\tmingrifangzhou\t1\twiki") {
			t.Fatalf("extended pinyin must be normalized:\n%s", text)
		}
		if strings.Contains(text, "\ufeff") || strings.Contains(text, "zhong guo") {
			t.Fatalf("BOM/spaced pinyin leaked into output:\n%s", text)
		}
	})

	t.Run("invalid_utf8_row_skipped", func(t *testing.T) {
		cacheDir := t.TempDir()
		writeBaseFixtures(t, cacheDir, "坏\xff\tbad\t1\n中国\tzhong guo\t1\n")
		outDir := t.TempDir()
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir, NoExtended: true}); err != nil {
			t.Fatalf("RunMerge failed: %v", err)
		}
		full, _ := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
		text := string(full)
		if strings.Contains(text, "坏") {
			t.Fatalf("invalid UTF-8 row must be skipped:\n%s", text)
		}
		if !strings.Contains(text, "中国\tzhongguo\t100\tbase") {
			t.Fatalf("valid row missing:\n%s", text)
		}
	})
}

func TestAC_M23_ExistingWritableOnlyAndExtWarning(t *testing.T) {
	t.Run("freq0_base_does_not_block_ext", func(t *testing.T) {
		cacheDir := t.TempDir()
		writeBaseFixtures(t, cacheDir, "同词\ttong ci\t0\n中国\tzhong guo\t100\n")
		if err := os.WriteFile(filepath.Join(cacheDir, "ext-zhwiki.dict.yaml"),
			[]byte("---\nname: zhwiki\n...\n同词\ttong ci\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outDir := t.TempDir()
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir}); err != nil {
			t.Fatalf("RunMerge failed: %v", err)
		}
		full, _ := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
		if !strings.Contains(string(full), "同词\ttongci\t1\twiki") {
			t.Fatalf("freq=0 base row must not swallow extended reading:\n%s", full)
		}
	})

	t.Run("missing_ext_warns", func(t *testing.T) {
		buf := captureWarnings(t)
		cacheDir := t.TempDir()
		writeBaseFixtures(t, cacheDir, "中国\tzhong guo\t100\n")
		outDir := t.TempDir()
		if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: outDir}); err != nil {
			t.Fatalf("RunMerge failed: %v", err)
		}
		got := buf.String()
		if !strings.Contains(got, "ext-moegirl.dict.yaml") || !strings.Contains(got, "缺失或为空") {
			t.Fatalf("missing extended YAML must warn, got %q", got)
		}
	})
}

// TestMergeBaseZeroFreqDoesNotOverride locks the strict '>' comparison:
// Freq=0 from any source must never overwrite an existing positive-frequency
// record for the same (word, normalized pinyin).
func TestMergeBaseZeroFreqDoesNotOverride(t *testing.T) {
	t.Run("zero_then_positive", func(t *testing.T) {
		merged := MergeBase([][]RawEntry{
			{{Word: "中国", Pinyin: "zhong guo", Freq: 0}},
			{{Word: "中国", Pinyin: "zhongguo", Freq: 500}},
		})
		if len(merged) != 1 || merged[0].Freq != 500 {
			t.Fatalf("positive freq must replace leading zero: %+v", merged)
		}
	})
	t.Run("positive_then_zero", func(t *testing.T) {
		merged := MergeBase([][]RawEntry{
			{{Word: "中国", Pinyin: "zhong guo", Freq: 500}},
			{{Word: "中国", Pinyin: "zhongguo", Freq: 0}},
		})
		if len(merged) != 1 || merged[0].Freq != 500 {
			t.Fatalf("later zero must not overwrite positive freq: %+v", merged)
		}
	})
}

// TestMergeBaseAllZeroDeterministicOrder checks that multiple all-zero entries
// keep a stable order across repeated runs (no Go map iteration randomness),
// and that the write phase filters Freq<1 while meta counts stay consistent.
func TestMergeBaseAllZeroDeterministicOrder(t *testing.T) {
	input := [][]RawEntry{{
		{Word: "甲词", Pinyin: "jia", Freq: 0},
		{Word: "乙词", Pinyin: "yi", Freq: 0},
		{Word: "丙词", Pinyin: "bing", Freq: 0},
		{Word: "丁词", Pinyin: "ding", Freq: 0},
	}}
	var first string
	for i := 0; i < 20; i++ {
		merged := MergeBase(input)
		var b strings.Builder
		for _, e := range merged {
			fmt.Fprintf(&b, "%s|%s|%d\n", e.Word, e.Pinyin, e.Freq)
		}
		if i == 0 {
			first = b.String()
		} else if b.String() != first {
			t.Fatalf("run %d order differs:\n%s\nwant:\n%s", i, b.String(), first)
		}
	}
	// Write phase: all-zero rows are filtered from msp_full.txt. Test the
	// writer directly (RunMerge would apply B1 constant-source downgrade first).
	outDir := t.TempDir()
	usable, err := writeFullTextAtomic(filepath.Join(outDir, "msp_full.txt"), MergeBase(input))
	if err != nil {
		t.Fatal(err)
	}
	if usable != 0 {
		t.Fatalf("usable=%d, want 0 (all Freq<1)", usable)
	}
	raw, _ := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
	if strings.Contains(string(raw), "词") {
		t.Fatalf("zero-freq row leaked into output: %s", raw)
	}
}
