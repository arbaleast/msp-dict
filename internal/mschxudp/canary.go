package mschxudp

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/arbaleast/msp-dict/internal/format"
)

const (
	ManifestFormat   = "msp-dict-canary-manifest/1"
	CanarySourceRank = math.MaxInt32
)

var sha256HexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CanaryProbe defines a diagnostic probe pair (pinyin + word).
type CanaryProbe struct {
	Pinyin string `json:"pinyin"`
	Word   string `json:"word"`
}

// DefaultProbes returns a copy of the built-in head/tail diagnostic probes.
func DefaultProbes() []CanaryProbe { return append([]CanaryProbe(nil), defaultProbes...) }

var defaultProbes = []CanaryProbe{
	{Pinyin: "cikutanzhen", Word: "词库探针已生效"},
	{Pinyin: "zuiweitan", Word: "词库尾部已生效"},
}

// PhysicalRecord represents a record read directly from binary offsets.
type PhysicalRecord struct {
	Index      int
	ByteOffset int
	Code       string
	Word       string
	Position   int
}

// LocatedProbe records where a probe was found in the final binary.
type LocatedProbe struct {
	Pinyin        string `json:"pinyin"`
	Word          string `json:"word"`
	Found         bool   `json:"-"`
	PhysicalIndex *int   `json:"physical_index"`
	ByteOffset    *int   `json:"byte_offset"`
	Rank          *int   `json:"rank"`
}

// Location returns the physical index, byte offset, and candidate rank of a
// located probe. ok is false unless the probe was found and all three fields
// were populated, so callers never have to nil-check the pointers themselves.
func (p LocatedProbe) Location() (idx, off, rank int, ok bool) {
	if !p.Found || p.PhysicalIndex == nil || p.ByteOffset == nil || p.Rank == nil {
		return 0, 0, 0, false
	}
	return *p.PhysicalIndex, *p.ByteOffset, *p.Rank, true
}

// CanaryManifest is the JSON manifest written alongside a canary DAT file.
type CanaryManifest struct {
	Format             string         `json:"format"`
	Profile            string         `json:"profile"`
	GeneratedAt        string         `json:"generated_at"`
	DatFile            string         `json:"dat_file"`
	SHA256             string         `json:"sha256"`
	FileSize           int            `json:"file_size"`
	SelectedEntryCount int            `json:"selected_entry_count"`
	NormalEntryCount   int            `json:"normal_entry_count"`
	CanaryEntryCount   int            `json:"canary_entry_count"`
	TotalEntryCount    int            `json:"total_entry_count"`
	Probes             []LocatedProbe `json:"probes"`
}

// ResolveProbes validates and normalizes custom probe pairs, or returns DefaultProbes if empty.
func ResolveProbes(pinyins, words []string) ([]CanaryProbe, error) {
	if len(pinyins) == 0 && len(words) == 0 {
		out := make([]CanaryProbe, len(defaultProbes))
		copy(out, defaultProbes)
		return out, nil
	}
	if len(pinyins) != len(words) {
		return nil, fmt.Errorf("--canary-pinyin 与 --canary-word 必须成对给出（当前 %d vs %d）", len(pinyins), len(words))
	}
	probes := make([]CanaryProbe, 0, len(pinyins))
	for i := range pinyins {
		code := format.NormalizePinyin(pinyins[i])
		if !format.IsValidPinyin(code) {
			return nil, fmt.Errorf("探针拼音非法: %q（只允许 a-z 与 '）", pinyins[i])
		}
		word := strings.TrimSpace(words[i])
		if word == "" {
			return nil, fmt.Errorf("探针词条为空: %q", words[i])
		}
		probes = append(probes, CanaryProbe{Pinyin: code, Word: word})
	}
	if len(probes) == 0 {
		return nil, fmt.Errorf("没有可用的探针定义")
	}
	return probes, nil
}

