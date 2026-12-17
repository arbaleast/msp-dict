package mschxudp

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"unicode/utf8"
)

// ExportStats holds summary statistics for an exported dictionary.
type ExportStats struct {
	TotalEntries int     `json:"total_entries"`
	FileSize     int     `json:"file_size"`
	AvgLength    float64 `json:"avg_length"`
	MaxLength    int     `json:"max_length"`
	MinLength    int     `json:"min_length"`
	SingleChar   int     `json:"single_char"`
	DoubleChar   int     `json:"double_char"`
	TripleChar   int     `json:"triple_char"`
	QuadChar     int     `json:"quad_char"`
	Longer       int     `json:"longer"`
	HasPinyin    int     `json:"has_pinyin"`
	NoPinyin     int     `json:"no_pinyin"`
}

// Exporter exports parsed mschxudp entries to TXT, CSV, or JSON.
type Exporter struct {
	Parser *Parser
}

// NewExporter creates an Exporter wrapping parser.
func NewExporter(parser *Parser) *Exporter {
	return &Exporter{Parser: parser}
}

// ExportTXT writes entries as "text\tpinyin\n".
func (e *Exporter) ExportTXT(outputPath string) (count int, err error) {
	f, err := os.Create(outputPath)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("关闭导出文件失败: %w", closeErr))
		}
	}()

	w := bufio.NewWriter(f)
	for _, entry := range e.Parser.Entries {
		if _, err := fmt.Fprintf(w, "%s\t%s\n", entry.Text, entry.Pinyin); err != nil {
			return count, err
		}
		count++
	}
	if err := w.Flush(); err != nil {
		return count, err
	}
	return count, nil
}

// ExportCSV writes entries as CSV with header "text,pinyin,rank".
func (e *Exporter) ExportCSV(outputPath string) (count int, err error) {
	f, err := os.Create(outputPath)
	if err != nil {
		return 0, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("关闭导出文件失败: %w", closeErr))
		}
	}()

	w := csv.NewWriter(f)
	if err := w.Write([]string{"text", "pinyin", "rank"}); err != nil {
		return 0, err
	}
	for _, entry := range e.Parser.Entries {
		if err := w.Write([]string{entry.Text, entry.Pinyin, strconv.Itoa(entry.Rank)}); err != nil {
			return count, err
		}
		count++
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return count, err
	}
	return count, nil
}

type jsonExportItem struct {
	Text   string `json:"text"`
	Pinyin string `json:"pinyin"`
	Rank   int    `json:"rank"`
}

// ExportJSON writes entries as a JSON array.
func (e *Exporter) ExportJSON(outputPath string) (int, error) {
	items := make([]jsonExportItem, len(e.Parser.Entries))
	for i, entry := range e.Parser.Entries {
		items[i] = jsonExportItem{
			Text:   entry.Text,
			Pinyin: entry.Pinyin,
			Rank:   entry.Rank,
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(items); err != nil {
		return 0, err
	}
	if err := os.WriteFile(outputPath, buf.Bytes(), 0o644); err != nil {
		return 0, err
	}
	return len(items), nil
}

// GetStats computes entry length and pinyin coverage statistics.
func (e *Exporter) GetStats() ExportStats {
	st := ExportStats{
		TotalEntries: len(e.Parser.Entries),
		FileSize:     e.Parser.GetFileSize(),
	}
	if len(e.Parser.Entries) == 0 {
		return st
	}
	totalLen := 0
	st.MinLength = -1
	for _, entry := range e.Parser.Entries {
		l := utf8.RuneCountInString(entry.Text)
		totalLen += l
		if l > st.MaxLength {
			st.MaxLength = l
		}
		if st.MinLength < 0 || l < st.MinLength {
			st.MinLength = l
		}
		switch l {
		case 1:
			st.SingleChar++
		case 2:
			st.DoubleChar++
		case 3:
			st.TripleChar++
		case 4:
			st.QuadChar++
		default:
			st.Longer++
		}
		if entry.Pinyin != "" {
			st.HasPinyin++
		} else {
			st.NoPinyin++
		}
	}
	if st.MinLength < 0 {
		st.MinLength = 0
	}
	st.AvgLength = float64(totalLen) / float64(len(e.Parser.Entries))
	return st
}
