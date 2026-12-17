package mschxudp

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/arbaleast/msp-dict/internal/format"
)

var (
	categoryLabels = map[string]string{
		"format":     "文件格式错误",
		"corruption": "文件已损坏",
		"content":    "候选位置/内容违规",
	}
	categoryOrder = []string{"format", "corruption", "content"}
)

// Issue describes a categorized validation finding.
type Issue struct {
	Category string   `json:"category"` // format | corruption | content
	Severity string   `json:"severity"` // error | warning
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Count    int      `json:"count"`
	Samples  []string `json:"samples"`
}

func (i *Issue) add(sample string, count int) {
	i.Count += count
	if sample != "" && len(i.Samples) < 5 {
		i.Samples = append(i.Samples, sample)
	}
}

// ValidationReport holds the complete validation result for an mschxudp file.
type ValidationReport struct {
	Path          string         `json:"path"`
	FileSize      int            `json:"file_size"`
	PhraseCount   int            `json:"phrase_count"`
	ParsedEntries int            `json:"parsed_entries"`
	Issues        []Issue        `json:"issues"`
	Stats         map[string]any `json:"stats"`
}

// NewValidationReport creates a ValidationReport for path.
func NewValidationReport(path string) *ValidationReport {
	return &ValidationReport{
		Path:  path,
		Stats: make(map[string]any),
	}
}

// AddIssue appends or increments an issue by code.
func (r *ValidationReport) AddIssue(category, severity, code, message, sample string, count int) {
	for idx := range r.Issues {
		if r.Issues[idx].Code == code {
			r.Issues[idx].add(sample, count)
			return
		}
	}
	issue := Issue{
		Category: category,
		Severity: severity,
		Code:     code,
		Message:  message,
		Samples:  []string{},
	}
	issue.add(sample, count)
	r.Issues = append(r.Issues, issue)
}

// IssuesIn returns all issues in a given category.
func (r *ValidationReport) IssuesIn(category string) []Issue {
	var out []Issue
	for _, i := range r.Issues {
		if i.Category == category {
			out = append(out, i)
		}
	}
	return out
}

// HasErrors reports whether any error-severity issue exists (optionally filtered by category).
func (r *ValidationReport) HasErrors(category string) bool {
	for _, i := range r.Issues {
		if i.Severity == "error" && (category == "" || i.Category == category) {
			return true
		}
	}
	return false
}

// ExitCode returns 0=pass, 2=format error, 3=corruption, 4=content violation.
func (r *ValidationReport) ExitCode() int {
	if r.HasErrors("format") {
		return 2
	}
	if r.HasErrors("corruption") {
		return 3
	}
	if r.HasErrors("content") {
		return 4
	}
	return 0
}

// Verdict returns a human-readable conclusion matching ExitCode.
func (r *ValidationReport) Verdict() string {
	switch r.ExitCode() {
	case 2:
		return "该文件不是有效的 mschxudp 词库，Windows 会提示「文件格式错误」"
	case 3:
		return "文件结构已损坏（截断/偏移越界/UTF-16LE 未对齐），Windows 会提示「文件已损坏」"
	case 4:
		return "文件结构可解析，但含 Windows 不接受的候选位置或内容，导入会失败或行为异常"
	default:
		return "格式合法，未发现阻断导入的问题"
	}
}

// FormatText renders the validation report as human-readable text.
func (r *ValidationReport) FormatText(maxSamples int) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("文件: %s", r.Path))
	lines = append(lines, fmt.Sprintf("大小: %s 字节", formatInt(r.FileSize)))
	lines = append(lines, fmt.Sprintf("词条: %s 条（成功解析 %s 条）", formatInt(r.PhraseCount), formatInt(r.ParsedEntries)))

	if len(r.Stats) > 0 {
		var statParts []string
		if v, ok := r.Stats["max_code_units"].(int); ok {
			statParts = append(statParts, fmt.Sprintf("最长拼音 %d 单元", v))
		}
		if v, ok := r.Stats["max_word_units"].(int); ok {
			statParts = append(statParts, fmt.Sprintf("最长词条 %d 单元", v))
		}
		if v, ok := r.Stats["single_char"].(int); ok {
			statParts = append(statParts, fmt.Sprintf("单字词 %s", formatInt(v)))
		}
		if dist, ok := r.Stats["candidate_positions"].(map[int]int); ok && len(dist) > 0 {
			keys := make([]int, 0, len(dist))
			for k := range dist {
				keys = append(keys, k)
			}
			sort.Ints(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, fmt.Sprintf("%d:%s", k, formatInt(dist[k])))
			}
			statParts = append(statParts, "候选位分布 "+strings.Join(parts, ", "))
		}
		if len(statParts) > 0 {
			lines = append(lines, "统计: "+strings.Join(statParts, "；"))
		}
	}

	for _, cat := range categoryOrder {
		issues := r.IssuesIn(cat)
		if len(issues) == 0 {
			continue
		}
		lines = append(lines, "")
		lines = append(lines, fmt.Sprintf("【%s】", categoryLabels[cat]))
		for _, issue := range issues {
			flag := "⚠️"
			if issue.Severity == "error" {
				flag = "❌"
			}
			lines = append(lines, fmt.Sprintf("  %s %s（%s 处）", flag, issue.Message, formatInt(issue.Count)))
			limit := len(issue.Samples)
			if maxSamples >= 0 && limit > maxSamples {
				limit = maxSamples
			}
			for _, s := range issue.Samples[:limit] {
				lines = append(lines, fmt.Sprintf("      - %s", s))
			}
		}
	}

	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("结论: %s", r.Verdict()))
	return strings.Join(lines, "\n")
}

