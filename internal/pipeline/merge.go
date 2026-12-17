package pipeline

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arbaleast/msp-dict/internal/crawler"
	"github.com/arbaleast/msp-dict/internal/format"
)

const (
	ExtMinUnits          = 2
	ExtMaxUnits          = 6
	BasicCJKMin          = 0x4E00
	BasicCJKMax          = 0x9FFF
	ConstantFreqFallback = 1
	WritableMinFreq      = 1
	BigramLambda         = 0.7
	InvalidScore         = -1000.0
	PySaturationPenalty  = 1.2
)

// B2 跨源词频对齐常量（契约见 docs/content/docs/dev/b2-ranking.md §3）。
const (
	// ScaleUnit 是定点精度：10000 表示 1.0 倍。
	ScaleUnit int64 = 10000
	// ShrinkM 是经验贝叶斯收缩的平滑强度：锚点数 n >> ShrinkM 时信任 k_S。
	ShrinkM = 50
	// PriorK 是保守先验（1.0 倍 = 不缩放），用于 n == 0 的源。
	PriorK int64 = ScaleUnit
	// KMin / KMax 是 final_k 的钳位区间 [0.125, 128]。
	KMin int64 = ScaleUnit / 8
	KMax int64 = ScaleUnit * 128
	// MaxAlignedFreq 防止放大后溢出 int，超出时钳位而不是回绕。
	MaxAlignedFreq = math.MaxInt32
	// ReferenceSourceFile 是固定的参考源（scale = 1.0）。
	ReferenceSourceFile = "rime-ice_base.txt"

	// FreqModeB1 是默认模式：保持 B1 存量行为。
	FreqModeB1 = "b1"
	// FreqModeB2 开启中位数锚点对齐。
	FreqModeB2 = "b2"
	// FreqModeRRF 开启倒数排名融合（实验通道，契约见 dev/b2-ranking.md §6）。
	FreqModeRRF = "rrf"
	// DefaultMergeChangelogPath 是 merge 的默认统计输出路径，避免覆盖仓库根 CHANGELOG.md。
	DefaultMergeChangelogPath = ".tmp/merge_changelog.md"

	// RRF 融合常量（dev/b2-ranking.md §6）：基准源锚定 1.0，扩展源 < 1.0。
	rrfK                = 60.0
	rrfBaseWeight       = 1.0
	rrfExtMoegirlWeight = 0.25
	rrfExtWikiWeight    = 0.25
	rrfExtScelWeight    = 0.25
)

// NormalizeFreqMode 校验并归一化 --freq-mode 取值；空串等同 b1。
func NormalizeFreqMode(mode string) (string, error) {
	switch mode {
	case "", FreqModeB1:
		return FreqModeB1, nil
	case FreqModeB2:
		return FreqModeB2, nil
	case FreqModeRRF:
		return FreqModeRRF, nil
	default:
		return "", fmt.Errorf("未知的 freq-mode: %q（可选: b1, b2, rrf）", mode)
	}
}

// IsConstantFreqSource reports whether upstream frequencies are all constant for name.
func IsConstantFreqSource(name string) bool { return constantFreqSources[name] }

var constantFreqSources = map[string]bool{
	"rime-ice_tencent.txt":       true,
	"rime-ice_ext.txt":           true,
	"rime-frost_luna_pinyin.txt": true,
}

// IsOptionalMergeFile reports whether name may be missing upstream.
func IsOptionalMergeFile(name string) bool { return optionalMergeFiles[name] }

var optionalMergeFiles = map[string]bool{
	"rime-frost_composite.txt": true,
}

// MergeBaseFiles returns a copy of the base source files in canonical order.
func MergeBaseFiles() []string { return append([]string(nil), mergeBaseFiles...) }

var mergeBaseFiles = []string{
	"rime-ice_base.txt", "rime-ice_ext.txt", "rime-ice_tencent.txt",
	"rime-ice_8105.txt", "rime-ice_others.txt",
	"rime-frost_base.txt", "rime-frost_ext.txt",
	"rime-frost_8105.txt", "rime-frost_others.txt",
	"rime-frost_food.txt", "rime-frost_idiom.txt", "rime-frost_history.txt",
	"rime-frost_medication.txt", "rime-frost_computer.txt",
	"rime-frost_sport.txt", "rime-frost_geography.txt",
	"rime-frost_exthot.txt", "rime-frost_game.txt", "rime-frost_music.txt",
	"rime-frost_media.txt", "rime-frost_animal.txt", "rime-frost_chess.txt",
	"rime-frost_chess2.txt", "rime-frost_composite.txt",
	"rime-frost_industry_product.txt", "rime-frost_inputmethod.txt",
	"rime-frost_literature.txt", "rime-frost_name.txt", "rime-frost_name2.txt",
	"rime-frost_place.txt", "rime-frost_shulihua.txt",
	"rime-frost_luna_pinyin.txt",
}

// ExtendedFileSpec describes an extended dictionary file.
type ExtendedFileSpec struct {
	Filename string
	Source   string
	Label    string
}

// MergeExtendedFiles returns a copy of extended YAML dictionaries.
func MergeExtendedFiles() []ExtendedFileSpec {
	return append([]ExtendedFileSpec(nil), mergeExtendedFiles...)
}

