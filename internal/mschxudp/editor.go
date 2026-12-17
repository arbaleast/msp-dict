package mschxudp

import (
	"fmt"
	"os"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/arbaleast/msp-dict/internal/format"
)

// Editor provides O(1) indexed add/remove and order-preserving rebuild for mschxudp files.
type Editor struct {
	*Parser
	index          map[string]DictEntry
	pendingAdd     map[string]DictEntry
	pendingAddOrd  []string
	pendingRemove  map[string]struct{}
	LastBuildStats *BuildStats
}

// NewEditor creates an initialized Editor.
func NewEditor() *Editor {
	return &Editor{
		Parser:        NewParser(),
		index:         make(map[string]DictEntry),
		pendingAdd:    make(map[string]DictEntry),
		pendingRemove: make(map[string]struct{}),
	}
}

// Load reads filepath and builds the text lookup index.
func (e *Editor) Load(filepath string, strict bool) (int, error) {
	e.Filepath = filepath
	data, err := os.ReadFile(filepath)
	if err != nil {
		return 0, err
	}
	return e.ParseBytes(data, strict)
}

// ParseBytes parses data and rebuilds the text lookup index.
func (e *Editor) ParseBytes(data []byte, strict bool) (int, error) {
	count, err := e.Parser.ParseBytes(data, strict)
	if err != nil {
		return count, err
	}
	e.rebuildIndex()
	return count, nil
}

func (e *Editor) rebuildIndex() {
	e.index = make(map[string]DictEntry, len(e.Entries))
	for _, entry := range e.Entries {
		if _, exists := e.index[entry.Text]; !exists {
			e.index[entry.Text] = entry
		}
	}
}

// AddEntry queues a new entry if the dictionary is loaded and text does not already exist.
func (e *Editor) AddEntry(text, pinyin string, rank int) bool {
	if len(e.RawData) == 0 {
		return false
	}
	if _, exists := e.index[text]; exists {
		return false
	}
	if _, exists := e.pendingAdd[text]; exists {
		return false
	}
	e.pendingAdd[text] = DictEntry{Text: text, Pinyin: pinyin, Rank: rank}
	e.pendingAddOrd = append(e.pendingAddOrd, text)
	return true
}

// RemoveEntry marks an existing loaded entry for removal on Save.
func (e *Editor) RemoveEntry(text string) bool {
	if len(e.RawData) == 0 {
		return false
	}
	if _, exists := e.index[text]; !exists {
		return false
	}
	if _, removed := e.pendingRemove[text]; removed {
		return false
	}
	e.pendingRemove[text] = struct{}{}
	return true
}

// FindByText looks up text in O(1) across loaded and pending entries.
func (e *Editor) FindByText(text string) (DictEntry, bool) {
	if entry, ok := e.index[text]; ok {
		return entry, true
	}
	if entry, ok := e.pendingAdd[text]; ok {
		return entry, true
	}
	return DictEntry{}, false
}

// Save rebuilds the dictionary in position mode (preserving homophone candidate order)
// and writes it to filepath (or e.Filepath if filepath is empty).
func (e *Editor) Save(filepath string) error {
	if filepath == "" {
		filepath = e.Filepath
	}
	if filepath == "" {
		return fmt.Errorf("未指定保存路径")
	}

	data, err := e.buildData()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath, data, 0o644); err != nil {
		return err
	}

	e.RawData = data
	e.pendingAdd = make(map[string]DictEntry)
	e.pendingAddOrd = nil
	e.pendingRemove = make(map[string]struct{})

	_, err = e.ParseBytes(data, false)
	return err
}

func (e *Editor) buildData() ([]byte, error) {
	b, err := NewBuilder(time.Now().Unix(), RankModePosition)
	if err != nil {
		return nil, err
	}

	groups := make(map[string][]DictEntry)
	var groupOrder []string
	for _, entry := range e.Entries {
		if _, removed := e.pendingRemove[entry.Text]; removed {
			continue
		}
		code := format.NormalizePinyin(entry.Pinyin)
		if _, exists := groups[code]; !exists {
			groupOrder = append(groupOrder, code)
		}
		groups[code] = append(groups[code], entry)
	}

	used := make(map[string]int, len(groups))
	for _, code := range groupOrder {
		group := groups[code]
		sort.Slice(group, func(i, j int) bool {
			if group[i].Rank != group[j].Rank {
				return group[i].Rank < group[j].Rank
			}
			return group[i].Text < group[j].Text
		})
		for pos, entry := range group {
			b.AddWord(entry.Text, entry.Pinyin, pos+1, "base")
		}
		used[code] = len(group)
	}

	for _, text := range e.pendingAddOrd {
		entry := e.pendingAdd[text]
		code := format.NormalizePinyin(entry.Pinyin)
		pos := used[code] + 1
		b.AddWord(entry.Text, entry.Pinyin, pos, "base")
		used[code] = pos
	}

	data, err := b.BuildChecked()
	if err != nil {
		return nil, err
	}
	statsCopy := b.Stats
	e.LastBuildStats = &statsCopy
	return data, nil
}

// EditorStats summarizes dictionary entry lengths and pending edits.
type EditorStats struct {
	TotalEntries  int
	PendingAdd    int
	PendingRemove int
	FileSize      int
	AvgLength     float64
	MaxLength     int
	SingleChar    int
	DoubleChar    int
	TripleChar    int
	QuadChar      int
	Longer        int
}

// GetStats computes length and pending-change statistics.
func (e *Editor) GetStats() EditorStats {
	st := EditorStats{
		TotalEntries:  len(e.Entries),
		PendingAdd:    len(e.pendingAdd),
		PendingRemove: len(e.pendingRemove),
		FileSize:      e.GetFileSize(),
	}
	if len(e.Entries) == 0 {
		return st
	}
	totalLen := 0
	for _, entry := range e.Entries {
		l := utf8.RuneCountInString(entry.Text)
		totalLen += l
		if l > st.MaxLength {
			st.MaxLength = l
		}
		switch {
		case l == 1:
			st.SingleChar++
		case l == 2:
			st.DoubleChar++
		case l == 3:
			st.TripleChar++
		case l == 4:
			st.QuadChar++
		default:
			st.Longer++
		}
	}
	st.AvgLength = float64(totalLen) / float64(len(e.Entries))
	return st
}