// ToJSONMap returns a JSON-serializable summary matching the CLI --json schema.
func (r *ValidationReport) ToJSONMap() map[string]any {
	return map[string]any{
		"path":           r.Path,
		"file_size":      r.FileSize,
		"phrase_count":   r.PhraseCount,
		"parsed_entries": r.ParsedEntries,
		"exit_code":      r.ExitCode(),
		"verdict":        r.Verdict(),
		"stats":          r.Stats,
		"issues":         r.Issues,
	}
}

var (
	selfStudyMagic = []byte{0x55, 0xAA, 0x88, 0x81}
	userStoreMagic = []byte{0x55, 0xAA, 0x88, 0x80}
)

func containerHint(data []byte) string {
	if len(data) < 4 {
		return ""
	}
	if bytes.Equal(data[0:4], selfStudyMagic) {
		return "这是微软拼音的「自学习词汇」库（ChsPinyinUDL，头部 55AA8881），" +
			"不是「用户自定义短语」的 mschxudp 格式。" +
			"请在「用户定义的短语 → 添加或编辑自定义短语 → 导入」中导入本项目的 .dat，" +
			"不要点同一页面上的「导入自学习词汇」。"
	}
	if bytes.Equal(data[0:4], userStoreMagic) {
		return "这是 Windows 内部用户词条存储（头部 55AA8880），" +
			"不是可导入的 mschxudp 文件；请改为导入 msp_lite.dat。"
	}
	if bytes.Equal(data[0:4], []byte("DEL ")) {
		return "这是微软拼音的「删除候选」记录文件（头部 DEL ），不是词库文件。"
	}
	return ""
}

// DatValidator performs full structural and content validation on mschxudp files.
type DatValidator struct {
	Now int64
}

// UseCurrentTime is the clock override sentinel: 0 means time.Now().
const UseCurrentTime int64 = 0

// NewDatValidator creates a DatValidator with optional clock override (UseCurrentTime = time.Now).
func NewDatValidator(now int64) *DatValidator {
	if now == UseCurrentTime {
		now = time.Now().Unix()
	}
	return &DatValidator{Now: now}
}

// Validate reads filepath from disk and returns a ValidationReport.
func (v *DatValidator) Validate(filepath string) *ValidationReport {
	info, err := os.Stat(filepath)
	if err != nil {
		report := NewValidationReport(filepath)
		report.AddIssue("format", "error", "missing_file", fmt.Sprintf("文件不存在: %s", filepath), "", 1)
		return report
	}
	data, err := os.ReadFile(filepath)
	if err != nil {
		report := NewValidationReport(filepath)
		report.FileSize = int(info.Size())
		report.AddIssue("format", "error", "read_error", fmt.Sprintf("读取失败: %v", err), "", 1)
		return report
	}
	return v.ValidateBytes(data, filepath)
}

