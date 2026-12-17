package mschxudp

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/arbaleast/msp-dict/internal/format"
)

// ImportOutcome constants classify each imported line.
const (
	OutcomeAdded           = "added"
	OutcomeDuplicate       = "duplicate"
	OutcomeEmptyPinyin     = "empty_pinyin"
	OutcomeInvalidPinyin   = "invalid_pinyin"
	OutcomeInvalidText     = "invalid_text"
	OutcomeEditorNotLoaded = "editor_not_loaded"
)

var (
	cjkPattern     = regexp.MustCompile(`[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{f900}-\x{faff}]`)
	englishPattern = regexp.MustCompile(`^[a-zA-Z0-9._\-\s]+$`)
)

// ImportStats summarizes batch import outcomes.
type ImportStats struct {
	Imported     int            `json:"imported"`
	Skipped      int            `json:"skipped"`
	Errors       int            `json:"errors"`
	Total        int            `json:"total"`
	ErrorReasons map[string]int `json:"error_reasons"`
}

// BatchImporter imports TXT, CSV, and Rime dictionaries into an Editor.
type BatchImporter struct {
	Editor        *Editor
	ImportedCount int
	SkippedCount  int
	ErrorCount    int
	ErrorMessages []string
	ErrorReasons  map[string]int
}

// NewBatchImporter creates a BatchImporter bound to editor.
func NewBatchImporter(editor *Editor) *BatchImporter {
	return &BatchImporter{
		Editor:       editor,
		ErrorReasons: make(map[string]int),
	}
}

func (b *BatchImporter) reset() {
	b.ImportedCount = 0
	b.SkippedCount = 0
	b.ErrorCount = 0
	b.ErrorMessages = nil
	b.ErrorReasons = make(map[string]int)
}

func (b *BatchImporter) classifyEntry(text, pinyinStr string, rank int) (string, string) {
	normalized := format.NormalizePinyin(pinyinStr)
	if normalized == "" {
		return OutcomeEmptyPinyin, "缺少拼音"
	}
	if !format.IsValidPinyin(normalized) {
		return OutcomeInvalidPinyin, fmt.Sprintf("非法拼音 %q", pinyinStr)
	}
	if b.Editor == nil || len(b.Editor.RawData) == 0 {
		return OutcomeEditorNotLoaded, "编辑器未加载词库文件（请先 editor.Load()）"
	}
	if b.Editor.AddEntry(text, normalized, rank) {
		return OutcomeAdded, ""
	}
	return OutcomeDuplicate, "词条已存在"
}

func (b *BatchImporter) recordError(source, text, reason string) {
	b.recordErrorWithMessage(source, text, reason, fmt.Sprintf("%s: %q -> %s", source, text, reason))
}

func (b *BatchImporter) recordErrorWithMessage(source, text, reason, message string) {
	b.ErrorCount++
	b.ErrorReasons[reason]++
	b.ErrorMessages = append(b.ErrorMessages, message)
}

// applyOutcome folds a classified entry into the import counters.
func (b *BatchImporter) applyOutcome(source, text, status, reason string) {
	switch status {
	case OutcomeAdded:
		b.ImportedCount++
	case OutcomeDuplicate:
		b.SkippedCount++
	default:
		b.recordError(source, text, reason)
	}
}

// IsValidText checks whether text is valid CJK, mixed CJK, or allowed ASCII identifier.
func IsValidText(text string) bool {
	if englishPattern.MatchString(text) {
		return true
	}
	return cjkPattern.MatchString(text)
}

// ImportTXT imports tab-delimited entries (word\tpinyin) from filepath.
func (b *BatchImporter) ImportTXT(filepath string) (int, int, int, error) {
	b.reset()
	f, err := os.Open(filepath)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		text := strings.TrimSpace(parts[0])
		pinyin := ""
		if len(parts) > 1 {
			pinyin = strings.TrimSpace(parts[1])
		}
		if text == "" {
			continue
		}
		if !IsValidText(text) {
			b.SkippedCount++
			continue
		}
		status, reason := b.classifyEntry(text, pinyin, 1)
		b.applyOutcome(fmt.Sprintf("第 %d 行", lineNum), text, status, reason)
	}
	if err := scanner.Err(); err != nil {
		return b.ImportedCount, b.SkippedCount, b.ErrorCount, err
	}
	return b.ImportedCount, b.SkippedCount, b.ErrorCount, nil
}

// ImportCSV imports entries from a CSV file (skipping the header row).
func (b *BatchImporter) ImportCSV(filepath string, textCol, pinyinCol int) (int, int, int, error) {
	b.reset()
	f, err := os.Open(filepath)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	// Skip header
	if _, err := r.Read(); err != nil && err != io.EOF {
		return 0, 0, 0, err
	}

	reqCol := textCol
	if pinyinCol > reqCol {
		reqCol = pinyinCol
	}

	rowNum := 0
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return b.ImportedCount, b.SkippedCount, b.ErrorCount, err
		}
		rowNum++
		if len(row) <= reqCol {
			b.recordErrorWithMessage(fmt.Sprintf("第 %d 行", rowNum), "", "缺少列",
				fmt.Sprintf("第 %d 行: 列数不足 -> 缺少拼音列", rowNum))
			continue
		}
		text := strings.TrimSpace(row[textCol])
		pinyin := ""
		if pinyinCol < len(row) {
			pinyin = strings.TrimSpace(row[pinyinCol])
		}
		if text == "" {
			continue
		}
		if !IsValidText(text) {
			b.SkippedCount++
			continue
		}
		status, reason := b.classifyEntry(text, pinyin, 1)
		b.applyOutcome(fmt.Sprintf("第 %d 行", rowNum), text, status, reason)
	}
	return b.ImportedCount, b.SkippedCount, b.ErrorCount, nil
}

