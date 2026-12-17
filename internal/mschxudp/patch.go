package mschxudp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arbaleast/msp-dict/internal/format"
)

// PatchSchemaVersion is the JSON schema version for PatchReport.
const PatchSchemaVersion = 1

// PatchOptions configures PatchFile.
type PatchOptions struct {
	BasePath       string
	OutputPath     string
	AddFiles       []string
	DropFiles      []string
	PinRank        int
	DemoteExisting bool
	Strict         bool
	DryRun         bool
	Force          bool
	Timestamp      int64 // Optional fixed timestamp for deterministic output (0 = now)
}

// DefaultPatchOptions returns the default PatchOptions.
func DefaultPatchOptions() PatchOptions {
	return PatchOptions{
		PinRank:        1,
		DemoteExisting: true,
	}
}

// PatchBaseSummary describes the input base dictionary.
type PatchBaseSummary struct {
	Path          string `json:"path"`
	Entries       int    `json:"entries"`
	DuplicateKeys int    `json:"duplicate_keys"`
}

// PatchOutputSummary describes the generated output dictionary.
type PatchOutputSummary struct {
	Path      string `json:"path"`
	Entries   int    `json:"entries"`
	SizeBytes int    `json:"size_bytes"`
}

// PatchRuleSummary summarizes parsed --add and --drop rules.
type PatchRuleSummary struct {
	AddFiles        []string `json:"add_files"`
	DropFiles       []string `json:"drop_files"`
	AddValid        int      `json:"add_valid"`
	AddDeduplicated int      `json:"add_deduplicated"`
	DropGlobalWords int      `json:"drop_global_words"`
	DropExactPairs  int      `json:"drop_exact_pairs"`
	SkippedLines    int      `json:"skipped_lines"`
}

// PatchChangeSummary summarizes net mutations applied to the dictionary.
type PatchChangeSummary struct {
	Inserted      int `json:"inserted"`
	Updated       int `json:"updated"`
	DroppedGlobal int `json:"dropped_global"`
	DroppedExact  int `json:"dropped_exact"`
	Demoted       int `json:"demoted"`
	NetDelta      int `json:"net_delta"`
}

// PatchReport is the full result of PatchFile (JSON Schema v1).
type PatchReport struct {
	SchemaVersion int                `json:"schema_version"`
	DryRun        bool               `json:"dry_run"`
	Base          PatchBaseSummary   `json:"base"`
	Output        PatchOutputSummary `json:"output"`
	Rules         PatchRuleSummary   `json:"rules"`
	Summary       PatchChangeSummary `json:"summary"`
	Warnings      []string           `json:"warnings"`
}

type patchKey struct {
	pinyin string
	word   string
}

type addRule struct {
	pinyin string
	word   string
	rank   int
}