// ValidateBytes performs full structural and content validation on an in-memory DAT.
// path is used only for the report's display field; no file I/O is performed here.
func (v *DatValidator) ValidateBytes(data []byte, path string) *ValidationReport {
	report := NewValidationReport(path)
	report.FileSize = len(data)

	if len(data) < format.HeaderSize {
		report.AddIssue("format", "error", "too_small",
			fmt.Sprintf("文件只有 %d 字节，不足 %d 字节文件头", len(data), format.HeaderSize), "", 1)
		return report
	}

	if string(data[0:8]) != format.Magic {
		hint := containerHint(data)
		msg := fmt.Sprintf("协议标识不是 'mschxudp'（实际 %q），不是 Win10 微软拼音用户词库", string(data[0:8]))
		if hint != "" {
			msg += "\n     " + hint
		}
		report.AddIssue("format", "error", "bad_magic", msg, "", 1)
		return report
	}

	flag := binary.LittleEndian.Uint32(data[format.OffFlag:])
	version := binary.LittleEndian.Uint32(data[format.OffVersion:])
	offsetStart := int(binary.LittleEndian.Uint32(data[format.OffPhraseOffsetStart:]))
	phraseStart := int(binary.LittleEndian.Uint32(data[format.OffPhraseStart:]))
	phraseEnd := int(binary.LittleEndian.Uint32(data[format.OffPhraseEnd:]))
	phraseCount := int(binary.LittleEndian.Uint32(data[format.OffPhraseCount:]))
	fileTS := binary.LittleEndian.Uint64(data[format.OffTimestamp:])
	report.PhraseCount = phraseCount

	if flag != format.HeaderFlag {
		report.AddIssue("format", "error", "bad_flag",
			fmt.Sprintf("文件头标志 0x%08x，期望 0x%08x", flag, format.HeaderFlag), "", 1)
	}
	if version != format.HeaderVersion {
		report.AddIssue("format", "error", "bad_version",
			fmt.Sprintf("版本号 %d，Windows 微软拼音支持版本 1", version), "", 1)
	}
	if uint32(offsetStart) != format.PhraseOffsetStart {
		report.AddIssue("format", "error", "bad_offset_start",
			fmt.Sprintf("偏移表起点 0x%x，期望 0x%x", offsetStart, format.PhraseOffsetStart), "", 1)
	}
	if fileTS == 0 {
		report.AddIssue("format", "warning", "zero_timestamp",
			"文件头时间戳为 0（部分旧版本可能忽略该字段）", "", 1)
	}

	if hasNonZero(data[0x28:0x40]) {
		report.AddIssue("format", "error", "dirty_reserved",
			"保留区 0x28~0x3F 必须全 0，当前含非零字节（微软拼音会校验固定字段，非零会导致导入被拒）", "", 1)
	}
	if hasNonZero(data[0x24:0x28]) {
		report.AddIssue("format", "error", "dirty_timestamp_high",
			"文件头时间戳高位 0x24~0x27 非零（格式只定义 32 位时间戳，高位应为 0）", "", 1)
	}

	fatal := false
	maxCount := (len(data) - format.HeaderSize) / 4
	if phraseCount > maxCount {
		report.AddIssue("corruption", "error", "count_too_large",
			fmt.Sprintf("词条数 %s 超过文件可容纳的偏移表大小（文件仅 %s 字节）",
				formatInt(phraseCount), formatInt(len(data))), "", 1)
		fatal = true
	}
	if phraseStart != offsetStart+4*phraseCount {
		report.AddIssue("corruption", "error", "bad_phrase_start",
			fmt.Sprintf("词条区起点 0x%x != 偏移表起点 + 4×词条数（0x%x）",
				phraseStart, offsetStart+4*phraseCount), "", 1)
		if phraseStart < offsetStart+4*phraseCount {
			fatal = true
		}
	}
	if phraseEnd > len(data) {
		report.AddIssue("corruption", "error", "phrase_end_overflow",
			fmt.Sprintf("词条区结束 0x%x 越过文件末尾（文件 0x%x），文件被截断", phraseEnd, len(data)), "", 1)
		fatal = true
	} else if phraseEnd < len(data) {
		report.AddIssue("corruption", "warning", "trailing_data",
			fmt.Sprintf("词条区结束 0x%x 小于文件大小 0x%x（尾部有 %d 字节多余数据）",
				phraseEnd, len(data), len(data)-phraseEnd), "", 1)
	}
	if phraseEnd < phraseStart {
		report.AddIssue("corruption", "error", "bad_phrase_end",
			fmt.Sprintf("词条区结束 0x%x 小于起点 0x%x", phraseEnd, phraseStart), "", 1)
		fatal = true
	}

	if fatal {
		return report
	}

	if phraseCount == 0 {
		report.AddIssue("content", "warning", "empty_dictionary", "词库中没有词条", "", 1)
		return report
	}

	if offsetStart+phraseCount*4 > len(data) {
		report.AddIssue("corruption", "error", "offset_table_truncated", "偏移表被截断", "", 1)
		return report
	}

	offsets := make([]int, phraseCount+1)
	for i := 0; i < phraseCount; i++ {
		offsets[i] = int(binary.LittleEndian.Uint32(data[offsetStart+i*4:]))
	}
	sentinel := phraseEnd - phraseStart
	offsets[phraseCount] = sentinel

	if offsets[0] != 0 {
		report.AddIssue("corruption", "error", "first_offset_nonzero",
			fmt.Sprintf("偏移表首项应为 0，实际 %d", offsets[0]), "", 1)
	}
	for i := 0; i < phraseCount; i++ {
		if offsets[i+1] <= offsets[i] {
			report.AddIssue("corruption", "error", "non_monotonic_offsets",
				fmt.Sprintf("偏移表第 %d 项 (%d) 未大于前一项 (%d)，偏移表损坏", i+1, offsets[i+1], offsets[i]),
				fmt.Sprintf("index=%d offsets=%d→%d", i, offsets[i], offsets[i+1]), 1)
			fatal = true
			break
		}
	}
	if fatal {
		return report
	}

	v.scanEntries(data, offsets, phraseStart, phraseCount, report)
	report.Stats["entry_count"] = report.PhraseCount
	return report
}

