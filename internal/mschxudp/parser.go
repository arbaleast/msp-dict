// Package mschxudp reads, writes, and validates mschxudp binary dictionaries:
// parsing DAT files into entries, building new DAT bytes, editing and importing/exporting
// entries, patching dictionaries, and checking canary probes and manifests.
package mschxudp

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"

	"github.com/arbaleast/msp-dict/internal/format"
)

// FormatError represents a structural or header error when parsing mschxudp data.
// Category is either "format" or "corruption".
type FormatError struct {
	Message  string
	Category string
}

func (e *FormatError) Error() string {
	return e.Message
}

// DictEntry represents a parsed phrase entry from an mschxudp file.
type DictEntry struct {
	Text   string
	Pinyin string
	Offset int
	Rank   int
}

// Parser reads and parses mschxudp binary files.
type Parser struct {
	Filepath       string
	RawData        []byte
	Entries        []DictEntry
	PhraseCount    int
	Warnings       []string
	InvalidEntries int
}

// NewParser creates a new Parser.
func NewParser() *Parser {
	return &Parser{}
}

// Load reads filepath and parses its mschxudp contents.
func (p *Parser) Load(filepath string, strict bool) (int, error) {
	p.Filepath = filepath
	data, err := os.ReadFile(filepath)
	if err != nil {
		return 0, err
	}
	return p.ParseBytes(data, strict)
}

// ParseBytes parses in-memory mschxudp bytes.
func (p *Parser) ParseBytes(data []byte, strict bool) (int, error) {
	p.RawData = data
	p.Warnings = nil
	p.InvalidEntries = 0
	p.Entries = nil

	if len(data) < format.HeaderSize {
		return 0, &FormatError{
			Message:  fmt.Sprintf("文件太小 (%d 字节)，不足以包含 %d 字节的 mschxudp 文件头", len(data), format.HeaderSize),
			Category: "format",
		}
	}

	proto := data[0:8]
	if string(proto) != format.Magic {
		return 0, &FormatError{
			Message:  fmt.Sprintf("无效的协议标识: %q，期望 'mschxudp'\n提示: 旧版 60 字节固定格式已被弃用，请使用 mschxudp 格式词库", string(proto)),
			Category: "format",
		}
	}

	phraseOffsetStart := int(binary.LittleEndian.Uint32(data[format.OffPhraseOffsetStart:]))
	phraseStart := int(binary.LittleEndian.Uint32(data[format.OffPhraseStart:]))
	phraseEnd := int(binary.LittleEndian.Uint32(data[format.OffPhraseEnd:]))
	phraseCount := int(binary.LittleEndian.Uint32(data[format.OffPhraseCount:]))
	p.PhraseCount = phraseCount

	var problem string
	maxCount := (len(data) - format.HeaderSize) / 4
	switch {
	case phraseOffsetStart < format.HeaderSize:
		problem = fmt.Sprintf("偏移表起点异常: 0x%x < 0x40", phraseOffsetStart)
	case phraseCount > maxCount:
		problem = fmt.Sprintf("词条数 %d 超出文件可容纳的偏移表大小", phraseCount)
	case phraseStart < phraseOffsetStart+4*phraseCount:
		problem = fmt.Sprintf("词条区起点 0x%x 落在偏移表内 (期望 >= 0x%x)", phraseStart, phraseOffsetStart+4*phraseCount)
	case phraseEnd < phraseStart:
		problem = fmt.Sprintf("词条区结束 0x%x 小于起点 0x%x", phraseEnd, phraseStart)
	case phraseEnd > len(data):
		problem = fmt.Sprintf("词条区结束 0x%x 越界（文件仅 %d 字节）", phraseEnd, len(data))
	}

	if problem != "" {
		if strict {
			return 0, &FormatError{Message: "文件结构损坏: " + problem, Category: "corruption"}
		}
		p.Warnings = append(p.Warnings, "文件结构损坏: "+problem)
		if phraseCount > maxCount {
			return 0, &FormatError{Message: "文件结构损坏: " + problem, Category: "corruption"}
		}
	}

	if phraseEnd != len(data) {
		p.Warnings = append(p.Warnings, fmt.Sprintf("header.phrase_end (0x%x) 与文件实际大小 (0x%x) 不一致", phraseEnd, len(data)))
	}

	if phraseOffsetStart+phraseCount*4 > len(data) {
		return 0, &FormatError{
			Message:  fmt.Sprintf("偏移表被截断（无法读取第 %d 项）", phraseCount),
			Category: "corruption",
		}
	}

	offsets := make([]int, phraseCount+1)
	for i := 0; i < phraseCount; i++ {
		offsets[i] = int(binary.LittleEndian.Uint32(data[phraseOffsetStart+i*4:]))
	}
	offsets[phraseCount] = phraseEnd - phraseStart

	if phraseCount > 0 && offsets[0] != 0 {
		p.Warnings = append(p.Warnings, fmt.Sprintf("偏移表首项应为 0，实际 %d", offsets[0]))
	}
	for i := 0; i < phraseCount; i++ {
		if offsets[i+1] < offsets[i] {
			msg := fmt.Sprintf("偏移表非单调递增: 第 %d 项 %d > 第 %d 项 %d", i, offsets[i], i+1, offsets[i+1])
			if strict {
				return 0, &FormatError{Message: "文件结构损坏: " + msg, Category: "corruption"}
			}
			p.Warnings = append(p.Warnings, msg)
			break
		}
	}

	p.Entries = make([]DictEntry, 0, phraseCount)
	for i := 0; i < phraseCount; i++ {
		pos := phraseStart + offsets[i]
		entrySize := offsets[i+1] - offsets[i]
		if pos < 0 || pos+entrySize > len(data) || entrySize <= 0 {
			p.InvalidEntries++
			msg := fmt.Sprintf("第 %d 条记录越界: offset=%d, size=%d", i, offsets[i], entrySize)
			if strict {
				return 0, &FormatError{Message: "文件结构损坏: " + msg, Category: "corruption"}
			}
			p.Warnings = append(p.Warnings, msg)
			continue
		}
		entry, ok := readPhrase(data, pos, entrySize)
		if !ok {
			p.InvalidEntries++
			if strict {
				return 0, &FormatError{
					Message:  fmt.Sprintf("文件结构损坏: 第 %d 条记录无法解析（偏移 0x%x）", i, pos),
					Category: "corruption",
				}
			}
			continue
		}
		p.Entries = append(p.Entries, entry)
	}

	return len(p.Entries), nil
}

