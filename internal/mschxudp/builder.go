// Package mschxudp implements reading, building, editing, validating,
// importing, exporting, converting, and canary-probing of Windows Microsoft Pinyin
// user-defined phrase dictionaries (.dat).
package mschxudp

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arbaleast/msp-dict/internal/format"
)

// RankMode determines how input rank values are interpreted by Builder.
type RankMode string

const (
	RankModeFrequency RankMode = "frequency"
	RankModePosition  RankMode = "position"
)

// ReasonLabels maps internal skip reason keys to human-readable Chinese labels.
var ReasonLabels = map[string]string{
	"empty_word":         "空词条",
	"empty_pinyin":       "空拼音",
	"invalid_pinyin":     "非法拼音字符",
	"code_too_long":      "拼音超长(>32)",
	"word_too_long":      "词条超长(>64)",
	"illegal_char":       "含控制字符/NUL",
	"unpaired_surrogate": "孤立 UTF-16 代理项",
	"duplicate":          "重复(拼音+词)",
	"candidate_overflow": "同音候选超过 9 个",
	"invalid_position":   "候选位不在 1~9",
	"duplicate_position": "同拼音候选位重复",
}

// BuildStats tracks accepted, skipped, and truncated entries during Build.
type BuildStats struct {
	Accepted  int            `json:"accepted"`
	Skipped   int            `json:"skipped"`
	Truncated int            `json:"truncated"`
	Reasons   map[string]int `json:"reasons"`
}

// NewBuildStats creates an initialized BuildStats.
func NewBuildStats() BuildStats {
	return BuildStats{
		Reasons: make(map[string]int),
	}
}

// Note records a skip/dedup reason. Duplicates are tracked in Reasons without incrementing Skipped.
func (s *BuildStats) Note(reason string, count int) {
	if s.Reasons == nil {
		s.Reasons = make(map[string]int)
	}
	s.Reasons[reason] += count
	if reason != "duplicate" {
		s.Skipped += count
	}
}

// Merge adds another BuildStats into s.
func (s *BuildStats) Merge(other BuildStats) {
	s.Accepted += other.Accepted
	s.Skipped += other.Skipped
	s.Truncated += other.Truncated
	if s.Reasons == nil {
		s.Reasons = make(map[string]int)
	}
	for k, v := range other.Reasons {
		s.Reasons[k] += v
	}
}

// Summary formats a concise human-readable statistics string.
func (s BuildStats) Summary() string {
	parts := []string{fmt.Sprintf("接收 %s 条", formatInt(s.Accepted))}
	if s.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("拦截 %s 条", formatInt(s.Skipped)))
	}
	if s.Truncated > 0 {
		parts = append(parts, fmt.Sprintf("超出上限 %s 条", formatInt(s.Truncated)))
	}
	type kv struct {
		k string
		v int
	}
	items := make([]kv, 0, len(s.Reasons))
	for k, v := range s.Reasons {
		items = append(items, kv{k, v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].v != items[j].v {
			return items[i].v > items[j].v
		}
		return items[i].k < items[j].k
	})
	for _, item := range items {
		label, ok := ReasonLabels[item.k]
		if !ok {
			label = item.k
		}
		parts = append(parts, fmt.Sprintf("%s=%s", label, formatInt(item.v)))
	}
	return strings.Join(parts, "，")
}

// WordInput represents a raw word entry queued for building.
type WordInput struct {
	Word   string
	Pinyin string
	Rank   int
	Source string
}

// TextFilterOptions configures AddFromTextFile selection and quota filtering.
type TextFilterOptions struct {
	MinFreq              *int
	ExcludeSingle        bool
	MaxWordUnits         *int
	Limit                *int
	ExtendedRatio        *float64
	ExtendedMaxWordUnits int
	ExtendedMinWordUnits int
}

// Builder builds Windows 10/11 Microsoft Pinyin mschxudp binary dictionaries.
type Builder struct {
	Words     []WordInput
	Timestamp int64
	RankMode  RankMode
	Stats     BuildStats
}

// NewBuilder creates a Builder with the given timestamp (0 = now) and rank mode.
func NewBuilder(timestamp int64, rankMode RankMode) (*Builder, error) {
	if timestamp < 0 || timestamp > math.MaxUint32 {
		return nil, fmt.Errorf("时间戳超出 uint32 范围 [0, %d]: %d", uint64(math.MaxUint32), timestamp)
	}
	if rankMode == "" {
		rankMode = RankModeFrequency
	}
	if rankMode != RankModeFrequency && rankMode != RankModePosition {
		return nil, fmt.Errorf("未知 rank_mode: %q", rankMode)
	}
	return &Builder{
		Timestamp: timestamp,
		RankMode:  rankMode,
		Stats:     NewBuildStats(),
	}, nil
}