// PatchFile applies declarative --drop and --add rules on top of a base .dat file.
func PatchFile(opts PatchOptions) (*PatchReport, error) {
	if opts.BasePath == "" {
		return nil, fmt.Errorf("未指定基准词库路径 (<base.dat>)")
	}
	if len(opts.AddFiles) == 0 && len(opts.DropFiles) == 0 {
		return nil, fmt.Errorf("至少需要提供一个 --add 或 --drop 规则文件")
	}
	if opts.PinRank < 1 || opts.PinRank > 255 {
		return nil, fmt.Errorf("--pin-rank 必须在 1..255 范围内（实际: %d）", opts.PinRank)
	}
	if !opts.DryRun {
		if opts.OutputPath == "" {
			return nil, fmt.Errorf("非 --dry-run 模式下必须指定输出路径 (-o / --output)")
		}
		if !opts.Force && isSamePath(opts.BasePath, opts.OutputPath) {
			return nil, fmt.Errorf("输出路径与基准文件相同 (%s)，请指定其他路径或使用 --force", opts.OutputPath)
		}
	}

	// Step 1: Parse base dictionary strictly and deduplicate (pinyin, word) keeping first occurrence.
	baseParser := NewParser()
	if _, err := baseParser.Load(opts.BasePath, true); err != nil {
		return nil, fmt.Errorf("解析基准词库失败 (%s): %w", opts.BasePath, err)
	}

	seenBase := make(map[patchKey]struct{}, len(baseParser.Entries))
	baseUnique := make([]DictEntry, 0, len(baseParser.Entries))
	baseDup := 0
	for _, e := range baseParser.Entries {
		k := patchKey{pinyin: e.Pinyin, word: e.Text}
		if _, exists := seenBase[k]; exists {
			baseDup++
			continue
		}
		seenBase[k] = struct{}{}
		baseUnique = append(baseUnique, e)
	}

	// Load --drop and --add rules.
	globalDrop := make(map[string]struct{})
	exactDrop := make(map[patchKey]struct{})
	skippedLines := 0

	for _, df := range opts.DropFiles {
		sk, err := loadDropFile(df, opts.Strict, globalDrop, exactDrop)
		if err != nil {
			return nil, err
		}
		skippedLines += sk
	}

	addMap := make(map[patchKey]int) // key -> index in addRules
	var addRules []addRule
	addDedup := 0

	for _, af := range opts.AddFiles {
		sk, dedup, err := loadAddFile(af, opts.PinRank, opts.Strict, addMap, &addRules)
		if err != nil {
			return nil, err
		}
		skippedLines += sk
		addDedup += dedup
	}

	// Step 2: Execute --drop rules first.
	filtered := make([]DictEntry, 0, len(baseUnique))
	droppedGlobal := 0
	droppedExact := 0
	for _, e := range baseUnique {
		if _, ok := globalDrop[e.Text]; ok {
			droppedGlobal++
			continue
		}
		if _, ok := exactDrop[patchKey{pinyin: e.Pinyin, word: e.Text}]; ok {
			droppedExact++
			continue
		}
		filtered = append(filtered, e)
	}

	// Step 3: Execute --add rules (--add has higher priority than --drop).
	addByPinyin := make(map[string][]addRule)
	var addPinyinOrder []string
	for _, r := range addRules {
		if _, exists := addByPinyin[r.pinyin]; !exists {
			addPinyinOrder = append(addPinyinOrder, r.pinyin)
		}
		addByPinyin[r.pinyin] = append(addByPinyin[r.pinyin], r)
	}

	updatedCount := 0
	demotedCount := 0
	emittedPinyin := make(map[string]bool, len(addByPinyin))
	outEntries := make([]DictEntry, 0, len(filtered)+len(addRules))

	for _, e := range filtered {
		k := patchKey{pinyin: e.Pinyin, word: e.Text}
		if _, isAdded := addMap[k]; isAdded {
			updatedCount++
			if !emittedPinyin[e.Pinyin] {
				for _, r := range addByPinyin[e.Pinyin] {
					outEntries = append(outEntries, DictEntry{
						Text:   r.word,
						Pinyin: r.pinyin,
						Rank:   r.rank,
					})
				}
				emittedPinyin[e.Pinyin] = true
			}
			continue
		}

		if rulesForP, hasAdd := addByPinyin[e.Pinyin]; hasAdd {
			if !emittedPinyin[e.Pinyin] {
				for _, r := range rulesForP {
					outEntries = append(outEntries, DictEntry{
						Text:   r.word,
						Pinyin: r.pinyin,
						Rank:   r.rank,
					})
				}
				emittedPinyin[e.Pinyin] = true
			}
			if opts.DemoteExisting {
				origRank := e.Rank
				for _, r := range rulesForP {
					if e.Rank <= r.rank {
						next := r.rank + 1
						if next > 255 {
							next = 255
						}
						e.Rank = next
					}
				}
				if e.Rank != origRank {
					demotedCount++
				}
			}
		}

		outEntries = append(outEntries, e)
	}

	// Append brand-new pinyins in deterministic declaration order.
	for _, py := range addPinyinOrder {
		if emittedPinyin[py] {
			continue
		}
		for _, r := range addByPinyin[py] {
			outEntries = append(outEntries, DictEntry{
				Text:   r.word,
				Pinyin: r.pinyin,
				Rank:   r.rank,
			})
		}
		emittedPinyin[py] = true
	}

	insertedCount := len(addRules) - updatedCount
	netDelta := len(outEntries) - len(baseUnique)

	// Step 4: Serialize, validate, and atomically write output.
	ts := opts.Timestamp
	if ts == 0 && len(baseParser.RawData) >= format.HeaderSize {
		ts = int64(binary.LittleEndian.Uint64(baseParser.RawData[format.OffTimestamp:]))
	}
	if ts == 0 {
		ts = time.Now().Unix()
	}

	data, err := serializePatchEntries(outEntries, ts)
	if err != nil {
		return nil, fmt.Errorf("序列化输出词库失败: %w", err)
	}

	vp := NewParser()
	if _, err := vp.ParseBytes(data, true); err != nil {
		return nil, fmt.Errorf("输出词库结构校验失败: %w", err)
	}
	if len(vp.Entries) != len(outEntries) {
		return nil, fmt.Errorf("输出词库词条数校验不一致: got %d, want %d", len(vp.Entries), len(outEntries))
	}

	outSize := 0
	outPath := ""
	if !opts.DryRun {
		outPath = opts.OutputPath
		if err := writeAtomicValidatedDAT(outPath, data, outEntries); err != nil {
			return nil, err
		}
		outSize = len(data)
	}

	addFilesCopy := append([]string{}, opts.AddFiles...)
	dropFilesCopy := append([]string{}, opts.DropFiles...)

	return &PatchReport{
		SchemaVersion: PatchSchemaVersion,
		DryRun:        opts.DryRun,
		Base: PatchBaseSummary{
			Path:          opts.BasePath,
			Entries:       len(baseUnique),
			DuplicateKeys: baseDup,
		},
		Output: PatchOutputSummary{
			Path:      outPath,
			Entries:   len(outEntries),
			SizeBytes: outSize,
		},
		Rules: PatchRuleSummary{
			AddFiles:        addFilesCopy,
			DropFiles:       dropFilesCopy,
			AddValid:        len(addRules),
			AddDeduplicated: addDedup,
			DropGlobalWords: len(globalDrop),
			DropExactPairs:  len(exactDrop),
			SkippedLines:    skippedLines,
		},
		Summary: PatchChangeSummary{
			Inserted:      insertedCount,
			Updated:       updatedCount,
			DroppedGlobal: droppedGlobal,
			DroppedExact:  droppedExact,
			Demoted:       demotedCount,
			NetDelta:      netDelta,
		},
		Warnings: []string{},
	}, nil
}

func isSamePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil && absA == absB {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(infoA, infoB)
	}
	return false
}

func splitRuleLine(line string) []string {
	if strings.Contains(line, "\t") {
		raw := strings.Split(line, "\t")
		out := make([]string, 0, len(raw))
		for _, part := range raw {
			out = append(out, strings.TrimSpace(part))
		}
		return out
	}
	return strings.Fields(line)
}

func isASCIIPinyin(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return true
}

func loadDropFile(path string, strict bool, globalDrop map[string]struct{}, exactDrop map[patchKey]struct{}) (int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("读取 --drop 文件失败 (%s): %w", path, err)
	}
	lines := strings.Split(string(raw), "\n")
	skipped := 0
	for i, line := range lines {
		if i == 0 {
			line = strings.TrimPrefix(line, "\xEF\xBB\xBF")
		}
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := splitRuleLine(line)
		switch len(cols) {
		case 1:
			w := cols[0]
			if w == "" || !utf8.ValidString(w) || format.HasForbiddenChar(w) {
				if strict {
					return 0, fmt.Errorf("%s:%d: 非法黑名单行 %q", path, i+1, line)
				}
				skipped++
				continue
			}
			globalDrop[w] = struct{}{}
		case 2:
			py := strings.ToLower(cols[0])
			w := cols[1]
			if !isASCIIPinyin(py) || w == "" || !utf8.ValidString(w) || format.HasForbiddenChar(w) {
				if strict {
					return 0, fmt.Errorf("%s:%d: 非法精确黑名单行 %q", path, i+1, line)
				}
				skipped++
				continue
			}
			exactDrop[patchKey{pinyin: py, word: w}] = struct{}{}
		default:
			if strict {
				return 0, fmt.Errorf("%s:%d: 黑名单列数错误 %q", path, i+1, line)
			}
			skipped++
		}
	}
	return skipped, nil
}