var mergeExtendedFiles = []ExtendedFileSpec{
	{"ext-moegirl.dict.yaml", "moegirl", "萌娘百科"},
	{"ext-zhwiki.dict.yaml", "wiki", "中文维基百科"},
}

var cjkOnlyRe = regexp.MustCompile(`^[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{f900}-\x{faff}]+$`)

// RawEntry represents a parsed entry before or after merge.
type RawEntry struct {
	Word   string
	Pinyin string
	Freq   int
	Source string
}

// ParseRimeContent parses Rime dict text into (word, pinyin, freq) entries.
func ParseRimeContent(content string) ([]RawEntry, error) {
	return ParseRimeFromReader(strings.NewReader(content))
}

// ParseRimeFromReader parses Rime dict text without buffering the whole file.
func ParseRimeFromReader(r io.Reader) ([]RawEntry, error) {
	scanner := bufio.NewScanner(stripBOM(r))
	var entries []RawEntry
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "---") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) >= 3 {
			word := strings.TrimSpace(parts[0])
			py := strings.TrimSpace(parts[1])
			freq, err := strconv.Atoi(strings.TrimSpace(parts[len(parts)-1]))
			if err != nil || freq < 0 || word == "" || !utf8.ValidString(word) {
				continue
			}
			entries = append(entries, RawEntry{Word: word, Pinyin: py, Freq: freq})
		} else if len(parts) == 2 {
			word := strings.TrimSpace(parts[0])
			second := strings.TrimSpace(parts[1])
			if second != "" && !hasDigit(second) {
				if word != "" && utf8.ValidString(word) {
					r, _ := utf8.DecodeRuneInString(word)
					if r >= 0x4E00 {
						entries = append(entries, RawEntry{Word: word, Pinyin: second, Freq: 1})
					}
				}
			} else {
				freq, err := strconv.Atoi(second)
				if err != nil || freq < 0 || word == "" || !utf8.ValidString(word) {
					continue
				}
				entries = append(entries, RawEntry{Word: word, Pinyin: "", Freq: freq})
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("解析 Rime 词源失败（单行可能超过 4 MiB 上限）: %w", err)
	}
	return entries, nil
}

func hasDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

// FlattenConstantFreq downgrades constant-frequency sources to ConstantFreqFallback (1).
func FlattenConstantFreq(filename string, entries []RawEntry) []RawEntry {
	if !IsConstantFreqSource(filename) {
		return entries
	}
	out := make([]RawEntry, len(entries))
	for i, e := range entries {
		e.Freq = ConstantFreqFallback
		out[i] = e
	}
	return out
}

// ParseExtendedDict parses fcitx5/rime exported extended YAML dictionaries.
func ParseExtendedDict(content string) ([]RawEntry, error) {
	return ParseExtendedDictFromReader(strings.NewReader(content))
}

// ParseExtendedDictFromReader parses extended YAML dictionaries without buffering the whole file.
func ParseExtendedDictFromReader(r io.Reader) ([]RawEntry, error) {
	scanner := bufio.NewScanner(stripBOM(r))
	var entries []RawEntry
	inBody := false
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !inBody {
			if strings.TrimSpace(line) == "..." {
				inBody = true
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		word := strings.TrimSpace(parts[0])
		py := strings.TrimSpace(parts[1])
		if word != "" && py != "" {
			entries = append(entries, RawEntry{Word: word, Pinyin: py, Freq: 1})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("解析扩展词典失败（单行可能超过 4 MiB 上限）: %w", err)
	}
	return entries, nil
}

// stripBOM removes a UTF-8 BOM only at the very start of the stream.
func stripBOM(r io.Reader) io.Reader {
	br := bufio.NewReader(r)
	if prefix, _ := br.Peek(3); bytes.HasPrefix(prefix, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = br.Discard(3)
	}
	return br
}

// CleanExtended filters extended entries to pure CJK, 2..6 UTF-16 units, valid normalized pinyin.
func CleanExtended(word, pinyin string) (string, bool) {
	word = strings.TrimSpace(word)
	if word == "" || !utf8.ValidString(word) || !cjkOnlyRe.MatchString(word) {
		return "", false
	}
	units := format.UTF16Units(word)
	if units < ExtMinUnits || units > ExtMaxUnits {
		return "", false
	}
	code := format.NormalizePinyin(pinyin)
	if !format.IsValidPinyin(code) {
		return "", false
	}
	return code, true
}

// MergeBase merges multiple base entry slices, preserving distinct normalized readings
// per word and aggregating the maximum frequency per word.
func MergeBase(entriesList [][]RawEntry) []RawEntry {
	type pyEntry struct {
		original string
		freq     int
	}
	wordFreq := make(map[string]int)
	var wordOrder []string
	wordPinyins := make(map[string]map[string]pyEntry)
	wordPyOrder := make(map[string][]string)

	for _, entries := range entriesList {
		for _, e := range entries {
			if old, exists := wordFreq[e.Word]; !exists {
				wordFreq[e.Word] = e.Freq
				wordOrder = append(wordOrder, e.Word)
			} else if e.Freq > old {
				wordFreq[e.Word] = e.Freq
			}
			if e.Pinyin != "" {
				key := format.NormalizePinyin(e.Pinyin)
				if key == "" {
					continue
				}
				bucket, ok := wordPinyins[e.Word]
				if !ok {
					bucket = make(map[string]pyEntry)
					wordPinyins[e.Word] = bucket
				}
				if oldPy, exists := bucket[key]; !exists {
					bucket[key] = pyEntry{original: e.Pinyin, freq: e.Freq}
					wordPyOrder[e.Word] = append(wordPyOrder[e.Word], key)
				} else if e.Freq > oldPy.freq {
					bucket[key] = pyEntry{original: e.Pinyin, freq: e.Freq}
				}
			}
		}
	}

	var rows []RawEntry
	for _, word := range wordOrder {
		freq := wordFreq[word]
		keys := wordPyOrder[word]
		if len(keys) == 0 {
			rows = append(rows, RawEntry{Word: word, Pinyin: "", Freq: freq, Source: "base"})
		} else {
			bucket := wordPinyins[word]
			for _, k := range keys {
				rows = append(rows, RawEntry{Word: word, Pinyin: bucket[k].original, Freq: freq, Source: "base"})
			}
		}
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].Freq > rows[j].Freq
	})
	return rows
}