func readPhrase(data []byte, start, entrySize int) (DictEntry, bool) {
	if entrySize < format.EntryHeadBase+4 {
		return DictEntry{}, false
	}
	magic := binary.LittleEndian.Uint32(data[start:])
	if magic != format.EntryMagic {
		return DictEntry{}, false
	}
	hanziOffset := int(binary.LittleEndian.Uint16(data[start+4:]))
	position := int(data[start+6])

	if hanziOffset < format.EntryHanziOffsetBase || hanziOffset%2 != 0 {
		return DictEntry{}, false
	}
	pinyinByteLen := hanziOffset - format.EntryHanziOffsetBase
	if pinyinByteLen/2 > format.MaxCodeUnits {
		return DictEntry{}, false
	}

	pinyinStart := start + format.EntryHeadBase
	if pinyinStart+pinyinByteLen+2 > start+entrySize {
		return DictEntry{}, false
	}
	if !bytes.Equal(data[pinyinStart+pinyinByteLen:pinyinStart+pinyinByteLen+2], []byte{0, 0}) {
		return DictEntry{}, false
	}
	pinyinStr, ok := format.DecodeUTF16LE(data[pinyinStart : pinyinStart+pinyinByteLen])
	if !ok {
		return DictEntry{}, false
	}

	wordStart := pinyinStart + pinyinByteLen + 2
	wordByteLen := (start + entrySize) - wordStart - 2
	if wordByteLen <= 0 || wordByteLen%2 != 0 {
		return DictEntry{}, false
	}
	if !bytes.Equal(data[start+entrySize-2:start+entrySize], []byte{0, 0}) {
		return DictEntry{}, false
	}
	word, ok := format.DecodeUTF16LE(data[wordStart : wordStart+wordByteLen])
	if !ok || word == "" {
		return DictEntry{}, false
	}

	return DictEntry{
		Text:   word,
		Pinyin: pinyinStr,
		Offset: start,
		Rank:   position,
	}, true
}

// GetEntryCount returns the number of parsed entries.
func (p *Parser) GetEntryCount() int {
	return len(p.Entries)
}

// GetFileSize returns the raw byte size of the loaded file.
func (p *Parser) GetFileSize() int {
	return len(p.RawData)
}

// GetAllTexts returns all entry texts in file order.
func (p *Parser) GetAllTexts() []string {
	out := make([]string, len(p.Entries))
	for i, e := range p.Entries {
		out[i] = e.Text
	}
	return out
}

// FindByText linearly searches parsed entries for text.
func (p *Parser) FindByText(text string) (DictEntry, bool) {
	for _, e := range p.Entries {
		if e.Text == text {
			return e, true
		}
	}
	return DictEntry{}, false
}