type rimeRawLine struct {
	lineNum int
	text    string
	pinyin  string
	rank    int
}

func readRimeLines(filepath string) ([]rimeRawLine, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []rimeRawLine
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	lineNum := 0
	inYAMLHeader := false
	headerDone := false

	for scanner.Scan() {
		lineNum++
		raw := scanner.Text()
		if lineNum == 1 {
			raw = strings.TrimPrefix(raw, "\uFEFF")
		}
		line := strings.TrimSpace(raw)
		if inYAMLHeader {
			if line == "..." {
				inYAMLHeader = false
				headerDone = true
			}
			continue
		}
		if !headerDone && line == "---" {
			inYAMLHeader = true
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || line == "..." || strings.HasPrefix(line, "---") {
			continue
		}
		headerDone = true
		parts := strings.Split(line, "\t")
		text := strings.TrimSpace(parts[0])
		pinyin := ""
		if len(parts) > 1 {
			pinyin = strings.TrimSpace(parts[1])
		}
		rank := 1
		if len(parts) >= 3 {
			if n, err := strconv.Atoi(strings.TrimSpace(parts[2])); err == nil && n > 0 {
				rank = n
			}
		}
		if text != "" {
			out = append(out, rimeRawLine{lineNum: lineNum, text: text, pinyin: pinyin, rank: rank})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if inYAMLHeader {
		return nil, fmt.Errorf("Rime 词库 YAML 头缺少闭合标记 '...'")
	}
	return out, nil
}

// ImportRime imports entries from a Rime .dict.yaml / TSV file.
func (b *BatchImporter) ImportRime(filepath string) (int, int, int, error) {
	b.reset()
	lines, err := readRimeLines(filepath)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, ln := range lines {
		if !IsValidText(ln.text) {
			b.SkippedCount++
			continue
		}
		status, reason := b.classifyEntry(ln.text, ln.pinyin, ln.rank)
		b.applyOutcome(fmt.Sprintf("第 %d 行", ln.lineNum), ln.text, status, reason)
	}
	return b.ImportedCount, b.SkippedCount, b.ErrorCount, nil
}

// GetStats returns a summary of the last import run.
func (b *BatchImporter) GetStats() ImportStats {
	reasons := make(map[string]int, len(b.ErrorReasons))
	for k, v := range b.ErrorReasons {
		reasons[k] = v
	}
	return ImportStats{
		Imported:     b.ImportedCount,
		Skipped:      b.SkippedCount,
		Errors:       b.ErrorCount,
		Total:        b.ImportedCount + b.SkippedCount + b.ErrorCount,
		ErrorReasons: reasons,
	}
}

// DetectFormat sniffs the first 10 lines of filepath and returns "rime", "csv", "tsv", "txt", or "unknown".
func DetectFormat(filepath string) string {
	f, err := os.Open(filepath)
	if err != nil {
		return "unknown"
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	var lines []string
	for i := 0; i < 10 && scanner.Scan(); i++ {
		lines = append(lines, scanner.Text())
	}
	for _, ln := range lines {
		if strings.Contains(ln, "---") {
			return "rime"
		}
	}
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" && strings.Contains(ln, ",") && !strings.Contains(ln, "\t") {
			return "csv"
		}
	}
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" && strings.Contains(ln, "\t") {
			return "tsv"
		}
	}
	return "txt"
}

// RimeEntry is a (text, pinyin) pair parsed from a Rime dictionary.
type RimeEntry struct {
	Text   string
	Pinyin string
}

// ParseRimeDict parses a Rime dictionary file into (text, pinyin) pairs.
func ParseRimeDict(filepath string) ([]RimeEntry, error) {
	lines, err := readRimeLines(filepath)
	if err != nil {
		return nil, err
	}
	entries := make([]RimeEntry, len(lines))
	for i, ln := range lines {
		entries[i] = RimeEntry{Text: ln.text, Pinyin: ln.pinyin}
	}
	return entries, nil
}

// GenerateRimeDict writes entries to outputPath in Rime TSV format.
func GenerateRimeDict(entries []RimeEntry, outputPath string, includePinyin bool) (count int, err error) {
	f, err := os.Create(outputPath)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("关闭 Rime 输出文件失败: %w", closeErr))
		}
	}()

	w := bufio.NewWriter(f)
	if _, err := w.WriteString("# Rime 词库\n# 格式: 词条\t拼音\n# 来源: MSPinyin Dict\n\n"); err != nil {
		return count, err
	}
	for _, e := range entries {
		if includePinyin && e.Pinyin != "" {
			if _, err := fmt.Fprintf(w, "%s\t%s\n", e.Text, e.Pinyin); err != nil {
				return count, err
			}
		} else {
			if _, err := fmt.Fprintf(w, "%s\n", e.Text); err != nil {
				return count, err
			}
		}
		count++
	}
	if err := w.Flush(); err != nil {
		return count, err
	}
	return count, nil
}