// AddWord queues a single word entry.
func (b *Builder) AddWord(word, pinyin string, rank int, source string) {
	src := strings.TrimSpace(source)
	if src == "" {
		src = "base"
	}
	b.Words = append(b.Words, WordInput{
		Word:   word,
		Pinyin: pinyin,
		Rank:   rank,
		Source: src,
	})
}

// AddFromTextFile reads a TSV file (word\tpinyin\tfreq[\tsource]) and queues selected entries.
func (b *Builder) AddFromTextFile(filepath string, opts TextFilterOptions) (int, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	extMax := opts.ExtendedMaxWordUnits
	if extMax == 0 {
		extMax = 6
	}
	extMin := opts.ExtendedMinWordUnits
	if extMin == 0 {
		extMin = 2
	}

	var baseRows []WordInput
	var extRows []WordInput

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		word := strings.TrimSpace(parts[0])
		if word == "" {
			continue
		}
		pinyin := ""
		if len(parts) >= 2 {
			pinyin = strings.ReplaceAll(strings.TrimSpace(parts[1]), " ", "")
		}
		freq := 1
		if len(parts) >= 3 {
			if parsed, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil {
				freq = parsed
			}
		}
		source := "base"
		if len(parts) >= 4 {
			if s := strings.TrimSpace(parts[3]); s != "" {
				source = s
			}
		}

		if opts.MinFreq != nil && freq < *opts.MinFreq {
			continue
		}

		units := format.UTF16Units(word)
		if source == "base" {
			if opts.ExcludeSingle && units < 2 {
				continue
			}
			if opts.MaxWordUnits != nil && units > *opts.MaxWordUnits {
				continue
			}
			baseRows = append(baseRows, WordInput{Word: word, Pinyin: pinyin, Rank: freq, Source: source})
		} else {
			if units < extMin || units > extMax {
				continue
			}
			extRows = append(extRows, WordInput{Word: word, Pinyin: pinyin, Rank: freq, Source: source})
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}

	var selected []WordInput
	if opts.Limit == nil || *opts.Limit <= 0 {
		if opts.Limit != nil && *opts.Limit == 0 {
			selected = nil
		} else {
			selected = make([]WordInput, 0, len(baseRows)+len(extRows))
			selected = append(selected, baseRows...)
			selected = append(selected, extRows...)
		}
	} else {
		limit := *opts.Limit
		extCap := 0
		if opts.ExtendedRatio != nil && *opts.ExtendedRatio > 0 {
			extCap = int(float64(limit) * (*opts.ExtendedRatio))
		}
		if extCap > len(extRows) {
			extCap = len(extRows)
		}
		extSelected := extRows[:extCap]

		baseCap := limit - len(extSelected)
		if baseCap > len(baseRows) {
			baseCap = len(baseRows)
		}
		baseSelected := baseRows[:baseCap]

		if len(baseSelected) < limit-len(extSelected) {
			rem := limit - len(baseSelected)
			if rem > len(extRows) {
				rem = len(extRows)
			}
			extSelected = extRows[:rem]
		}
		selected = make([]WordInput, 0, len(baseSelected)+len(extSelected))
		selected = append(selected, baseSelected...)
		selected = append(selected, extSelected...)
	}

	b.Words = append(b.Words, selected...)
	return len(selected), nil
}

type preparedEntry struct {
	word      string
	code      string
	rank      int
	wordUTF16 []byte
	codeUTF16 []byte
	position  int
}

type dedupKey struct {
	code string
	word string
}

type dedupVal struct {
	rank   int
	source string
}

func (b *Builder) prepareEntries() []preparedEntry {
	stats := NewBuildStats()
	best := make(map[dedupKey]dedupVal, len(b.Words))
	order := make([]dedupKey, 0, len(b.Words))

	for _, w := range b.Words {
		word := strings.TrimSpace(w.Word)
		if format.HasUnpairedSurrogate(word) || format.HasUnpairedSurrogate(w.Pinyin) {
			stats.Note("unpaired_surrogate", 1)
			continue
		}
		code := format.NormalizePinyin(w.Pinyin)

		if word == "" {
			stats.Note("empty_word", 1)
			continue
		}
		if code == "" {
			stats.Note("empty_pinyin", 1)
			continue
		}
		if format.HasForbiddenChar(word) || format.HasForbiddenChar(code) {
			stats.Note("illegal_char", 1)
			continue
		}
		if !format.IsValidPinyin(code) {
			stats.Note("invalid_pinyin", 1)
			continue
		}
		if format.UTF16Units(code) > format.MaxCodeUnits {
			stats.Note("code_too_long", 1)
			continue
		}
		if format.UTF16Units(word) > format.MaxWordUnits {
			stats.Note("word_too_long", 1)
			continue
		}

		key := dedupKey{code: code, word: word}
		if old, exists := best[key]; exists {
			stats.Note("duplicate", 1)
			if b.RankMode == RankModeFrequency && w.Rank > old.rank {
				best[key] = dedupVal{rank: w.Rank, source: old.source}
			}
			continue
		}
		best[key] = dedupVal{rank: w.Rank, source: w.Source}
		order = append(order, key)
	}

	var result []preparedEntry
	if b.RankMode == RankModePosition {
		result = assignExplicitPositions(best, order, &stats)
	} else {
		result = assignFrequencyPositions(best, &stats)
	}

	stats.Accepted = len(result)
	b.Stats = stats
	return result
}

