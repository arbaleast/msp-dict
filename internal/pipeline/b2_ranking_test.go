package pipeline

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

// writeB2Cache 铺设一份最小但结构完整的 .cache/：
// 参考源与 rime-frost_base 有 1 个共有读音（比值 25x），rime-frost_others 与参考源零交集。
func writeB2Cache(t *testing.T, cacheDir string) {
	t.Helper()
	for _, name := range MergeBaseFiles {
		if OptionalMergeFiles[name] {
			continue
		}
		content := "共有词\tyi\t100\n"
		switch name {
		case ReferenceSourceFile:
			content = "共有词\tgong you ci\t1000\n仅参考词\tjin can kao ci\t300\n"
		case "rime-frost_base.txt":
			content = "共有词\tgong you ci\t40\n共有词\tgong you\t10\n仅霜词\tjin shuang ci\t20\n低频词\tdi pin ci\t1\n零频词\tling pin ci\t0\n"
		case "rime-frost_others.txt":
			content = "独有词\tdu you ci\t7\n"
		case "rime-ice_tencent.txt":
			content = "腾讯词\tteng xun ci\t100\n"
		}
		if err := os.WriteFile(filepath.Join(cacheDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func runB2Merge(t *testing.T, dir, mode string) (string, []byte) {
	t.Helper()
	cacheDir := filepath.Join(dir, ".cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeB2Cache(t, cacheDir)
	outDir := filepath.Join(dir, "out")
	if _, err := RunMerge(MergeOptions{
		CacheDir:   cacheDir,
		OutputDir:  outDir,
		NoExtended: true,
		FreqMode:   mode,
	}); err != nil {
		t.Fatalf("RunMerge(mode=%q) failed: %v", mode, err)
	}
	full, err := os.ReadFile(filepath.Join(outDir, "msp_full.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return outDir, full
}

func readMeta(t *testing.T, outDir string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(outDir, "msp_full.meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	return meta
}

func alignmentSources(t *testing.T, meta map[string]any) map[string]map[string]any {
	t.Helper()
	alt, ok := meta["freq_alignment"].(map[string]any)
	if !ok {
		t.Fatalf("freq_alignment missing or wrong type: %T", meta["freq_alignment"])
	}
	list, ok := alt["sources"].([]any)
	if !ok {
		t.Fatalf("sources must be an array, got %T", alt["sources"])
	}
	out := make(map[string]map[string]any, len(list))
	for _, item := range list {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("sources element wrong type: %T", item)
		}
		out[row["file"].(string)] = row
	}
	return out
}

// AC-B2-01：默认 b1 与显式 b1 的 msp_full.txt 逐字节一致；meta 无 freq_alignment。
func TestAC_B2_01_DefaultB1Unchanged(t *testing.T) {
	dirA, fullA := runB2Merge(t, t.TempDir(), "")
	dirB, fullB := runB2Merge(t, t.TempDir(), FreqModeB1)

	if string(fullA) != string(fullB) {
		t.Fatal("default mode and explicit b1 must produce identical msp_full.txt")
	}
	for _, dir := range []string{dirA, dirB} {
		meta := readMeta(t, dir)
		if meta["freq_mode"] != FreqModeB1 {
			t.Fatalf("freq_mode = %v, want b1", meta["freq_mode"])
		}
		if _, exists := meta["freq_alignment"]; exists {
			t.Fatalf("b1 mode must omit freq_alignment entirely")
		}
	}
}

// AC-B2-02：非法 --freq-mode 取值必须报错并列出合法值。
func TestAC_B2_02_InvalidFreqMode(t *testing.T) {
	for _, mode := range []string{"b3", "B2", " b2", "b0", "2"} {
		if _, err := NormalizeFreqMode(mode); err == nil {
			t.Fatalf("NormalizeFreqMode(%q) should fail", mode)
		} else if !strings.Contains(err.Error(), "b1, b2") {
			t.Fatalf("error should list valid values, got: %v", err)
		}
	}
	if got, err := NormalizeFreqMode(""); err != nil || got != FreqModeB1 {
		t.Fatalf("empty mode = %q, %v; want b1", got, err)
	}
}

// AC-B2-03：奇数锚点的中位数取正中间值；锚点为词级口径
// （同源同词多音只算 1 个锚点，频次取该源内最大值）。
func TestAC_B2_03_MedianOddAndWordLevelAnchors(t *testing.T) {
	cases := []struct {
		in   []int64
		want int64
	}{
		{[]int64{5}, 5},
		{[]int64{1, 3, 100}, 3},
		{[]int64{1, 2, 3, 4, 1000}, 3},
	}
	for _, tc := range cases {
		if got := medianInt64(tc.in); got != tc.want {
			t.Fatalf("medianInt64(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}

	// 夹具里「共有词」在 rime-frost_base 有 gong you ci=40 与 gong you=10 两个读音。
	// 词级取大 → 40，比值 1000/40=25x；若按 (word,code) 对级会得到 2 个锚点。
	dir, _ := runB2Merge(t, t.TempDir(), FreqModeB2)
	row := alignmentSources(t, readMeta(t, dir))["rime-frost_base.txt"]
	if row["anchor_count"].(float64) != 1 {
		t.Fatalf("word-level anchors = %v, want 1（同词多音只算一个锚点）", row["anchor_count"])
	}
	if row["raw_k"].(float64) != 250000 {
		t.Fatalf("raw_k = %v, want 250000（词级频次 40 而非读音级 10）", row["raw_k"])
	}
}

// AC-B2-04：偶数锚点取中间两值的整数平均，向下取整（锚点仍按词级计）。
func TestAC_B2_04_MedianEvenFloors(t *testing.T) {
	if got := medianInt64([]int64{1, 2}); got != 1 {
		t.Fatalf("median([1 2]) = %d, want 1 (floor of 1.5)", got)
	}
	if got := medianInt64([]int64{3, 4}); got != 3 {
		t.Fatalf("median([3 4]) = %d, want 3 (floor of 3.5)", got)
	}
	if got := medianInt64([]int64{1, 10, 20, 30}); got != 15 {
		t.Fatalf("median([1 10 20 30]) = %d, want 15", got)
	}
}

// AC-B2-05：经验贝叶斯收缩——小样本显著靠近先验，大样本收敛到 k_S。
func TestAC_B2_05_Shrinkage(t *testing.T) {
	raw := int64(20000) // 2.0 倍
	// n=1、m=50 → 权重 1/51，结果几乎等于先验：10000 + (20000-10000)/51 ≈ 10196
	if got := shrinkScale(raw, 1); got != 10196 {
		t.Fatalf("shrink(raw=20000, n=1) = %d, want 10196", got)
	}
	small := shrinkScale(raw, 10)
	if small <= 10000 || small >= raw {
		t.Fatalf("n=10 should sit strictly between prior and raw, got %d", small)
	}
	large := shrinkScale(raw, 10000)
	if large > raw || raw-large > 100 {
		t.Fatalf("n=10000 should be within 100 of raw (%d), got %d", raw, large)
	}
	if got := shrinkScale(raw, 0); got != PriorK {
		t.Fatalf("n=0 should use prior %d, got %d", PriorK, got)
	}
}

// AC-B2-06：极端比值被钳位到 k_max / k_min，并标记 clamped。
func TestAC_B2_06_ClampBoundaries(t *testing.T) {
	inner := shrinkScale(int64(10_000_000), 1000)
	if inner <= KMax {
		t.Fatalf("test fixture should exceed KMax, got %d", inner)
	}
	if got := clampScale(inner); got != KMax {
		t.Fatalf("clampScale(%d) = %d, want KMax=%d", inner, got, KMax)
	}
	if got := clampScale(1); got != KMin {
		t.Fatalf("clampScale(1) = %d, want KMin=%d", got, KMin)
	}
	if got := clampScale(ScaleUnit); got != ScaleUnit {
		t.Fatalf("clampScale(1.0) should be unchanged")
	}
}

// AC-B2-07：同一输入两次运行产物哈希一致（定点整数、无浮点漂移）。
func TestAC_B2_07_Determinism(t *testing.T) {
	_, first := runB2Merge(t, t.TempDir(), FreqModeB2)
	_, second := runB2Merge(t, t.TempDir(), FreqModeB2)
	if string(first) != string(second) {
		t.Fatal("b2 must be deterministic across runs")
	}
}

// AC-B2-08：与参考源零交集的源走先验（k0=1.0），不缩放、不报错。
func TestAC_B2_08_ZeroAnchorsUsesPrior(t *testing.T) {
	dir, full := runB2Merge(t, t.TempDir(), FreqModeB2)
	row := alignmentSources(t, readMeta(t, dir))["rime-frost_others.txt"]
	if row["anchor_count"].(float64) != 0 {
		t.Fatalf("anchor_count = %v, want 0", row["anchor_count"])
	}
	if row["prior_used"] != true || row["applied"] != false {
		t.Fatalf("zero-anchor source must use prior without applying: %+v", row)
	}
	if row["final_k"].(float64) != float64(PriorK) {
		t.Fatalf("final_k = %v, want %d", row["final_k"], PriorK)
	}
	if !strings.Contains(string(full), "独有词\tdu you ci\t7\tbase") {
		t.Fatalf("unscaled source freq must stay 7:\n%s", full)
	}
}

// AC-B2-09：B1 三常量源豁免对齐，频次仍为 1。
func TestAC_B2_09_ConstantSourcesExempt(t *testing.T) {
	dir, full := runB2Merge(t, t.TempDir(), FreqModeB2)
	sources := alignmentSources(t, readMeta(t, dir))
	for _, name := range []string{"rime-ice_tencent.txt", "rime-ice_ext.txt", "rime-frost_luna_pinyin.txt"} {
		row, ok := sources[name]
		if !ok {
			t.Fatalf("missing audit row for %s", name)
		}
		if row["role"] != "exempt" {
			t.Fatalf("%s role = %v, want exempt", name, row["role"])
		}
	}
	if !strings.Contains(string(full), "腾讯词\tteng xun ci\t1\tbase") {
		t.Fatalf("exempt source freq must stay 1:\n%s", full)
	}
}

// AC-B2-10：参考源缺失时硬失败（不静默降级为 b1）。
func TestAC_B2_10_MissingReferenceFails(t *testing.T) {
	_, err := alignBaseFrequencies([][]RawEntry{{{Word: "甲", Pinyin: "jia", Freq: 1}}}, []string{"rime-frost_base.txt"})
	if err == nil || !strings.Contains(err.Error(), "参考源") {
		t.Fatalf("expected reference-source error, got %v", err)
	}
	// 端到端：缺 rime-ice_base.txt 时合并必须失败
	cacheDir := t.TempDir()
	writeB2Cache(t, cacheDir)
	if err := os.Remove(filepath.Join(cacheDir, ReferenceSourceFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := RunMerge(MergeOptions{CacheDir: cacheDir, OutputDir: t.TempDir(), FreqMode: FreqModeB2}); err == nil {
		t.Fatal("RunMerge must fail when the reference source is missing")
	}
}

// AC-B2-11：零频保持 0（后续丢弃），低频缩放后保底 1。
func TestAC_B2_11_ZeroAndFloor(t *testing.T) {
	if got := applyScale(0, 14706); got != 0 {
		t.Fatalf("applyScale(0) = %d, want 0", got)
	}
	if got := applyScale(1, 14706); got < 1 {
		t.Fatalf("applyScale(1) = %d, must stay >= 1", got)
	}
	_, full := runB2Merge(t, t.TempDir(), FreqModeB2)
	if strings.Contains(string(full), "零频词") {
		t.Fatal("zero-frequency rows must not be written to msp_full.txt")
	}
	if !strings.Contains(string(full), "低频词\tdi pin ci\t1\tbase") {
		t.Fatalf("freq=1 row must survive with >= 1:\n%s", full)
	}
}

// AC-B2-12：放大溢出钳位到 MaxAlignedFreq，不回绕为负数。
func TestAC_B2_12_OverflowGuard(t *testing.T) {
	if got := applyScale(math.MaxInt32, KMax); got != MaxAlignedFreq {
		t.Fatalf("applyScale(maxint32, KMax) = %d, want %d", got, MaxAlignedFreq)
	}
	if got := applyScale(2, KMax); got <= 0 {
		t.Fatalf("overflow must never produce a non-positive freq, got %d", got)
	}
}

// AC-B2-13：meta 审计字段（b2 全字段、b1 无该键、sources 恒为数组）。
func TestAC_B2_13_MetaAuditFields(t *testing.T) {
	dir, _ := runB2Merge(t, t.TempDir(), FreqModeB2)
	meta := readMeta(t, dir)

	alt, ok := meta["freq_alignment"].(map[string]any)
	if !ok {
		t.Fatalf("freq_alignment missing in b2 meta")
	}
	for _, key := range []string{"reference_source", "scale_unit", "smoothing_m", "prior_k", "k_min", "k_max", "sources"} {
		if _, exists := alt[key]; !exists {
			t.Fatalf("freq_alignment missing key %q", key)
		}
	}
	if alt["reference_source"] != ReferenceSourceFile {
		t.Fatalf("reference_source = %v", alt["reference_source"])
	}
	if alt["scale_unit"].(float64) != float64(ScaleUnit) || alt["smoothing_m"].(float64) != float64(ShrinkM) {
		t.Fatalf("scale_unit/smoothing_m mismatch: %v / %v", alt["scale_unit"], alt["smoothing_m"])
	}

	ref := alignmentSources(t, meta)[ReferenceSourceFile]
	if ref["role"] != "reference" || ref["applied"] != false {
		t.Fatalf("reference row = %+v", ref)
	}
	frost := alignmentSources(t, meta)["rime-frost_base.txt"]
	if frost["role"] != "aligned" || frost["anchor_count"].(float64) != 1 {
		t.Fatalf("rime-frost_base row = %+v", frost)
	}
	// 1 个锚点 + 比值 25x → 收缩到 14706（见 AC-B2-05 的公式）
	if frost["raw_k"].(float64) != 250000 || frost["final_k"].(float64) != 14706 {
		t.Fatalf("raw_k/final_k = %v / %v, want 250000 / 14706", frost["raw_k"], frost["final_k"])
	}
	if _, exists := alignmentSources(t, meta)["rime-ice_tencent.txt"]["raw_k"]; exists {
		t.Fatal("exempt source must omit raw_k")
	}
}

// AC-B2-14：b2 产物仍是 4 列 TSV，来源列取值集合不变。
func TestAC_B2_14_LineFormatCompatible(t *testing.T) {
	_, full := runB2Merge(t, t.TempDir(), FreqModeB2)
	allowed := map[string]bool{"base": true, "moegirl": true, "wiki": true, "sogou": true}
	lines := 0
	for _, line := range strings.Split(strings.TrimRight(string(full), "\n"), "\n") {
		if line == "" {
			continue
		}
		lines++
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			t.Fatalf("line %q has %d fields, want 4", line, len(fields))
		}
		if !allowed[fields[3]] {
			t.Fatalf("unexpected source %q", fields[3])
		}
	}
	if lines == 0 {
		t.Fatal("empty msp_full.txt")
	}
}

// AC-B2-15：B1 与 B2 产物做 diff——读音零变更、两档均通过 validate。
func TestAC_B2_15_RegressionStructural(t *testing.T) {
	dirB1, fullB1 := runB2Merge(t, t.TempDir(), FreqModeB1)
	dirB2, fullB2 := runB2Merge(t, t.TempDir(), FreqModeB2)

	buildDat := func(dir string, content []byte) string {
		src := filepath.Join(dir, "input.txt")
		if err := os.WriteFile(src, content, 0o644); err != nil {
			t.Fatal(err)
		}
		limit := 200000
		b, err := mschxudp.NewBuilder(1700000000, mschxudp.RankModeFrequency)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.AddFromTextFile(src, mschxudp.TextFilterOptions{Limit: &limit}); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "msp_lite.dat")
		if err := b.Save(out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	oldDat := buildDat(dirB1, fullB1)
	newDat := buildDat(dirB2, fullB2)

	for _, p := range []string{oldDat, newDat} {
		if code := mschxudp.NewDatValidator(0).Validate(p).ExitCode(); code != 0 {
			t.Fatalf("validate(%s) exit = %d, want 0", p, code)
		}
	}

	rep, err := mschxudp.DiffFiles(oldDat, newDat, mschxudp.DefaultDiffOptions())
	if err != nil {
		t.Fatal(err)
	}
	if rep.ReadingChanges.TotalWords != 0 {
		t.Fatalf("B2 must not change readings, got %d", rep.ReadingChanges.TotalWords)
	}
	// 结构门禁：两档词条数一致（缩放只改变排序信号，不改变写盘条数）
	if rep.Summary.Added != 0 || rep.Summary.Removed != 0 {
		t.Fatalf("B2 must not change entry sets in this fixture: added=%d removed=%d",
			rep.Summary.Added, rep.Summary.Removed)
	}
}