// BuildCharWeight computes log1p-weighted character frequencies from base entries.
func BuildCharWeight(entriesList [][]RawEntry) map[rune]float64 {
	w := make(map[rune]float64)
	for _, entries := range entriesList {
		for _, e := range entries {
			if e.Freq <= 0 {
				continue
			}
			gain := math.Log1p(float64(e.Freq))
			for _, ch := range e.Word {
				if ch >= BasicCJKMin && ch <= BasicCJKMax {
					w[ch] += gain
				}
			}
		}
	}
	return w
}

// BigramModel scores extended words using character unigram + bigram statistics from base entries.
type BigramModel struct {
	Total       int64
	CharCount   map[rune]int64
	BigramCount map[uint32]int64
}

// NewBigramModel creates an empty BigramModel.
func NewBigramModel() *BigramModel {
	return &BigramModel{
		CharCount:   make(map[rune]int64),
		BigramCount: make(map[uint32]int64),
	}
}

func bigramKey(a, b rune) uint32 {
	return (uint32(a) << 16) | uint32(b)
}

// AddWord records a word's characters and adjacent bigrams.
func (m *BigramModel) AddWord(word string) {
	runes := []rune(word)
	for _, r := range runes {
		if r < BasicCJKMin || r > BasicCJKMax {
			return
		}
	}
	for i, r := range runes {
		m.CharCount[r]++
		m.Total++
		if i > 0 {
			m.BigramCount[bigramKey(runes[i-1], r)]++
		}
	}
}

// Score returns the interpolated log-probability score for word.
func (m *BigramModel) Score(word string) float64 {
	if m.Total == 0 {
		return 0
	}
	runes := []rune(word)
	if len(runes) == 0 {
		return InvalidScore
	}
	totalF := float64(m.Total)
	var sum float64
	for i, r := range runes {
		if r < BasicCJKMin || r > BasicCJKMax {
			return InvalidScore
		}
		uni := float64(m.CharCount[r]) / totalF
		if i == 0 {
			if uni <= 0 {
				return InvalidScore
			}
			sum += math.Log(uni)
			continue
		}
		prev := runes[i-1]
		prevCnt := m.CharCount[prev]
		bi := 0.0
		if prevCnt > 0 {
			bi = float64(m.BigramCount[bigramKey(prev, r)]) / float64(prevCnt)
		}
		p := BigramLambda*uni + (1-BigramLambda)*bi
		if p <= 0 {
			return InvalidScore
		}
		sum += math.Log(p)
	}
	score := sum / float64(len(runes))
	switch len(runes) {
	case 2, 3:
		score += 0.2
	case 4:
		score += 0.05
	default:
		if len(runes) >= 5 {
			score -= 0.15 * float64(len(runes)-4)
		}
	}
	return score
}

// BuildBaseReadings collects authoritative readings from writable base entries (A-safe).
func BuildBaseReadings(baseMerged []RawEntry) map[string]map[string]struct{} {
	readings := make(map[string]map[string]struct{})
	for _, e := range baseMerged {
		if e.Pinyin == "" || e.Freq < WritableMinFreq {
			continue
		}
		code := format.NormalizePinyin(e.Pinyin)
		if code == "" {
			continue
		}
		set, ok := readings[e.Word]
		if !ok {
			set = make(map[string]struct{}, 1)
			readings[e.Word] = set
		}
		set[code] = struct{}{}
	}
	return readings
}

// ConflictsWithBaseReading reports whether an extended reading conflicts with known base readings.
func ConflictsWithBaseReading(word, code string, baseReadings map[string]map[string]struct{}) bool {
	if len(baseReadings) == 0 {
		return false
	}
	known, ok := baseReadings[word]
	if !ok || len(known) == 0 {
		return false
	}
	_, allowed := known[code]
	return !allowed
}

// MergeExtended merges extended entries into baseMerged using A-safe reading authority and quality scoring.
type extendedMergeOptions struct {
	baseMerged   []RawEntry
	extEntries   []RawEntry
	charWeight   map[rune]float64
	bigram       *BigramModel
	baseReadings map[string]map[string]struct{}
	stats        map[string]int
}