func (v *DatValidator) scanEntries(data []byte, offsets []int, phraseStart, phraseCount int, report *ValidationReport) {
	expectedPos := make(map[string]int)
	type pairKey struct {
		code string
		word string
	}
	seenPairs := make(map[pairKey]struct{}, phraseCount)
	nowEpoch2000 := int64(0)
	if v.Now > format.Epoch2000Unix {
		nowEpoch2000 = v.Now - format.Epoch2000Unix
	}

	maxCodeUnits := 0
	maxWordUnits := 0
	singleChar := 0
	posDist := make(map[int]int)
	parsed := 0

	for index := 0; index < phraseCount; index++ {
		start := phraseStart + offsets[index]
		size := offsets[index+1] - offsets[index]
		samplePrefix := fmt.Sprintf("index=%d", index)

		if size < format.EntryHeadBase+4 {
			report.AddIssue("corruption", "error", "entry_too_small",
				"记录长度小于固定头（偏移表损坏）", fmt.Sprintf("%s size=%d", samplePrefix, size), 1)
			continue
		}
		if start < 0 || start+size > len(data) {
			report.AddIssue("corruption", "error", "entry_out_of_bounds",
				"记录起点越过文件末尾（文件被截断）", fmt.Sprintf("%s pos=0x%x", samplePrefix, start), 1)
			continue
		}

		magic := binary.LittleEndian.Uint32(data[start:])
		if magic != format.EntryMagic {
			report.AddIssue("corruption", "error", "bad_entry_magic",
				fmt.Sprintf("记录魔数 0x%08x，期望 0x%08x", magic, format.EntryMagic),
				fmt.Sprintf("%s pos=0x%x", samplePrefix, start), 1)
			continue
		}

		hanziOffset := int(binary.LittleEndian.Uint16(data[start+4:]))
		position := int(data[start+6])
		flag := data[start+7]

		if flag != format.EntryFlag {
			report.AddIssue("content", "error", "bad_entry_flag",
				fmt.Sprintf("记录 +0x07 固定字节为 0x%02x，期望 0x06", flag), samplePrefix, 1)
		}
		if hasNonZero(data[start+8 : start+12]) {
			report.AddIssue("corruption", "error", "dirty_entry_reserved",
				fmt.Sprintf("记录 +0x08~+0x0B 保留字节非零: %02x %02x %02x %02x（必须全 0）",
					data[start+8], data[start+9], data[start+10], data[start+11]), samplePrefix, 1)
		}
		if hanziOffset < format.EntryHanziOffsetBase || hanziOffset%2 != 0 {
			report.AddIssue("corruption", "error", "bad_hanzi_offset",
				fmt.Sprintf("hanzi_offset=%d 非法（应为 18 + 偶数）", hanziOffset), samplePrefix, 1)
			continue
		}

		codeUnits := (hanziOffset - format.EntryHanziOffsetBase) / 2
		codeStart := start + format.EntryHeadBase
		wordStart := start + hanziOffset
		wordEnd := start + size - 2

		if wordEnd < wordStart {
			report.AddIssue("corruption", "error", "negative_word_length",
				"记录内词条长度为负（偏移与记录长度不匹配）", samplePrefix, 1)
			continue
		}
		if !bytes.Equal(data[start+hanziOffset-2:start+hanziOffset], []byte{0, 0}) {
			report.AddIssue("corruption", "error", "missing_split",
				"拼音与词条之间缺少 0x0000 分隔符（UTF-16LE 未对齐或长度错误）", samplePrefix, 1)
			continue
		}
		if !bytes.Equal(data[start+size-2:start+size], []byte{0, 0}) {
			report.AddIssue("corruption", "error", "missing_terminator",
				"记录末尾缺少 0x0000 终止符（记录长度与 hanzi_offset 不一致）", samplePrefix, 1)
			continue
		}

		code, ok1 := format.DecodeUTF16LE(data[codeStart : codeStart+codeUnits*2])
		word, ok2 := format.DecodeUTF16LE(data[wordStart:wordEnd])
		if !ok1 || !ok2 {
			report.AddIssue("corruption", "error", "bad_utf16",
				"拼音/词条不是合法的 UTF-16LE（可能是奇数长度或孤立代理项）", samplePrefix, 1)
			continue
		}

		parsed++
		codeLen := format.UTF16Units(code)
		wordLen := format.UTF16Units(word)
		if codeLen > maxCodeUnits {
			maxCodeUnits = codeLen
		}
		if wordLen > maxWordUnits {
			maxWordUnits = wordLen
		}
		if wordLen == 1 {
			singleChar++
		}

		sample := fmt.Sprintf("#%d %q [%s] pos=%d", index, word, code, position)
		if position == 0 {
			report.AddIssue("content", "error", "zero_position",
				"候选序号为 0（旧版构建器把词频 & 0xFF 截断为 0；合法范围 1~9）", sample, 1)
		} else if position > format.MaxCandidatePosition {
			report.AddIssue("content", "error", "position_out_of_range",
				fmt.Sprintf("候选序号 %d 非法（合法范围 1~%d；旧版构建器直接写入词频 & 0xFF）",
					position, format.MaxCandidatePosition), sample, 1)
		} else {
			posDist[position]++
			expected := expectedPos[code] + 1
			expectedPos[code] = expected
			if position != expected && expected <= format.MaxCandidatePosition {
				report.AddIssue("content", "warning", "position_sequence",
					fmt.Sprintf("同一拼音「%s」的候选序号不连续（应为 %d，实际 %d）", code, expected, position),
					sample, 1)
			}
		}

		if codeLen == 0 {
			report.AddIssue("content", "error", "empty_pinyin", "拼音为空", sample, 1)
		} else if !format.IsValidPinyin(code) {
			report.AddIssue("content", "error", "invalid_pinyin",
				fmt.Sprintf("拼音含非法字符（只允许 a-z 与 '）: %q", code), sample, 1)
		} else if codeLen > format.MaxCodeUnits {
			report.AddIssue("content", "error", "code_too_long",
				fmt.Sprintf("拼音 %d 个单元，超过 %d 上限", codeLen, format.MaxCodeUnits), sample, 1)
		}

		if wordLen == 0 {
			report.AddIssue("content", "error", "empty_word", "词条为空", sample, 1)
		} else if wordLen > format.MaxWordUnits {
			report.AddIssue("content", "error", "word_too_long",
				fmt.Sprintf("词条 %d 个 UTF-16 单元，超过 %d 上限", wordLen, format.MaxWordUnits), sample, 1)
		}
		if format.HasForbiddenChar(word) {
			report.AddIssue("content", "error", "control_char", "词条含 NUL/控制字符", sample, 1)
		}

		pk := pairKey{code: code, word: word}
		if _, dup := seenPairs[pk]; dup {
			report.AddIssue("content", "error", "duplicate_entry",
				"同一 (拼音, 词) 重复出现，Windows 会显示重复候选", sample, 1)
		} else {
			seenPairs[pk] = struct{}{}
		}

		recTS := int64(binary.LittleEndian.Uint32(data[start+12:]))
		if recTS == 0 {
			report.AddIssue("content", "warning", "zero_record_timestamp",
				"记录时间戳为 0（应为 2000 纪元起的秒数）", samplePrefix, 1)
		}
		if recTS > nowEpoch2000+86400*365 {
			report.AddIssue("content", "warning", "stale_timestamp",
				fmt.Sprintf("记录时间戳 %d 是未来时间（旧版构建器写死 0xE679CD20）", recTS), sample, 1)
		}
	}

	report.ParsedEntries = parsed
	report.Stats["max_code_units"] = maxCodeUnits
	report.Stats["max_word_units"] = maxWordUnits
	report.Stats["single_char"] = singleChar
	report.Stats["candidate_positions"] = posDist
}

func hasNonZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return true
		}
	}
	return false
}

// ======================================================================
// Canary 4-dimension check: STRUCT / CANARY / MANIFEST / WINDOWS
// ======================================================================

var canaryDimOrder = map[string]int{
	"STRUCT":   0,
	"CANARY":   1,
	"MANIFEST": 2,
	"WINDOWS":  3,
}

var windowsVerificationGuide = []string{
	"在记事本中盲打 cikutanzhen → 应出现「词库探针已生效」",
	"在记事本中盲打 zuiweitan → 应出现「词库尾部已生效」",
	"设置 → 时间和语言 → 语言和区域 → 中文(简体) → 键盘选项 → 微软拼音 →",
	"  「用户自定义短语」→ 导入 msp_lite_canary.dat → 再点「导出」得到回环文件",
	"把回环文件与 msp_lite_canary.dat 比对：探针仍在且词条数不减少 = 无静默截断",
}

// CanaryDimension is a single check dimension result.
type CanaryDimension struct {
	Name   string   `json:"name"`
	Status string   `json:"status"` // PASS | FAIL | PENDING
	Detail string   `json:"detail"`
	Lines  []string `json:"lines"`
}

// OK reports whether this dimension did not fail.
func (d CanaryDimension) OK() bool {
	return d.Status != "FAIL"
}