// IterPhysicalRecords reads mschxudp records in physical file order independently of Builder.
func IterPhysicalRecords(data []byte) []PhysicalRecord {
	if len(data) < format.HeaderSize || string(data[0:8]) != format.Magic {
		return nil
	}
	count := int(binary.LittleEndian.Uint32(data[format.OffPhraseCount:]))
	phraseStart := int(binary.LittleEndian.Uint32(data[format.OffPhraseStart:]))
	phraseEnd := int(binary.LittleEndian.Uint32(data[format.OffPhraseEnd:]))

	offsets := make([]int, 0, count)
	for i := 0; i < count; i++ {
		base := int(format.PhraseOffsetStart) + i*4
		if base+4 > len(data) {
			break
		}
		offsets = append(offsets, int(binary.LittleEndian.Uint32(data[base:])))
	}

	records := make([]PhysicalRecord, 0, len(offsets))
	for index, offset := range offsets {
		start := phraseStart + offset
		var size int
		if index+1 < len(offsets) {
			size = offsets[index+1] - offset
		} else {
			size = (phraseEnd - phraseStart) - offset
		}
		if size < format.EntryHeadBase+4 || start < 0 || start+size > len(data) {
			continue
		}
		if binary.LittleEndian.Uint32(data[start:]) != format.EntryMagic {
			continue
		}
		hanziOffset := int(binary.LittleEndian.Uint16(data[start+4:]))
		position := int(data[start+6])
		if hanziOffset < format.EntryHanziOffsetBase || start+hanziOffset > start+size-2 {
			continue
		}
		code, ok1 := format.DecodeUTF16LE(data[start+format.EntryHeadBase : start+hanziOffset-2])
		word, ok2 := format.DecodeUTF16LE(data[start+hanziOffset : start+size-2])
		if !ok1 || !ok2 {
			continue
		}
		records = append(records, PhysicalRecord{
			Index:      index,
			ByteOffset: start,
			Code:       code,
			Word:       word,
			Position:   position,
		})
	}
	return records
}

// LocateProbes finds physical positions of probes in raw binary data.
func LocateProbes(data []byte, probes []CanaryProbe) []LocatedProbe {
	type probeKey struct {
		code string
		word string
	}
	records := IterPhysicalRecords(data)
	found := make(map[probeKey]PhysicalRecord, len(records))
	for _, rec := range records {
		k := probeKey{code: rec.Code, word: rec.Word}
		if _, exists := found[k]; !exists {
			found[k] = rec
		}
	}

	located := make([]LocatedProbe, 0, len(probes))
	for _, p := range probes {
		rec, ok := found[probeKey{code: p.Pinyin, word: p.Word}]
		if !ok {
			located = append(located, LocatedProbe{
				Pinyin: p.Pinyin,
				Word:   p.Word,
				Found:  false,
			})
			continue
		}
		idx := rec.Index
		off := rec.ByteOffset
		pos := rec.Position
		located = append(located, LocatedProbe{
			Pinyin:        p.Pinyin,
			Word:          p.Word,
			Found:         true,
			PhysicalIndex: &idx,
			ByteOffset:    &off,
			Rank:          &pos,
		})
	}
	return located
}

// SHA256Hex returns lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// BuildManifest constructs a CanaryManifest from the final binary and located probes.
func BuildManifest(profileName, datPath string, data []byte, selectedEntryCount int, located []LocatedProbe, generatedAt string) CanaryManifest {
	total := len(IterPhysicalRecords(data))
	canaryCount := 0
	for _, item := range located {
		if item.Found {
			canaryCount++
		}
	}
	normalCount := total - canaryCount
	if normalCount < 0 {
		normalCount = 0
	}

	probesCopy := make([]LocatedProbe, len(located))
	copy(probesCopy, located)

	return CanaryManifest{
		Format:             ManifestFormat,
		Profile:            profileName,
		GeneratedAt:        generatedAt,
		DatFile:            filepath.Base(datPath),
		SHA256:             SHA256Hex(data),
		FileSize:           len(data),
		SelectedEntryCount: selectedEntryCount,
		NormalEntryCount:   normalCount,
		CanaryEntryCount:   canaryCount,
		TotalEntryCount:    total,
		Probes:             probesCopy,
	}
}

// WriteManifest writes manifest as indented UTF-8 JSON through a same-directory
// .part file and an atomic rename, so an interrupted write never leaves a
// half-written manifest for check-canary to read.
func WriteManifest(manifestPath string, manifest CanaryManifest) error {
	b, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		return err
	}
	part := manifestPath + ".part"
	if err := os.WriteFile(part, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(part, manifestPath); err != nil {
		if removeErr := os.Remove(part); removeErr != nil {
			return errors.Join(err, fmt.Errorf("清理临时文件 %s 失败: %w", part, removeErr))
		}
		return err
	}
	return nil
}