func MergeExtended(opts extendedMergeOptions) []RawEntry {
	baseMerged, extEntries := opts.baseMerged, opts.extEntries
	charWeight, bigram := opts.charWeight, opts.bigram
	baseReadings, stats := opts.baseReadings, opts.stats
	type pairKey struct {
		word string
		code string
	}
	existing := make(map[pairKey]struct{}, len(baseMerged))
	pinyinCount := make(map[string]int)
	for _, item := range baseMerged {
		code := format.NormalizePinyin(item.Pinyin)
		if code == "" {
			continue
		}
		pinyinCount[code]++
		// A-safe 只承认可落盘基础行（与 BuildBaseReadings 同口径）。
		if item.Freq >= WritableMinFreq {
			existing[pairKey{word: item.Word, code: code}] = struct{}{}
		}
	}

	extMap := make(map[pairKey]RawEntry)
	droppedBad := 0
	for _, e := range extEntries {
		code := format.NormalizePinyin(e.Pinyin)
		if code == "" {
			continue
		}
		pk := pairKey{word: e.Word, code: code}
		if _, exists := existing[pk]; exists {
			continue
		}
		if _, exists := extMap[pk]; exists {
			continue
		}
		if ConflictsWithBaseReading(e.Word, code, baseReadings) {
			droppedBad++
			continue
		}
		extMap[pk] = e
	}
	if stats != nil {
		stats["dropped_ext_bad_reading"] += droppedBad
	}

	type scoredEntry struct {
		primary   float64
		secondary float64
		wordLen   int
		entry     RawEntry
	}
	scored := make([]scoredEntry, 0, len(extMap))
	for pk, e := range extMap {
		primary, secondary := extendedScore(e.Word, charWeight, bigram)
		if primary > InvalidScore/2 {
			sat := math.Log(1 + float64(pinyinCount[pk.code]))
			primary -= PySaturationPenalty * sat
		}
		scored = append(scored, scoredEntry{
			primary:   primary,
			secondary: secondary,
			wordLen:   utf8.RuneCountInString(e.Word),
			entry:     e,
		})
	}

	sort.Slice(scored, func(i, j int) bool {
		a, b := scored[i], scored[j]
		if a.primary != b.primary {
			return a.primary > b.primary
		}
		if a.secondary != b.secondary {
			return a.secondary > b.secondary
		}
		if a.wordLen != b.wordLen {
			return a.wordLen < b.wordLen
		}
		if a.entry.Word != b.entry.Word {
			return a.entry.Word < b.entry.Word
		}
		return a.entry.Pinyin < b.entry.Pinyin
	})

	out := make([]RawEntry, 0, len(baseMerged)+len(scored))
	out = append(out, baseMerged...)
	for _, s := range scored {
		out = append(out, s.entry)
	}
	return out
}

func extendedScore(word string, charWeight map[rune]float64, bigram *BigramModel) (float64, float64) {
	runes := []rune(word)
	if len(runes) == 0 {
		return InvalidScore, 0
	}
	var sumW float64
	for _, r := range runes {
		if r < BasicCJKMin || r > BasicCJKMax {
			return InvalidScore, 0
		}
		sumW += charWeight[r]
	}
	secondary := sumW / float64(len(runes))
	if bigram != nil && bigram.Total > 0 {
		return bigram.Score(word), secondary
	}
	return secondary, secondary
}

// ------------------------------------------------------------------
// B2：跨源词频对齐（中位数锚点 + 经验贝叶斯收缩 + 定点整数化）
// ------------------------------------------------------------------

// FreqAlignmentSource 是 msp_full.meta.json 中 freq_alignment.sources 的一行。
type FreqAlignmentSource struct {
	File        string `json:"file"`
	Role        string `json:"role"` // reference | aligned | exempt
	AnchorCount int    `json:"anchor_count"`
	RawK        int64  `json:"raw_k,omitempty"`
	FinalK      int64  `json:"final_k,omitempty"`
	Applied     bool   `json:"applied"`
	Clamped     bool   `json:"clamped"`
	PriorUsed   bool   `json:"prior_used"`
}

// FreqAlignment 是 B2 审计信息，仅 freq_mode == "b2" 时写入 meta。
type FreqAlignment struct {
	ReferenceSource string                `json:"reference_source"`
	ScaleUnit       int64                 `json:"scale_unit"`
	SmoothingM      int                   `json:"smoothing_m"`
	PriorK          int64                 `json:"prior_k"`
	KMin            int64                 `json:"k_min"`
	KMax            int64                 `json:"k_max"`
	Sources         []FreqAlignmentSource `json:"sources"`
}

// medianInt64 返回已排序切片的中位数；偶数个取中间两值的整数平均（向下取整）。
func medianInt64(sorted []int64) int64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// shrinkScale 用经验贝叶斯收缩把 rawK 拉向 PriorK：k = (n*k_S + m*k0) / (n+m)，四舍五入。
func shrinkScale(rawK int64, anchors int) int64 {
	if anchors <= 0 {
		return PriorK
	}
	num := int64(anchors)*rawK + int64(ShrinkM)*PriorK
	den := int64(anchors) + int64(ShrinkM)
	return (num + den/2) / den
}

