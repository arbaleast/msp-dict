package pipeline

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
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

// ConstantFreqSources are sources whose upstream frequencies are all constant.
var ConstantFreqSources = map[string]bool{
	"rime-ice_tencent.txt":       true,
	"rime-ice_ext.txt":           true,
	"rime-frost_luna_pinyin.txt": true,
}

// OptionalMergeFiles may be missing upstream (e.g. jsDelivr >20MB limit).
var OptionalMergeFiles = map[string]bool{
	"rime-frost_composite.txt": true,
}

// MergeBaseFiles lists the base source files in canonical order.
var MergeBaseFiles = []string{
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

// MergeExtendedFiles lists extended YAML dictionaries.
var MergeExtendedFiles = []ExtendedFileSpec{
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
	var entries []RawEntry
	scanner := bufio.NewScanner(strings.NewReader(content))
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
			if err != nil || freq < 0 || word == "" {
				continue
			}
			entries = append(entries, RawEntry{Word: word, Pinyin: py, Freq: freq})
		} else if len(parts) == 2 {
			word := strings.TrimSpace(parts[0])
			second := strings.TrimSpace(parts[1])
			if second != "" && !hasDigit(second) {
				if word != "" {
					r, _ := utf8.DecodeRuneInString(word)
					if r >= 0x4E00 {
						entries = append(entries, RawEntry{Word: word, Pinyin: second, Freq: 1})
					}
				}
			} else {
				freq, err := strconv.Atoi(second)
				if err != nil || freq < 0 || word == "" {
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
	if !ConstantFreqSources[filename] {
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
	var entries []RawEntry
	inBody := false
	scanner := bufio.NewScanner(strings.NewReader(content))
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

// CleanExtended filters extended entries to pure CJK, 2..6 UTF-16 units, valid normalized pinyin.
func CleanExtended(word, pinyin string) (string, bool) {
	word = strings.TrimSpace(word)
	if word == "" || !cjkOnlyRe.MatchString(word) {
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
func MergeExtended(baseMerged, extEntries []RawEntry, charWeight map[rune]float64, bigram *BigramModel, baseReadings map[string]map[string]struct{}, stats map[string]int) []RawEntry {
	type pairKey struct {
		word string
		code string
	}
	existing := make(map[pairKey]struct{}, len(baseMerged))
	pinyinCount := make(map[string]int)
	for _, item := range baseMerged {
		code := format.NormalizePinyin(item.Pinyin)
		existing[pairKey{word: item.Word, code: code}] = struct{}{}
		if code != "" {
			pinyinCount[code]++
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

// MergeOptions configures RunMerge.
type MergeOptions struct {
	CacheDir      string
	OutputDir     string
	ChangelogPath string
	NoExtended    bool
	StrictExt     bool
}

// RunMerge executes the full merge pipeline: base sources + optional extended/SCEL -> msp_full.txt + msp_full.meta.json + CHANGELOG.md.
func RunMerge(opts MergeOptions) (int, error) {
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

	for _, name := range MergeBaseFiles {
		p := filepath.Join(opts.CacheDir, name)
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			if OptionalMergeFiles[name] {
				continue
			}
			missingRequired = append(missingRequired, name)
			continue
		}
		parsed, parseErr := ParseRimeContent(string(data))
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

	baseMerged := MergeBase(entriesList)
	charWeight := BuildCharWeight(entriesList)
	bigram := NewBigramModel()
	for _, e := range baseMerged {
		if e.Freq >= WritableMinFreq {
			bigram.AddWord(e.Word)
		}
	}

	mergeStats := make(map[string]int)
	var usedExt []string
	merged := baseMerged

	if !opts.NoExtended {
		var extEntries []RawEntry
		for _, spec := range MergeExtendedFiles {
			p := filepath.Join(opts.CacheDir, spec.Filename)
			data, err := os.ReadFile(p)
			if err != nil || len(data) == 0 {
				if opts.StrictExt {
					return 0, fmt.Errorf("缺少扩展源 %s", spec.Filename)
				}
				continue
			}
			parsedExt, parseErr := ParseExtendedDict(string(data))
			if parseErr != nil {
				if opts.StrictExt {
					return 0, fmt.Errorf("%s: %w", spec.Filename, parseErr)
				}
				fmt.Fprintf(os.Stderr, "Warning: 解析扩展源 %s 失败（已跳过）: %v\n", spec.Filename, parseErr)
				continue
			}
			usedExt = append(usedExt, spec.Filename)
			for _, e := range parsedExt {
				if code, ok := CleanExtended(e.Word, e.Pinyin); ok {
					e.Pinyin = code
					e.Source = spec.Source
					extEntries = append(extEntries, e)
				}
			}
		}

		scelMatches, _ := filepath.Glob(filepath.Join(opts.CacheDir, "scel", "*.scel"))
		for _, scelPath := range scelMatches {
			sp := crawler.NewScelParser()
			if _, err := sp.Load(scelPath); err != nil {
				if opts.StrictExt {
					return 0, err
				}
				fmt.Fprintf(os.Stderr, "Warning: 跳过损坏 SCEL %s: %v\n", filepath.Base(scelPath), err)
				continue
			}
			rel, _ := filepath.Rel(opts.CacheDir, scelPath)
			usedExt = append(usedExt, filepath.ToSlash(rel))
			for _, se := range sp.Entries {
				if code, ok := CleanExtended(se.Word, se.Pinyin); ok {
					extEntries = append(extEntries, RawEntry{
						Word:   se.Word,
						Pinyin: code,
						Freq:   se.Freq,
						Source: "sogou",
					})
				}
			}
		}

		if len(extEntries) > 0 {
			baseReadings := BuildBaseReadings(baseMerged)
			merged = MergeExtended(baseMerged, extEntries, charWeight, bigram, baseReadings, mergeStats)
		}
	}

	outPath := filepath.Join(opts.OutputDir, "msp_full.txt")
	f, err := os.Create(outPath)
	if err != nil {
		return 0, err
	}
	w := bufio.NewWriter(f)
	usableCount := 0
	for _, e := range merged {
		if e.Pinyin == "" || e.Freq < WritableMinFreq {
			continue
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", e.Word, e.Pinyin, e.Freq, e.Source)
		usableCount++
	}
	if err := w.Flush(); err != nil {
		_ = f.Close()
		return 0, err
	}
	_ = f.Close()

	if err := writeMergeMetadata(opts.OutputDir, opts.CacheDir, usedBase, len(merged), usableCount, usedExt, mergeStats); err != nil {
		return 0, err
	}
	if opts.ChangelogPath != "" {
		_ = writeMergeChangelog(opts.ChangelogPath, len(merged), usableCount)
	}
	return usableCount, nil
}

func writeMergeMetadata(outputDir, cacheDir string, baseFiles []string, mergedCount, usableCount int, extFiles []string, mergeStats map[string]int) error {
	sources := make([]map[string]any, 0)
	addSource := func(name, kind string) {
		p := filepath.Join(cacheDir, name)
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			return
		}
		sha := sha256File(p)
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
	}
	for _, n := range baseFiles {
		addSource(n, "")
	}
	for _, n := range extFiles {
		addSource(n, "extended")
	}

	outPath := filepath.Join(outputDir, "msp_full.txt")
	var outSize int64
	if info, err := os.Stat(outPath); err == nil {
		outSize = info.Size()
	}
	payload := map[string]any{
		"format":           "msp-dict-merge-metadata/1",
		"generated_at":     time.Now().UTC().Format(time.RFC3339),
		"cache_dir":        cacheDir,
		"merged_entries":   mergedCount,
		"writable_entries": usableCount,
		"sources":          sources,
		"output": map[string]any{
			"file":       "msp_full.txt",
			"size_bytes": outSize,
			"sha256":     sha256File(outPath),
		},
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
	return os.WriteFile(filepath.Join(outputDir, "msp_full.meta.json"), b, 0o644)
}

func writeMergeChangelog(path string, mergedCount, usableCount int) error {
	today := time.Now().Format("2006-01-02")
	content := fmt.Sprintf("# 更新日志\n\n## %s\n\n| 指标 | 数值 |\n|---|---:|\n| 去重后总词条 | %d |\n| 可写入 DAT（有拼音） | %d |\n",
		today, mergedCount, usableCount)
	return os.WriteFile(path, []byte(content), 0o644)
}

func sha256File(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	_, _ = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}