func assignFrequencyPositions(best map[dedupKey]dedupVal, stats *BuildStats) []preparedEntry {
	type item struct {
		code    string
		word    string
		wordLen int
		freq    int
		extFlag int
	}
	items := make([]item, 0, len(best))
	for k, v := range best {
		extFlag := 1
		if v.source == "base" {
			extFlag = 0
		}
		items = append(items, item{
			code:    k.code,
			word:    k.word,
			wordLen: utf8.RuneCountInString(k.word),
			freq:    v.rank,
			extFlag: extFlag,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.code != b.code {
			return a.code < b.code
		}
		if a.extFlag != b.extFlag {
			return a.extFlag < b.extFlag
		}
		if a.freq != b.freq {
			return a.freq > b.freq
		}
		if a.wordLen != b.wordLen {
			return a.wordLen < b.wordLen
		}
		return a.word < b.word
	})

	result := make([]preparedEntry, 0, len(items))
	var currentCode string
	position := 0
	for _, it := range items {
		if it.code != currentCode {
			currentCode = it.code
			position = 0
		}
		position++
		if position > format.MaxCandidatePosition {
			stats.Note("candidate_overflow", 1)
			continue
		}
		result = append(result, preparedEntry{
			word:      it.word,
			code:      it.code,
			rank:      it.freq,
			wordUTF16: format.EncodeUTF16LE(it.word),
			codeUTF16: format.EncodeUTF16LE(it.code),
			position:  position,
		})
	}
	return result
}

func assignExplicitPositions(best map[dedupKey]dedupVal, order []dedupKey, stats *BuildStats) []preparedEntry {
	type posKey struct {
		code string
		pos  int
	}
	type item struct {
		code    string
		word    string
		wordLen int
		pos     int
	}
	used := make(map[posKey]struct{}, len(order))
	accepted := make([]item, 0, len(order))

	for _, k := range order {
		pos := best[k].rank
		if pos < 1 {
			stats.Note("invalid_position", 1)
			continue
		}
		if pos > format.MaxCandidatePosition {
			stats.Note("candidate_overflow", 1)
			continue
		}
		pk := posKey{code: k.code, pos: pos}
		if _, exists := used[pk]; exists {
			stats.Note("duplicate_position", 1)
			continue
		}
		used[pk] = struct{}{}
		accepted = append(accepted, item{
			code:    k.code,
			word:    k.word,
			wordLen: utf8.RuneCountInString(k.word),
			pos:     pos,
		})
	}

	sort.Slice(accepted, func(i, j int) bool {
		a, b := accepted[i], accepted[j]
		if a.code != b.code {
			return a.code < b.code
		}
		if a.pos != b.pos {
			return a.pos < b.pos
		}
		if a.wordLen != b.wordLen {
			return a.wordLen < b.wordLen
		}
		return a.word < b.word
	})

	result := make([]preparedEntry, 0, len(accepted))
	for _, it := range accepted {
		result = append(result, preparedEntry{
			word:      it.word,
			code:      it.code,
			rank:      it.pos,
			wordUTF16: format.EncodeUTF16LE(it.word),
			codeUTF16: format.EncodeUTF16LE(it.code),
			position:  it.pos,
		})
	}
	return result
}

// validateBinaryBounds checks that phrase_count, phrase_start, and total file size fit in uint32.
func validateBinaryBounds(phraseCount int, phraseBytesLen uint64) (uint32, uint32, error) {
	if phraseCount < 0 || uint64(phraseCount) > math.MaxUint32 {
		return 0, 0, fmt.Errorf("词条数超出 uint32 上限: %d", phraseCount)
	}
	phraseStart64 := uint64(format.PhraseOffsetStart) + uint64(phraseCount)*4
	if phraseStart64 > math.MaxUint32 {
		return 0, 0, fmt.Errorf("偏移表终点超出 uint32 上限 (4 GiB): %d", phraseStart64)
	}
	phraseEnd64 := phraseStart64 + phraseBytesLen
	if phraseEnd64 > math.MaxUint32 {
		return 0, 0, fmt.Errorf("文件总长度超出 uint32 上限 (4 GiB): %d", phraseEnd64)
	}
	return uint32(phraseStart64), uint32(phraseEnd64), nil
}

// Build serializes all queued words into mschxudp binary bytes and updates Stats.
// Use BuildChecked if you need explicit error handling for bounds or timestamp checks.
func (b *Builder) Build() []byte {
	out, err := b.BuildChecked()
	if err != nil {
		panic(err)
	}
	return out
}

// BuildChecked serializes all queued words into mschxudp binary bytes with explicit bounds and timestamp validation.
func (b *Builder) BuildChecked() ([]byte, error) {
	entries := b.prepareEntries()
	phraseCount := len(entries)

	fileTS := b.Timestamp
	if fileTS == 0 {
		fileTS = time.Now().Unix()
	}
	if fileTS < 0 || fileTS > math.MaxUint32 {
		return nil, fmt.Errorf("时间戳超出 uint32 范围 [0, %d]: %d", uint64(math.MaxUint32), fileTS)
	}
	recTS := uint32(0)
	if fileTS > format.Epoch2000Unix {
		// fileTS <= MaxUint32 (4294967295) - Epoch2000Unix (946684800) <= 3348282495 < MaxUint32
		recTS = uint32(fileTS - format.Epoch2000Unix)
	}

	offsets := make([]uint32, phraseCount)
	var phraseBytesLen uint64
	for i, e := range entries {
		if phraseBytesLen > math.MaxUint32 {
			return nil, fmt.Errorf("词条区偏移超出 uint32 上限 (4 GiB): %d", phraseBytesLen)
		}
		offsets[i] = uint32(phraseBytesLen)
		phraseBytesLen += uint64(format.EntryHeadBase + len(e.codeUTF16) + 2 + len(e.wordUTF16) + 2)
	}

	phraseStart, phraseEnd, err := validateBinaryBounds(phraseCount, phraseBytesLen)
	if err != nil {
		return nil, err
	}

	out := make([]byte, phraseEnd)
	copy(out[0:8], format.Magic)
	binary.LittleEndian.PutUint32(out[format.OffFlag:], format.HeaderFlag)
	binary.LittleEndian.PutUint32(out[format.OffVersion:], format.HeaderVersion)
	binary.LittleEndian.PutUint32(out[format.OffPhraseOffsetStart:], format.PhraseOffsetStart)
	binary.LittleEndian.PutUint32(out[format.OffPhraseStart:], phraseStart)
	binary.LittleEndian.PutUint32(out[format.OffPhraseEnd:], phraseEnd)
	binary.LittleEndian.PutUint32(out[format.OffPhraseCount:], uint32(phraseCount))
	binary.LittleEndian.PutUint64(out[format.OffTimestamp:], uint64(fileTS))

	offPos := int(format.PhraseOffsetStart)
	for _, off := range offsets {
		binary.LittleEndian.PutUint32(out[offPos:], off)
		offPos += 4
	}

	cur := int(phraseStart)
	for _, e := range entries {
		hanziOff := uint16(format.EntryHanziOffsetBase + len(e.codeUTF16))
		binary.LittleEndian.PutUint32(out[cur:], format.EntryMagic)
		binary.LittleEndian.PutUint16(out[cur+4:], hanziOff)
		out[cur+6] = uint8(e.position)
		out[cur+7] = format.EntryFlag
		// +0x08..+0x0B already 0
		binary.LittleEndian.PutUint32(out[cur+12:], recTS)
		cur += format.EntryHeadBase
		copy(out[cur:], e.codeUTF16)
		cur += len(e.codeUTF16)
		// 0x0000 split already 0
		cur += 2
		copy(out[cur:], e.wordUTF16)
		cur += len(e.wordUTF16)
		// 0x0000 terminator already 0
		cur += 2
	}

	return out, nil
}

// Save builds and writes the dictionary to filepath.
func (b *Builder) Save(filepath string) error {
	data, err := b.BuildChecked()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath, data, 0o644)
}

func formatInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var buf []byte
	rem := len(s) % 3
	if rem > 0 {
		buf = append(buf, s[:rem]...)
	}
	for i := rem; i < len(s); i += 3 {
		if len(buf) > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, s[i:i+3]...)
	}
	if neg {
		return "-" + string(buf)
	}
	return string(buf)
}