// ReadManifestRaw parses a manifest JSON file into a generic object for schema validation.
func ReadManifestRaw(manifestPath string) (any, error) {
	b, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// ValidateManifestSchema validates the structure and types of a decoded JSON manifest.
func ValidateManifestSchema(raw any) []string {
	var errors []string
	obj, ok := raw.(map[string]any)
	if !ok || obj == nil {
		return []string{fmt.Sprintf("manifest 顶层必须是 JSON 对象，实际为 %T", raw)}
	}

	required := []string{
		"format", "sha256", "file_size",
		"normal_entry_count", "canary_entry_count", "total_entry_count", "probes",
	}
	for _, field := range required {
		if _, exists := obj[field]; !exists {
			errors = append(errors, fmt.Sprintf("缺少必填字段: %s", field))
		}
	}

	if fmtVal, exists := obj["format"]; exists && fmtVal != nil {
		if s, ok := fmtVal.(string); !ok || s != ManifestFormat {
			errors = append(errors, fmt.Sprintf("format 不正确: 期望 %s，实际 %v", ManifestFormat, fmtVal))
		}
	}

	if shaVal, exists := obj["sha256"]; exists && shaVal != nil {
		if s, ok := shaVal.(string); !ok || !sha256HexRe.MatchString(s) {
			errors = append(errors, fmt.Sprintf("sha256 必须是 64 位十六进制字符串，实际 %v", shaVal))
		}
	}

	if sizeVal, exists := obj["file_size"]; exists && sizeVal != nil {
		if n, ok := parseNonNegInt(sizeVal); !ok {
			errors = append(errors, fmt.Sprintf("file_size 必须是非负整数，实际 %v", sizeVal))
		} else {
			_ = n
		}
	}

	counts := make(map[string]int, 3)
	for _, field := range []string{"normal_entry_count", "canary_entry_count", "total_entry_count"} {
		val, exists := obj[field]
		if !exists || val == nil {
			continue
		}
		n, ok := parseNonNegInt(val)
		if !ok {
			errors = append(errors, fmt.Sprintf("%s 必须是非负整数，实际 %v", field, val))
		} else {
			counts[field] = n
		}
	}
	if len(counts) == 3 {
		if counts["normal_entry_count"]+counts["canary_entry_count"] != counts["total_entry_count"] {
			errors = append(errors, fmt.Sprintf("计数不自洽: normal(%d) + canary(%d) != total(%d)",
				counts["normal_entry_count"], counts["canary_entry_count"], counts["total_entry_count"]))
		}
	}

	if probesVal, exists := obj["probes"]; exists && probesVal != nil {
		arr, ok := probesVal.([]any)
		if !ok {
			errors = append(errors, fmt.Sprintf("probes 必须是列表，实际为 %T", probesVal))
		} else {
			probeFields := []string{"pinyin", "word", "rank", "physical_index", "byte_offset"}
			for idx, item := range arr {
				pMap, ok := item.(map[string]any)
				if !ok || pMap == nil {
					errors = append(errors, fmt.Sprintf("probes[%d] 必须是对象，实际为 %T", idx, item))
					continue
				}
				var missing []string
				for _, f := range probeFields {
					if _, exists := pMap[f]; !exists {
						missing = append(missing, f)
					}
				}
				if len(missing) > 0 {
					errors = append(errors, fmt.Sprintf("probes[%d] 缺少字段: %s", idx, strings.Join(missing, ", ")))
				}
			}
		}
	}

	return errors
}

func parseNonNegInt(v any) (int, bool) {
	switch t := v.(type) {
	case json.Number:
		s := t.String()
		if strings.ContainsAny(s, ".eE") {
			return 0, false
		}
		var n int64
		if _, err := fmt.Sscan(s, &n); err != nil || n < 0 {
			return 0, false
		}
		return int(n), true
	case float64:
		if t < 0 || t != float64(int(t)) {
			return 0, false
		}
		return int(t), true
	case int:
		if t < 0 {
			return 0, false
		}
		return t, true
	default:
		return 0, false
	}
}
