// Package crawler implements Sogou .scel parsing/downloading, online phrase
// fetchers, pinyin resolution, and scheduled dictionary updates.
package crawler

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/arbaleast/msp-dict/internal/format"
)

// ScelParseError is returned when a .scel file has invalid magic, counts, or truncation.
type ScelParseError struct {
	Message string
}

func (e *ScelParseError) Error() string {
	return e.Message
}

// ScelEntry represents a single parsed entry from a Sogou .scel file.
type ScelEntry struct {
	Word   string
	Pinyin string
	Freq   int
}

const (
	scelOffsetDictLen = 0x120
	scelOffsetName    = 0x130
	scelOffsetPyCount = 0x1540
	scelOffsetPyTable = 0x1544

	scelMinSize           = scelOffsetPyTable
	scelMaxDictLen        = 5_000_000
	scelMaxPyCount        = 200_000
	scelMaxGroupSyllables = 512
	scelMaxSamePy         = 100_000
	scelWordTrailerSize   = 12
)

var (
	scelMagicDCS    = []byte{0x40, 0x15, 0x00, 0x00}
	scelMagicLegacy = []byte{0x40, 0x00, 0x00, 0x00}
	scelSignature   = []byte("DCS")
)

// ScelParser parses Sogou cell dictionary (.scel) binary files.
type ScelParser struct {
	Filepath    string
	Name        string
	Category    string
	Description string
	Entries     []ScelEntry
	Errors      []string
}

// NewScelParser creates a ScelParser.
func NewScelParser() *ScelParser {
	return &ScelParser{}
}

// Load reads and parses a .scel file, returning the entry count.
func (p *ScelParser) Load(path string) (int, error) {
	p.Filepath = path
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, &ScelParseError{Message: fmt.Sprintf("无法读取 SCEL 文件 %s: %v", path, err)}
	}
	entries, err := p.ParseBytes(data)
	if err != nil {
		return 0, err
	}
	p.Entries = entries
	return len(entries), nil
}

// ParseBytes parses raw .scel bytes.
func (p *ScelParser) ParseBytes(data []byte) ([]ScelEntry, error) {
	p.Errors = nil
	p.Name = ""
	p.Category = ""
	p.Description = ""

	if len(data) < scelMinSize {
		return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 文件过短: %d 字节（至少需要 %d 字节）", len(data), scelMinSize)}
	}
	if !checkScelMagic(data) {
		return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 魔数不正确: 实际 % x", data[:10])}
	}

	dictLen := int(binary.LittleEndian.Uint32(data[scelOffsetDictLen:]))
	pyCount := int(binary.LittleEndian.Uint32(data[scelOffsetPyCount:]))
	if dictLen > scelMaxDictLen {
		return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 词条组数异常: %d", dictLen)}
	}
	if pyCount > scelMaxPyCount {
		return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 拼音表条目数异常: %d", pyCount)}
	}

	p.Name = readScelUTF16Z(data, scelOffsetName, 128)
	p.Category = readScelUTF16Z(data, scelOffsetName+0x100, 128)
	p.Description = readScelUTF16Z(data, scelOffsetName+0x200, 128)

	pyTable, pos, err := readScelPyTable(data, pyCount)
	if err != nil {
		return nil, err
	}
	return p.readScelPhrases(data, pos, dictLen, pyTable)
}

func checkScelMagic(data []byte) bool {
	head := data[:10]
	if bytes.HasPrefix(head, scelMagicDCS) {
		return bytes.Contains(head, scelSignature)
	}
	return bytes.HasPrefix(head, scelMagicLegacy)
}

func readScelUTF16Z(data []byte, offset, maxChars int) string {
	if offset >= len(data) {
		return ""
	}
	end := offset + maxChars*2
	if end > len(data) {
		end = len(data)
	}
	chunk := data[offset:end]
	if len(chunk)%2 != 0 {
		chunk = chunk[:len(chunk)-1]
	}
	units := make([]uint16, len(chunk)/2)
	for i := range units {
		u := binary.LittleEndian.Uint16(chunk[i*2:])
		if u == 0 {
			units = units[:i]
			break
		}
		units[i] = u
	}
	return strings.TrimSpace(string(utf16.Decode(units)))
}

func readScelPyTable(data []byte, pyCount int) (map[int]string, int, error) {
	pos := scelOffsetPyTable
	table := make(map[int]string, pyCount)
	for i := 0; i < pyCount; i++ {
		if pos+4 > len(data) {
			return nil, 0, &ScelParseError{Message: fmt.Sprintf("SCEL 拼音表在偏移 0x%X 处被截断（声明 %d 条）", pos, pyCount)}
		}
		idx := int(binary.LittleEndian.Uint16(data[pos:]))
		size := int(binary.LittleEndian.Uint16(data[pos+2:]))
		pos += 4
		if size%2 != 0 || pos+size > len(data) {
			return nil, 0, &ScelParseError{Message: fmt.Sprintf("SCEL 拼音表条目长度非法: idx=%d size=%d @0x%X", idx, size, pos)}
		}
		py, ok := format.DecodeUTF16LE(data[pos : pos+size])
		pos += size
		if !ok {
			return nil, 0, &ScelParseError{Message: fmt.Sprintf("SCEL 拼音表条目解码失败: idx=%d", idx)}
		}
		py = strings.ToLower(strings.TrimSpace(py))
		if py != "" {
			table[idx] = py
		}
	}
	return table, pos, nil
}