// CanaryReport holds the 4-dimension verification report for a canary DAT.
type CanaryReport struct {
	DatPath      string            `json:"dat_path"`
	ManifestPath string            `json:"manifest_path"`
	Dimensions   []CanaryDimension `json:"dimensions"`
}

// Dimension returns the dimension by name if present.
func (r *CanaryReport) Dimension(name string) (CanaryDimension, bool) {
	for _, d := range r.Dimensions {
		if d.Name == name {
			return d, true
		}
	}
	return CanaryDimension{}, false
}

// OK reports whether all automated dimensions (excluding WINDOWS) passed.
func (r *CanaryReport) OK() bool {
	for _, d := range r.Dimensions {
		if d.Name != "WINDOWS" && !d.OK() {
			return false
		}
	}
	return true
}

// ExitCode returns 0 if OK, 1 otherwise.
func (r *CanaryReport) ExitCode() int {
	if r.OK() {
		return 0
	}
	return 1
}

// Verdict returns a human-readable conclusion.
func (r *CanaryReport) Verdict() string {
	if !r.OK() {
		return "Canary 检查未通过：文件与 manifest 不一致，导入该文件存在风险"
	}
	return "Canary 自动检查通过；Windows 是否真正加载仍需实机验证（见 [WINDOWS]）"
}

// FormatText renders the 4-dimension report as text.
func (r *CanaryReport) FormatText() string {
	lines := []string{
		fmt.Sprintf("文件: %s", r.DatPath),
		fmt.Sprintf("Manifest: %s", r.ManifestPath),
		"",
	}
	for _, dim := range r.Dimensions {
		mark := "?"
		switch dim.Status {
		case "PASS":
			mark = "✅"
		case "FAIL":
			mark = "❌"
		case "PENDING":
			mark = "⏳"
		}
		lines = append(lines, fmt.Sprintf("[%s] %s %s — %s", dim.Name, mark, dim.Status, dim.Detail))
		for _, extra := range dim.Lines {
			lines = append(lines, fmt.Sprintf("    - %s", extra))
		}
	}
	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("结论: %s", r.Verdict()))
	return strings.Join(lines, "\n")
}

// ToJSONMap returns a JSON-serializable map.
func (r *CanaryReport) ToJSONMap() map[string]any {
	return map[string]any{
		"dat_path":      r.DatPath,
		"manifest_path": r.ManifestPath,
		"ok":            r.OK(),
		"exit_code":     r.ExitCode(),
		"verdict":       r.Verdict(),
		"dimensions":    r.Dimensions,
	}
}

// CanaryChecker verifies a canary DAT against its JSON manifest.
type CanaryChecker struct {
	Now int64
}

// NewCanaryChecker creates a CanaryChecker (UseCurrentTime = time.Now).
func NewCanaryChecker(now int64) *CanaryChecker {
	if now == UseCurrentTime {
		now = time.Now().Unix()
	}
	return &CanaryChecker{Now: now}
}