// clampScale 把 k 钳制到 [KMin, KMax]。
func clampScale(k int64) int64 {
	if k < KMin {
		return KMin
	}
	if k > KMax {
		return KMax
	}
	return k
}

// applyScale 按定点精度缩放单个词频：四舍五入、保底 1、溢出钳位。
func applyScale(freq int, k int64) int {
	if freq <= 0 {
		return freq
	}
	v := (int64(freq)*k + ScaleUnit/2) / ScaleUnit
	if v < 1 {
		v = 1
	}
	if v > MaxAlignedFreq {
		v = MaxAlignedFreq
	}
	return int(v)
}

// collectWordFreqs 把某源的行聚合成 word -> 该源内最大词频（词级口径）。
// 与 MergeBase 的「词级取大」一致：同词多音时只取该源内的最大频次参与比值。
func collectWordFreqs(entries []RawEntry) map[string]int {
	freqs := make(map[string]int, len(entries))
	for _, e := range entries {
		if e.Freq <= 0 || e.Pinyin == "" {
			continue
		}
		if e.Freq > freqs[e.Word] {
			freqs[e.Word] = e.Freq
		}
	}
	return freqs
}

// alignBaseFrequencies 就地缩放各基础源词频，返回审计信息。
// files 与 entriesList 一一对应；参考源缺失或为空时返回错误（硬失败，不降级）。
func alignBaseFrequencies(entriesList [][]RawEntry, files []string) (*FreqAlignment, error) {
	refIdx := -1
	for i, name := range files {
		if name == ReferenceSourceFile {
			refIdx = i
			break
		}
	}
	if refIdx < 0 || len(entriesList[refIdx]) == 0 {
		return nil, fmt.Errorf("B2 需要参考源 %s（缺失或为空）", ReferenceSourceFile)
	}
	refFreqs := collectWordFreqs(entriesList[refIdx])

	records := make([]FreqAlignmentSource, 0, len(files))
	for i, name := range files {
		rec := FreqAlignmentSource{File: name, Role: "aligned"}
		switch {
		case i == refIdx:
			rec.Role = "reference"
		case IsConstantFreqSource(name):
			// B1 已降级为常量 1，再乘系数只会放大常量，仍无排序信息。
			rec.Role = "exempt"
		default:
			ratios := make([]int64, 0, 1024)
			for word, srcFreq := range collectWordFreqs(entriesList[i]) {
				refFreq, ok := refFreqs[word]
				if !ok || refFreq <= 0 {
					continue
				}
				ratios = append(ratios, int64(refFreq)*ScaleUnit/int64(srcFreq))
			}
			rec.AnchorCount = len(ratios)
			if len(ratios) == 0 {
				rec.FinalK = PriorK
				rec.PriorUsed = true
			} else {
				sort.Slice(ratios, func(a, b int) bool { return ratios[a] < ratios[b] })
				rec.RawK = medianInt64(ratios)
				k := shrinkScale(rec.RawK, len(ratios))
				clamped := clampScale(k)
				rec.Clamped = clamped != k
				rec.FinalK = clamped
			}
			if rec.FinalK != ScaleUnit {
				rec.Applied = true
				rows := entriesList[i]
				for j := range rows {
					rows[j].Freq = applyScale(rows[j].Freq, rec.FinalK)
				}
			}
		}
		records = append(records, rec)
	}

	sort.Slice(records, func(a, b int) bool { return records[a].File < records[b].File })
	return &FreqAlignment{
		ReferenceSource: ReferenceSourceFile,
		ScaleUnit:       ScaleUnit,
		SmoothingM:      ShrinkM,
		PriorK:          PriorK,
		KMin:            KMin,
		KMax:            KMax,
		Sources:         records,
	}, nil
}

// ------------------------------------------------------------------
// RRF：倒数排名融合（确定性、无参数词频竞争，契约见 dev/b2-ranking.md §6）
// ------------------------------------------------------------------

type rrfSource struct {
	weight  float64
	entries []RawEntry
	isBase  bool
}

func extendedSourceWeight(source string) float64 {
	switch source {
	case "moegirl":
		return rrfExtMoegirlWeight
	case "wiki":
		return rrfExtWikiWeight
	case "sogou":
		return rrfExtScelWeight
	default:
		return rrfExtMoegirlWeight
	}
}

// extSourceGroup keeps entries from one physical extended source. RRF needs the
// grouping for source weights; b1/b2 flatten it without changing file order.
type extSourceGroup struct {
	source  string
	entries []RawEntry
}