func loadAddFile(path string, defaultRank int, strict bool, addMap map[patchKey]int, addRules *[]addRule) (int, int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, fmt.Errorf("读取 --add 文件失败 (%s): %w", path, err)
	}
	lines := strings.Split(string(raw), "\n")
	skipped := 0
	dedup := 0
	for i, line := range lines {
		if i == 0 {
			line = strings.TrimPrefix(line, "\xEF\xBB\xBF")
		}
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cols := splitRuleLine(line)
		if len(cols) != 2 && len(cols) != 3 {
			if strict {
				return 0, 0, fmt.Errorf("%s:%d: 白名单列数错误 %q", path, i+1, line)
			}
			skipped++
			continue
		}
		py := strings.ToLower(cols[0])
		w := cols[1]
		if !isASCIIPinyin(py) || w == "" || !utf8.ValidString(w) || format.HasForbiddenChar(w) {
			if strict {
				return 0, 0, fmt.Errorf("%s:%d: 非法白名单行 %q", path, i+1, line)
			}
			skipped++
			continue
		}
		if format.UTF16Units(py) > format.MaxCodeUnits || format.UTF16Units(w) > format.MaxWordUnits {
			if strict {
				return 0, 0, fmt.Errorf("%s:%d: 拼音或词条超长 %q", path, i+1, line)
			}
			skipped++
			continue
		}
		rank := defaultRank
		if len(cols) == 3 {
			r, err := strconv.Atoi(cols[2])
			if err != nil || r < 1 || r > 255 {
				if strict {
					return 0, 0, fmt.Errorf("%s:%d: 非法 Rank 值 %q (要求 1..255)", path, i+1, cols[2])
				}
				skipped++
				continue
			}
			rank = r
		}

		k := patchKey{pinyin: py, word: w}
		if idx, exists := addMap[k]; exists {
			(*addRules)[idx].rank = rank
			dedup++
		} else {
			addMap[k] = len(*addRules)
			*addRules = append(*addRules, addRule{
				pinyin: py,
				word:   w,
				rank:   rank,
			})
		}
	}
	return skipped, dedup, nil
}

func serializePatchEntries(entries []DictEntry, fileTS int64) ([]byte, error) {
	type encEntry struct {
		codeUTF16 []byte
		wordUTF16 []byte
		rank      uint8
	}

	recTS := uint32(0)
	if fileTS > format.Epoch2000Unix {
		recTS = uint32(fileTS - format.Epoch2000Unix)
	}

	encoded := make([]encEntry, len(entries))
	offsets := make([]uint32, len(entries))
	var phraseBytesLen uint32

	for i, e := range entries {
		codeU16 := format.EncodeUTF16LE(e.Pinyin)
		wordU16 := format.EncodeUTF16LE(e.Text)
		if len(codeU16) == 0 || len(wordU16) == 0 {
			return nil, fmt.Errorf("空拼音或空词条 (%q, %q)", e.Pinyin, e.Text)
		}
		rank := e.Rank
		if rank < 1 {
			rank = 1
		} else if rank > 255 {
			rank = 255
		}
		encoded[i] = encEntry{
			codeUTF16: codeU16,
			wordUTF16: wordU16,
			rank:      uint8(rank),
		}
		offsets[i] = phraseBytesLen
		phraseBytesLen += uint32(format.EntryHeadBase + len(codeU16) + 2 + len(wordU16) + 2)
	}

	phraseCount := len(entries)
	phraseStart := format.PhraseOffsetStart + uint32(phraseCount)*4
	phraseEnd := phraseStart + phraseBytesLen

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
	for _, e := range encoded {
		hanziOff := uint16(format.EntryHanziOffsetBase + len(e.codeUTF16))
		binary.LittleEndian.PutUint32(out[cur:], format.EntryMagic)
		binary.LittleEndian.PutUint16(out[cur+4:], hanziOff)
		out[cur+6] = e.rank
		out[cur+7] = format.EntryFlag
		binary.LittleEndian.PutUint32(out[cur+12:], recTS)
		cur += format.EntryHeadBase
		copy(out[cur:], e.codeUTF16)
		cur += len(e.codeUTF16) + 2
		copy(out[cur:], e.wordUTF16)
		cur += len(e.wordUTF16) + 2
	}

	return out, nil
}