// Check runs all 4 dimensions and returns CanaryReport.
func (c *CanaryChecker) Check(datPath, manifestPath string) *CanaryReport {
	report := &CanaryReport{
		DatPath:      datPath,
		ManifestPath: manifestPath,
	}

	var data []byte
	var err error
	if _, statErr := os.Stat(datPath); statErr != nil {
		report.Dimensions = append(report.Dimensions, CanaryDimension{
			Name:   "STRUCT",
			Status: "FAIL",
			Detail: fmt.Sprintf("DAT 文件不存在: %s", datPath),
			Lines:  []string{},
		})
	} else if data, err = os.ReadFile(datPath); err != nil {
		report.Dimensions = append(report.Dimensions, CanaryDimension{
			Name:   "STRUCT",
			Status: "FAIL",
			Detail: fmt.Sprintf("DAT 文件读取失败: %v", err),
			Lines:  []string{},
		})
	} else if len(data) == 0 {
		report.Dimensions = append(report.Dimensions, CanaryDimension{
			Name:   "STRUCT",
			Status: "FAIL",
			Detail: "DAT 文件缺失或为空",
			Lines:  []string{},
		})
	} else {
		vr := NewDatValidator(c.Now).Validate(datPath)
		if vr.ExitCode() == 0 {
			report.Dimensions = append(report.Dimensions, CanaryDimension{
				Name:   "STRUCT",
				Status: "PASS",
				Detail: fmt.Sprintf("结构校验通过（%s 条记录，0 个阻断问题）", formatInt(vr.PhraseCount)),
				Lines:  []string{},
			})
		} else {
			var errLines []string
			for _, i := range vr.Issues {
				if i.Severity == "error" {
					line := i.Message
					if i.Count > 1 {
						line += fmt.Sprintf("（%s 处）", formatInt(i.Count))
					}
					errLines = append(errLines, line)
				}
			}
			report.Dimensions = append(report.Dimensions, CanaryDimension{
				Name:   "STRUCT",
				Status: "FAIL",
				Detail: fmt.Sprintf("结构校验未通过（exit=%d）", vr.ExitCode()),
				Lines:  errLines,
			})
		}
	}

	var manifestObj map[string]any
	var schemaErrors []string
	if _, err := os.Stat(manifestPath); err != nil {
		report.Dimensions = append(report.Dimensions, CanaryDimension{
			Name:   "MANIFEST",
			Status: "FAIL",
			Detail: fmt.Sprintf("Manifest 不存在: %s", manifestPath),
			Lines:  []string{},
		})
	} else {
		raw, err := ReadManifestRaw(manifestPath)
		if err != nil {
			report.Dimensions = append(report.Dimensions, CanaryDimension{
				Name:   "MANIFEST",
				Status: "FAIL",
				Detail: fmt.Sprintf("Manifest 无法解析: %v", err),
				Lines:  []string{},
			})
		} else {
			schemaErrors = ValidateManifestSchema(raw)
			if len(schemaErrors) > 0 {
				report.Dimensions = append(report.Dimensions, CanaryDimension{
					Name:   "MANIFEST",
					Status: "FAIL",
					Detail: "Manifest 结构非法",
					Lines:  schemaErrors,
				})
			} else {
				manifestObj = raw.(map[string]any)
			}
		}
	}

	if manifestObj != nil && len(schemaErrors) == 0 {
		report.Dimensions = append(report.Dimensions, c.checkCanaryDim(data, manifestObj))
		report.Dimensions = append(report.Dimensions, c.checkManifestDim(data, manifestObj))
	} else if len(schemaErrors) > 0 {
		report.Dimensions = append(report.Dimensions, CanaryDimension{
			Name:   "CANARY",
			Status: "FAIL",
			Detail: "Manifest 结构非法，无法核对探针",
			Lines:  schemaErrors,
		})
	} else {
		report.Dimensions = append(report.Dimensions, CanaryDimension{
			Name:   "CANARY",
			Status: "FAIL",
			Detail: "缺少 manifest，无法核对探针",
			Lines:  []string{},
		})
		if !hasDim(report.Dimensions, "MANIFEST") {
			report.Dimensions = append(report.Dimensions, CanaryDimension{
				Name:   "MANIFEST",
				Status: "FAIL",
				Detail: "缺少 manifest，无法核对 SHA256 与计数",
				Lines:  []string{},
			})
		}
	}

	guide := make([]string, len(windowsVerificationGuide))
	copy(guide, windowsVerificationGuide)
	report.Dimensions = append(report.Dimensions, CanaryDimension{
		Name:   "WINDOWS",
		Status: "PENDING",
		Detail: "待实机验证（本地校验不代表 Windows 已加载）",
		Lines:  guide,
	})

	sort.Slice(report.Dimensions, func(i, j int) bool {
		return canaryDimOrder[report.Dimensions[i].Name] < canaryDimOrder[report.Dimensions[j].Name]
	})
	return report
}

func hasDim(dims []CanaryDimension, name string) bool {
	for _, d := range dims {
		if d.Name == name {
			return true
		}
	}
	return false
}