func (p *ScelParser) resolveSyllables(indices []int, pyTable map[int]string, pyCount int) ([]string, bool) {
	syllables := make([]string, 0, len(indices))
	for _, idx := range indices {
		py, ok := pyTable[idx]
		if !ok {
			code := idx - pyCount + int('a')
			if code >= int('a') && code <= int('z') {
				py = string(rune(code))
			} else if idx >= pyCount && idx-pyCount <= int('z')-int('a') {
				py = string(rune('a' + (idx - pyCount)))
			} else {
				p.Errors = append(p.Errors, fmt.Sprintf("拼音索引 %d 无法解析（拼音表 %d 条）", idx, pyCount))
				return nil, false
			}
		}
		syllables = append(syllables, py)
	}
	return syllables, true
}

func (p *ScelParser) readScelPhrases(data []byte, pos, dictLen int, pyTable map[int]string) ([]ScelEntry, error) {
	pyCount := len(pyTable)
	var entries []ScelEntry
	type seenKey struct {
		word   string
		pinyin string
	}
	seen := make(map[seenKey]struct{})

	for groupIdx := 0; groupIdx < dictLen; groupIdx++ {
		if pos+4 > len(data) {
			return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 词条区在第 %d 组（偏移 0x%X）处被截断", groupIdx, pos)}
		}
		samePy := int(binary.LittleEndian.Uint16(data[pos:]))
		pyBytes := int(binary.LittleEndian.Uint16(data[pos+2:]))
		pos += 4

		if pyBytes%2 != 0 || pyBytes/2 > scelMaxGroupSyllables {
			return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组拼音长度非法: %d", groupIdx, pyBytes)}
		}
		if samePy > scelMaxSamePy {
			return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组同音词数异常: %d", groupIdx, samePy)}
		}
		if pos+pyBytes > len(data) {
			return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组拼音索引被截断", groupIdx)}
		}

		numSyl := pyBytes / 2
		indices := make([]int, numSyl)
		for i := 0; i < numSyl; i++ {
			indices[i] = int(binary.LittleEndian.Uint16(data[pos+i*2:]))
		}
		pos += pyBytes

		syllables, ok := p.resolveSyllables(indices, pyTable, pyCount)
		if !ok {
			return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组拼音无法解析，文件结构不可信", groupIdx)}
		}
		pinyin := strings.Join(syllables, "'")

		for wIdx := 0; wIdx < samePy; wIdx++ {
			if pos+2 > len(data) {
				return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组词条长度字段被截断", groupIdx)}
			}
			hzBytes := int(binary.LittleEndian.Uint16(data[pos:]))
			pos += 2
			if hzBytes%2 != 0 || pos+hzBytes > len(data) {
				return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组词条长度非法: %d", groupIdx, hzBytes)}
			}
			word, ok := format.DecodeUTF16LE(data[pos : pos+hzBytes])
			pos += hzBytes
			if !ok {
				p.Errors = append(p.Errors, fmt.Sprintf("SCEL 第 %d 组词条 UTF-16 解码失败，已跳过", groupIdx))
				word = ""
			}
			if pos+scelWordTrailerSize > len(data) {
				return nil, &ScelParseError{Message: fmt.Sprintf("SCEL 第 %d 组词条尾部字段被截断", groupIdx)}
			}
			pos += scelWordTrailerSize
			if word == "" {
				continue
			}
			k := seenKey{word: word, pinyin: pinyin}
			if _, exists := seen[k]; exists {
				continue
			}
			seen[k] = struct{}{}
			entries = append(entries, ScelEntry{Word: word, Pinyin: pinyin, Freq: 1})
		}
	}
	return entries, nil
}

// ScelDownloader downloads .scel files from Sogou Pinyin dictionary pages.
type ScelDownloader struct {
	Client *http.Client
	Cookie string
}

// NewScelDownloader creates a ScelDownloader using optional cookie (e.g. SOGOU_COOKIE env).
func NewScelDownloader(cookie string) *ScelDownloader {
	if cookie == "" {
		cookie = os.Getenv("SOGOU_COOKIE")
	}
	return &ScelDownloader{
		Client: &http.Client{Timeout: 30 * time.Second},
		Cookie: cookie,
	}
}

const maxSCELBytes = 64 << 20

// DownloadByID downloads a single .scel dictionary by numeric ID into outputDir.
func (d *ScelDownloader) DownloadByID(id, name, outputDir string) (string, error) {
	if outputDir == "" {
		outputDir = filepath.Join(".cache", "scel")
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", err
	}
	if name == "" {
		name = "dict_" + id
	}
	safeName := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, name)
	dst := filepath.Join(outputDir, safeName+".scel")

	url := fmt.Sprintf("https://pinyin.sogou.com/d/dict/download_cell.php?id=%s&name=%s", id, safeName)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	if d.Cookie != "" {
		req.Header.Set("Cookie", d.Cookie)
	}
	resp, err := d.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d downloading scel %s", resp.StatusCode, id)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSCELBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxSCELBytes {
		return "", fmt.Errorf("SCEL 文件超过 %d 字节上限", maxSCELBytes)
	}
	if !checkScelMagic(data) {
		return "", errors.New("下载内容不是有效的 SCEL 文件（可能需要有效的 SOGOU_COOKIE）")
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}