func writeAtomicValidatedDAT(outPath string, data []byte, entries []DictEntry) (err error) {
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建输出目录失败: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, ".msp-dict-patch-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	renamed := false
	defer func() {
		if !renamed {
			if removeErr := os.Remove(tmpPath); removeErr != nil && !os.IsNotExist(removeErr) {
				err = errors.Join(err, fmt.Errorf("清理临时文件 %s 失败: %w", tmpPath, removeErr))
			}
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		if closeErr := tmpFile.Close(); closeErr != nil {
			return errors.Join(fmt.Errorf("写入临时文件失败: %w", err), fmt.Errorf("关闭临时文件失败: %w", closeErr))
		}
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return fmt.Errorf("设置临时文件权限失败: %w", err)
	}

	allStandardRanks := true
	for _, e := range entries {
		if e.Rank < 1 || e.Rank > format.MaxCandidatePosition {
			allStandardRanks = false
			break
		}
	}
	if allStandardRanks {
		rep := NewDatValidator(UseCurrentTime).ValidateBytes(data, tmpPath)
		if code := rep.ExitCode(); code != 0 {
			return fmt.Errorf("输出词库未通过校验 (exit=%d)", code)
		}
	}

	if err := os.Rename(tmpPath, outPath); err != nil {
		return fmt.Errorf("原子替换输出文件失败: %w", err)
	}
	renamed = true
	return nil
}

// FormatText formats the PatchReport as human-readable text.
func (r *PatchReport) FormatText() string {
	var sb strings.Builder
	outLabel := r.Output.Path
	if r.DryRun {
		outLabel = "(dry-run)"
	}
	fmt.Fprintf(&sb, "Patch: %s -> %s\n", r.Base.Path, outLabel)
	fmt.Fprintf(&sb, "  Base entries:   %s\n", formatInt(r.Base.Entries))
	if r.DryRun {
		fmt.Fprintf(&sb, "  Output entries: %s (net %+d, dry-run)\n",
			formatInt(r.Output.Entries), r.Summary.NetDelta)
	} else {
		fmt.Fprintf(&sb, "  Output entries: %s (%.2f MB, net %+d)\n",
			formatInt(r.Output.Entries), float64(r.Output.SizeBytes)/1024/1024, r.Summary.NetDelta)
	}

	sb.WriteString("\n[RULES]\n")
	fmt.Fprintf(&sb, "  Add rules:  %d valid (%d deduplicated) from %d file(s)\n",
		r.Rules.AddValid, r.Rules.AddDeduplicated, len(r.Rules.AddFiles))
	fmt.Fprintf(&sb, "  Drop rules: %d global words, %d exact pairs from %d file(s)\n",
		r.Rules.DropGlobalWords, r.Rules.DropExactPairs, len(r.Rules.DropFiles))
	fmt.Fprintf(&sb, "  Skipped:    %d malformed lines\n", r.Rules.SkippedLines)

	sb.WriteString("\n[CHANGES]\n")
	fmt.Fprintf(&sb, "  Inserted: +%d  |  Updated: %d  |  Demoted peers: %d\n",
		r.Summary.Inserted, r.Summary.Updated, r.Summary.Demoted)
	fmt.Fprintf(&sb, "  Dropped:  -%d (%d global, %d exact)\n",
		r.Summary.DroppedGlobal+r.Summary.DroppedExact, r.Summary.DroppedGlobal, r.Summary.DroppedExact)

	return sb.String()
}