// loadExtendedSources reads, parses and cleans all extended sources. A-safe
// filtering is deliberately left to callers: RRF drops conflicting readings
// before scoring, while b1/b2 let MergeExtended account for the drops.
func loadExtendedSources(opts MergeOptions) ([]extSourceGroup, []string, error) {
	var groups []extSourceGroup
	var usedExt []string

	for _, spec := range mergeExtendedFiles {
		p := filepath.Join(opts.CacheDir, spec.Filename)
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			if opts.StrictExt {
				return nil, nil, fmt.Errorf("缺少扩展源 %s", spec.Filename)
			}
			warnf("Warning: 扩展源 %s 缺失或为空（已跳过）\n", spec.Filename)
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			if opts.StrictExt {
				return nil, nil, fmt.Errorf("缺少扩展源 %s", spec.Filename)
			}
			warnf("Warning: 扩展源 %s 缺失或为空（已跳过）\n", spec.Filename)
			continue
		}
		parsedExt, parseErr := ParseExtendedDictFromReader(f)
		_ = f.Close()
		if parseErr != nil {
			if opts.StrictExt {
				return nil, nil, fmt.Errorf("%s: %w", spec.Filename, parseErr)
			}
			warnf("Warning: 解析扩展源 %s 失败（已跳过）: %v\n", spec.Filename, parseErr)
			continue
		}
		usedExt = append(usedExt, spec.Filename)
		var cleaned []RawEntry
		for _, e := range parsedExt {
			if code, ok := CleanExtended(e.Word, e.Pinyin); ok {
				e.Pinyin = code
				e.Source = spec.Source
				cleaned = append(cleaned, e)
			}
		}
		if len(cleaned) > 0 {
			groups = append(groups, extSourceGroup{
				source:  spec.Source,
				entries: cleaned,
			})
		}
	}

	scelMatches, globErr := filepath.Glob(filepath.Join(opts.CacheDir, "scel", "*.scel"))
	if globErr != nil {
		return nil, nil, fmt.Errorf("扫描 SCEL 目录失败: %w", globErr)
	}
	sort.Strings(scelMatches)
	for _, scelPath := range scelMatches {
		sp := crawler.NewScelParser()
		if _, err := sp.Load(scelPath); err != nil {
			if opts.StrictExt {
				return nil, nil, fmt.Errorf("解析 SCEL %s 失败: %w", filepath.Base(scelPath), err)
			}
			warnf("Warning: 跳过损坏 SCEL %s: %v\n", filepath.Base(scelPath), err)
			continue
		}
		rel, _ := filepath.Rel(opts.CacheDir, scelPath)
		usedExt = append(usedExt, filepath.ToSlash(rel))
		var cleaned []RawEntry
		for _, se := range sp.Entries {
			if code, ok := CleanExtended(se.Word, se.Pinyin); ok {
				cleaned = append(cleaned, RawEntry{
					Word:   se.Word,
					Pinyin: code,
					Freq:   se.Freq,
					Source: "sogou",
				})
			}
		}
		if len(cleaned) > 0 {
			groups = append(groups, extSourceGroup{
				source:  "sogou",
				entries: cleaned,
			})
		}
	}

	return groups, usedExt, nil
}

// mergeRRF computes deterministic Reciprocal Rank Fusion scores across sources
// in fixed order, breaking ties by valid source count, normalized pinyin, and
// UTF-8 word order, then maps each homophone bucket to monotonic positive Freq.
func mergeRRF(sources []rrfSource) []RawEntry {
	type pairKey struct {
		word string
		py   string
	}
	type srcRow struct {
		word   string
		py     string
		freq   int
		source string
	}
	type aggEntry struct {
		word         string
		py           string
		source       string
		score        float64
		validSources int
	}

	aggIdx := make(map[pairKey]int)
	var items []aggEntry

	ensureAgg := func(pk pairKey, srcLabel string, isBase bool) int {
		if idx, ok := aggIdx[pk]; ok {
			if isBase {
				items[idx].source = "base"
			} else if items[idx].source == "" {
				items[idx].source = srcLabel
			}
			return idx
		}
		label := srcLabel
		if isBase {
			label = "base"
		}
		idx := len(items)
		aggIdx[pk] = idx
		items = append(items, aggEntry{
			word:   pk.word,
			py:     pk.py,
			source: label,
		})
		return idx
	}

	for _, src := range sources {
		if len(src.entries) == 0 {
			continue
		}
		perSrc := make(map[pairKey]int, len(src.entries))
		perSrcLabel := make(map[pairKey]string, len(src.entries))
		for _, e := range src.entries {
			py := format.NormalizePinyin(e.Pinyin)
			if py == "" {
				continue
			}
			pk := pairKey{word: e.Word, py: py}
			if e.Freq <= 0 {
				ensureAgg(pk, e.Source, src.isBase)
				continue
			}
			if prev, ok := perSrc[pk]; !ok || e.Freq > prev {
				perSrc[pk] = e.Freq
				perSrcLabel[pk] = e.Source
			}
		}
		if len(perSrc) == 0 {
			continue
		}
		posRows := make([]srcRow, 0, len(perSrc))
		for pk, freq := range perSrc {
			posRows = append(posRows, srcRow{
				word:   pk.word,
				py:     pk.py,
				freq:   freq,
				source: perSrcLabel[pk],
			})
		}
		// Sort by normalized pinyin asc, freq desc; competition rank only depends on freq.
		sort.Slice(posRows, func(i, j int) bool {
			if posRows[i].py != posRows[j].py {
				return posRows[i].py < posRows[j].py
			}
			if posRows[i].freq != posRows[j].freq {
				return posRows[i].freq > posRows[j].freq
			}
			return posRows[i].word < posRows[j].word
		})

		groupStart := 0
		rank := 1
		for i, row := range posRows {
			if i == 0 || row.py != posRows[i-1].py {
				groupStart = i
				rank = 1
			} else if row.freq < posRows[i-1].freq {
				rank = (i - groupStart) + 1
			}
			idx := ensureAgg(pairKey{word: row.word, py: row.py}, row.source, src.isBase)
			items[idx].score += src.weight / (rrfK + float64(rank))
			items[idx].validSources++
		}
	}

	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.validSources != b.validSources {
			return a.validSources > b.validSources
		}
		if a.py != b.py {
			return a.py < b.py
		}
		return a.word < b.word
	})

	bucketRem := make(map[string]int)
	for _, it := range items {
		if it.validSources > 0 {
			bucketRem[it.py]++
		}
	}

	out := make([]RawEntry, len(items))
	for i, it := range items {
		freq := 0
		if it.validSources > 0 {
			freq = bucketRem[it.py]
			bucketRem[it.py]--
		}
		out[i] = RawEntry{
			Word:   it.word,
			Pinyin: it.py,
			Freq:   freq,
			Source: it.source,
		}
	}
	return out
}