func (c *CanaryChecker) checkCanaryDim(data []byte, manifest map[string]any) CanaryDimension {
	rawProbes, _ := manifest["probes"].([]any)
	if len(rawProbes) == 0 {
		return CanaryDimension{Name: "CANARY", Status: "FAIL", Detail: "manifest 里没有探针定义", Lines: []string{}}
	}

	var safeProbes []map[string]any
	var queryProbes []CanaryProbe
	for _, p := range rawProbes {
		if pm, ok := p.(map[string]any); ok && pm != nil {
			safeProbes = append(safeProbes, pm)
			py, _ := pm["pinyin"].(string)
			wd, _ := pm["word"].(string)
			queryProbes = append(queryProbes, CanaryProbe{Pinyin: py, Word: wd})
		}
	}
	if len(safeProbes) == 0 {
		return CanaryDimension{Name: "CANARY", Status: "FAIL", Detail: "manifest 里没有合法的探针定义", Lines: []string{}}
	}

	located := LocateProbes(data, queryProbes)
	var failures []string
	for i, expected := range safeProbes {
		actual := located[i]
		expPy, _ := expected["pinyin"].(string)
		expWd, _ := expected["word"].(string)
		label := fmt.Sprintf("%s → %s", expPy, expWd)
		if !actual.Found {
			failures = append(failures, fmt.Sprintf("探针缺失: %s", label))
			continue
		}
		if actual.Pinyin != expPy || actual.Word != expWd {
			failures = append(failures, fmt.Sprintf("探针内容不匹配: 期望 %s，实际 %s → %s", label, actual.Pinyin, actual.Word))
			continue
		}
		if expRank, ok := parseNonNegInt(expected["rank"]); ok && actual.Rank != nil && *actual.Rank != expRank {
			failures = append(failures, fmt.Sprintf("探针候选位不符: %s 期望 %d，实际 %d", label, expRank, *actual.Rank))
		}
		if expIdx, ok := parseNonNegInt(expected["physical_index"]); ok && actual.PhysicalIndex != nil && *actual.PhysicalIndex != expIdx {
			failures = append(failures, fmt.Sprintf("探针物理索引不符: %s 期望 %d，实际 %d", label, expIdx, *actual.PhysicalIndex))
		}
		if expOff, ok := parseNonNegInt(expected["byte_offset"]); ok && actual.ByteOffset != nil && *actual.ByteOffset != expOff {
			failures = append(failures, fmt.Sprintf("探针字节偏移不符: %s 期望 %d，实际 %d", label, expOff, *actual.ByteOffset))
		}
	}
	if len(failures) > 0 {
		return CanaryDimension{Name: "CANARY", Status: "FAIL", Detail: "探针核对失败", Lines: failures}
	}

	var parts []string
	for _, item := range located {
		parts = append(parts, fmt.Sprintf("%s 位于第 %d 条 / 偏移 0x%X / 候选位 %d",
			item.Pinyin, *item.PhysicalIndex, *item.ByteOffset, *item.Rank))
	}
	return CanaryDimension{
		Name:   "CANARY",
		Status: "PASS",
		Detail: fmt.Sprintf("%d 个探针全部命中", len(located)),
		Lines:  []string{strings.Join(parts, "；")},
	}
}

func (c *CanaryChecker) checkManifestDim(data []byte, manifest map[string]any) CanaryDimension {
	var failures []string

	expectedSHA, _ := manifest["sha256"].(string)
	actualSHA := SHA256Hex(data)
	if expectedSHA != actualSHA {
		failures = append(failures, fmt.Sprintf("SHA256 不匹配: manifest=%s，实际=%s", expectedSHA, actualSHA))
	}

	expectedSize, _ := parseNonNegInt(manifest["file_size"])
	if expectedSize != len(data) {
		failures = append(failures, fmt.Sprintf("文件大小不符: manifest=%d，实际=%d", expectedSize, len(data)))
	}

	actualTotal := len(IterPhysicalRecords(data))
	expectedTotal, _ := parseNonNegInt(manifest["total_entry_count"])
	if actualTotal != expectedTotal {
		failures = append(failures, fmt.Sprintf("词条总数不符: manifest=%d，实际=%d", expectedTotal, actualTotal))
	}

	normal, _ := parseNonNegInt(manifest["normal_entry_count"])
	canary, _ := parseNonNegInt(manifest["canary_entry_count"])
	if normal+canary != expectedTotal {
		failures = append(failures, fmt.Sprintf("计数不自洽: normal(%d) + canary(%d) != total(%d)", normal, canary, expectedTotal))
	}

	if len(failures) > 0 {
		return CanaryDimension{Name: "MANIFEST", Status: "FAIL", Detail: "manifest 与文件不一致", Lines: failures}
	}

	return CanaryDimension{
		Name:   "MANIFEST",
		Status: "PASS",
		Detail: fmt.Sprintf("SHA256 与词条计数一致（%s 条）", formatInt(actualTotal)),
		Lines:  []string{fmt.Sprintf("sha256=%s", actualSHA), fmt.Sprintf("file_size=%d", len(data))},
	}
}

// MarshalJSONIndent marshals v with 2-space indent without HTML escaping.
func MarshalJSONIndent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