// MergeOptions configures RunMerge.
type MergeOptions struct {
	CacheDir      string
	OutputDir     string
	ChangelogPath string
	NoExtended    bool
	StrictExt     bool
	// FreqMode 为 "" 或 "b1" 时保持 B1 行为；"b2" 开启跨源词频对齐；"rrf" 开启倒数排名融合。
	FreqMode string
}

// RunMerge executes the full merge pipeline: base sources + optional extended/SCEL -> msp_full.txt + msp_full.meta.json + .tmp/merge_changelog.md.
func RunMerge(opts MergeOptions) (int, error) {
	freqMode, err := NormalizeFreqMode(opts.FreqMode)
	if err != nil {
		return 0, err
	}
	if opts.CacheDir == "" {
		opts.CacheDir = ".cache"
	}
	if opts.OutputDir == "" {
		opts.OutputDir = ".tmp"
	}
	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return 0, err
	}

	var entriesList [][]RawEntry
	var usedBase []string
	var missingRequired []string

	for _, name := range mergeBaseFiles {
		p := filepath.Join(opts.CacheDir, name)
		info, err := os.Stat(p)
		if err != nil {
			if IsOptionalMergeFile(name) {
				continue
			}
			missingRequired = append(missingRequired, name)
			continue
		}
		if info.Size() == 0 {
			if IsOptionalMergeFile(name) {
				continue
			}
			missingRequired = append(missingRequired, name)
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			if IsOptionalMergeFile(name) {
				continue
			}
			missingRequired = append(missingRequired, name)
			continue
		}
		parsed, parseErr := ParseRimeFromReader(f)
		_ = f.Close()
		if parseErr != nil {
			return 0, fmt.Errorf("%s: %w", name, parseErr)
		}
		parsed = FlattenConstantFreq(name, parsed)
		entriesList = append(entriesList, parsed)
		usedBase = append(usedBase, name)
	}

	if len(missingRequired) > 0 {
		return 0, fmt.Errorf("缺少必需基础源 (%d 个): %s", len(missingRequired), strings.Join(missingRequired, ", "))
	}

	var alignment *FreqAlignment
	var merged []RawEntry
	mergeStats := make(map[string]int)
	var usedExt []string

	if freqMode == FreqModeRRF {
		baseMerged := MergeBase(entriesList)
		baseReadings := BuildBaseReadings(baseMerged)

		var rrfSources []rrfSource
		for _, entries := range entriesList {
			rrfSources = append(rrfSources, rrfSource{
				weight:  rrfBaseWeight,
				entries: entries,
				isBase:  true,
			})
		}

		if !opts.NoExtended {
			extGroups, extUsed, err := loadExtendedSources(opts)
			if err != nil {
				return 0, err
			}
			usedExt = extUsed
			for _, g := range extGroups {
				var cleaned []RawEntry
				for _, e := range g.entries {
					if ConflictsWithBaseReading(e.Word, e.Pinyin, baseReadings) {
						mergeStats["dropped_ext_bad_reading"]++
						continue
					}
					cleaned = append(cleaned, e)
				}
				if len(cleaned) == 0 {
					continue
				}
				rrfSources = append(rrfSources, rrfSource{
					weight:  extendedSourceWeight(g.source),
					entries: cleaned,
					isBase:  false,
				})
			}
		}

		merged = mergeRRF(rrfSources)
	} else {
		if freqMode == FreqModeB2 {
			alignment, err = alignBaseFrequencies(entriesList, usedBase)
			if err != nil {
				return 0, err
			}
		}

		baseMerged := MergeBase(entriesList)
		charWeight := BuildCharWeight(entriesList)
		bigram := NewBigramModel()
		for _, e := range baseMerged {
			if e.Freq >= WritableMinFreq {
				bigram.AddWord(e.Word)
			}
		}

		merged = baseMerged

		if !opts.NoExtended {
			extGroups, extUsed, err := loadExtendedSources(opts)
			if err != nil {
				return 0, err
			}
			usedExt = extUsed
			var extEntries []RawEntry
			for _, g := range extGroups {
				extEntries = append(extEntries, g.entries...)
			}

			if len(extEntries) > 0 {
				baseReadings := BuildBaseReadings(baseMerged)
				merged = MergeExtended(extendedMergeOptions{
					baseMerged: baseMerged, extEntries: extEntries,
					charWeight: charWeight, bigram: bigram,
					baseReadings: baseReadings, stats: mergeStats,
				})
			}
		}
	}

	outPath := filepath.Join(opts.OutputDir, "msp_full.txt")
	usableCount, err := writeFullTextAtomic(outPath, merged)
	if err != nil {
		return 0, err
	}

	if err := writeMergeMetadata(mergeMetadataOptions{
		outputDir: opts.OutputDir, cacheDir: opts.CacheDir,
		baseFiles: usedBase, mergedCount: len(merged), usableCount: usableCount,
		extFiles: usedExt, mergeStats: mergeStats,
		freqMode: freqMode, alignment: alignment,
	}); err != nil {
		return 0, err
	}
	if opts.ChangelogPath != "" {
		if err := writeMergeChangelog(opts.ChangelogPath, len(merged), usableCount); err != nil {
			return 0, err
		}
	}
	return usableCount, nil
}

// writeFullTextAtomic writes msp_full.txt through a same-directory .part file.
func writeFullTextAtomic(outPath string, merged []RawEntry) (int, error) {
	part := outPath + ".part"
	f, err := os.Create(part)
	if err != nil {
		return 0, err
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(part)
	}
	w := bufio.NewWriter(f)
	usableCount := 0
	for _, e := range merged {
		py := format.NormalizePinyin(e.Pinyin)
		if py == "" || e.Freq < WritableMinFreq {
			continue
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", e.Word, py, e.Freq, e.Source); err != nil {
			cleanup()
			return 0, err
		}
		usableCount++
	}
	if err := w.Flush(); err != nil {
		cleanup()
		return 0, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return 0, err
	}
	if err := os.Rename(part, outPath); err != nil {
		_ = os.Remove(part)
		return 0, err
	}
	return usableCount, nil
}

type mergeMetadataOptions struct {
	outputDir   string
	cacheDir    string
	baseFiles   []string
	mergedCount int
	usableCount int
	extFiles    []string
	mergeStats  map[string]int
	freqMode    string
	alignment   *FreqAlignment
}

func writeMergeMetadata(opts mergeMetadataOptions) error {
	outputDir, cacheDir := opts.outputDir, opts.cacheDir
	baseFiles, extFiles := opts.baseFiles, opts.extFiles
	mergedCount, usableCount := opts.mergedCount, opts.usableCount
	mergeStats, freqMode, alignment := opts.mergeStats, opts.freqMode, opts.alignment
	sources := make([]map[string]any, 0)
	addSource := func(name, kind string) error {
		p := filepath.Join(cacheDir, name)
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			return nil
		}
		sha, err := sha256File(p)
		if err != nil {
			return fmt.Errorf("计算 %s 摘要失败: %w", name, err)
		}
		item := map[string]any{
			"file":        name,
			"size_bytes":  info.Size(),
			"sha256":      sha,
			"modified_at": info.ModTime().UTC().Format(time.RFC3339),
		}
		if kind != "" {
			item["kind"] = kind
		}
		sources = append(sources, item)
		return nil
	}
	for _, n := range baseFiles {
		if err := addSource(n, ""); err != nil {
			return err
		}
	}
	for _, n := range extFiles {
		if err := addSource(n, "extended"); err != nil {
			return err
		}
	}

	outPath := filepath.Join(outputDir, "msp_full.txt")
	info, err := os.Stat(outPath)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", outPath, err)
	}
	outSHA, err := sha256File(outPath)
	if err != nil {
		return fmt.Errorf("计算输出摘要失败: %w", err)
	}
	payload := map[string]any{
		"format":           "msp-dict-merge-metadata/1",
		"generated_at":     time.Now().UTC().Format(time.RFC3339),
		"cache_dir":        cacheDir,
		"freq_mode":        freqMode,
		"merged_entries":   mergedCount,
		"writable_entries": usableCount,
		"sources":          sources,
		"output": map[string]any{
			"file":       "msp_full.txt",
			"size_bytes": info.Size(),
			"sha256":     outSHA,
		},
	}
	if alignment != nil {
		payload["freq_alignment"] = alignment
	}
	nonZero := make(map[string]int)
	for k, v := range mergeStats {
		if v != 0 {
			nonZero[k] = v
		}
	}
	if len(nonZero) > 0 {
		payload["merge_stats"] = nonZero
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(outputDir, "msp_full.meta.json"), b, 0o644)
}

func writeMergeChangelog(path string, mergedCount, usableCount int) error {
	today := time.Now().Format("2006-01-02")
	content := fmt.Sprintf("# 更新日志\n\n## %s\n\n| 指标 | 数值 |\n|---|---:|\n| 去重后总词条 | %d |\n| 可写入 DAT（有拼音） | %d |\n",
		today, mergedCount, usableCount)
	return writeFileAtomic(path, []byte(content), 0o644)
}

// writeFileAtomic writes data through a same-directory .part file and renames it.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	part := path + ".part"
	if err := os.WriteFile(part, data, perm); err != nil {
		return err
	}
	if err := os.Rename(part, path); err != nil {
		_ = os.Remove(part)
		return err
	}
	return nil
}

func sha256File(path string) (string, error) {
	sha, _, err := fileDigest(path)
	return sha, err
}
