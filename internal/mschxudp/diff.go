package mschxudp

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// DiffSchemaVersion is the JSON schema version for DiffReport.
const DiffSchemaVersion = 1

// Rank-1 flip root cause constants.
const (
	FlipCauseOldWinnerRemoved  = "old_winner_removed"
	FlipCauseNewWinnerAdded    = "new_winner_added"
	FlipCauseReorderedExisting = "reordered_existing"
)

// DiffOptions configures DiffFiles and DiffEntries.
type DiffOptions struct {
	TopN          int // Max samples per category (0 = no samples, <0 = default 20)
	ShortMaxRunes int // Max rune count for short-word classification (<=0 = default 3)
}

// DefaultDiffOptions returns the standard DiffOptions.
func DefaultDiffOptions() DiffOptions {
	return DiffOptions{
		TopN:          20,
		ShortMaxRunes: 3,
	}
}

func normalizeDiffOptions(opts DiffOptions) DiffOptions {
	if opts.TopN < 0 {
		opts.TopN = 20
	}
	if opts.ShortMaxRunes <= 0 {
		opts.ShortMaxRunes = 3
	}
	return opts
}

// DiffFileSummary summarizes one side of a diff comparison.
type DiffFileSummary struct {
	Path          string `json:"path,omitempty"`
	Entries       int    `json:"entries"`
	UniqueKeys    int    `json:"unique_keys"`
	DuplicateKeys int    `json:"duplicate_keys"`
	UniquePinyins int    `json:"unique_pinyins"`
}

// DiffSummary holds entry-level set difference counts.
type DiffSummary struct {
	Retained    int `json:"retained"`
	Added       int `json:"added"`
	Removed     int `json:"removed"`
	NetDelta    int `json:"net_delta"`
	RankChanged int `json:"rank_changed"`
}

// ChurnMetrics holds percentage churn indicators.
type ChurnMetrics struct {
	ChurnPct   float64 `json:"churn_pct"`
	RemovedPct float64 `json:"removed_pct"`
	AddedPct   float64 `json:"added_pct"`
}

// Rank1FlipCauses breaks down Rank-1 winner flips by root cause.
type Rank1FlipCauses struct {
	OldWinnerRemoved  int `json:"old_winner_removed"`
	NewWinnerAdded    int `json:"new_winner_added"`
	ReorderedExisting int `json:"reordered_existing"`
}

// Rank1FlipSample describes a single pinyin whose Rank-1 winner changed.
type Rank1FlipSample struct {
	Pinyin      string `json:"pinyin"`
	OldWord     string `json:"old_word"`
	OldRank     int    `json:"old_rank"`
	NewWord     string `json:"new_word"`
	NewRank     int    `json:"new_rank"`
	Cause       string `json:"cause"`
	IsShortWord bool   `json:"is_short_word"`
}

// Rank1FlipMetrics summarizes Rank-1 winner stability across common pinyins.
type Rank1FlipMetrics struct {
	CommonPinyins  int               `json:"common_pinyins"`
	TotalFlips     int               `json:"total_flips"`
	FlipRatePct    float64           `json:"flip_rate_pct"`
	ShortWordFlips int               `json:"short_word_flips"`
	ByCause        Rank1FlipCauses   `json:"by_cause"`
	Samples        []Rank1FlipSample `json:"samples"`
}

// ReadingChangeSample describes a word whose removed pinyin(s) were replaced or
// accompanied by other pinyin(s) in the new dictionary.
type ReadingChangeSample struct {
	Word           string   `json:"word"`
	RemovedPinyins []string `json:"removed_pinyins"`
	NewPinyins     []string `json:"new_pinyins"`
}

// ReadingChangeMetrics summarizes reading changes for removed entries.
type ReadingChangeMetrics struct {
	TotalWords int                   `json:"total_words"`
	Samples    []ReadingChangeSample `json:"samples"`
}

// DiffEntrySample represents an added or removed (pinyin, word) entry.
type DiffEntrySample struct {
	Pinyin string `json:"pinyin"`
	Word   string `json:"word"`
	Rank   int    `json:"rank"`
}

// RankChangeSample represents a retained entry whose candidate rank changed.
type RankChangeSample struct {
	Pinyin  string `json:"pinyin"`
	Word    string `json:"word"`
	OldRank int    `json:"old_rank"`
	NewRank int    `json:"new_rank"`
}

// DiffSamples holds bounded, deterministically sorted samples.
type DiffSamples struct {
	Added       []DiffEntrySample  `json:"added"`
	Removed     []DiffEntrySample  `json:"removed"`
	RankChanged []RankChangeSample `json:"rank_changed"`
}

// DiffReport is the full semantic diff result (JSON Schema v1).
type DiffReport struct {
	SchemaVersion  int                  `json:"schema_version"`
	Old            DiffFileSummary      `json:"old"`
	New            DiffFileSummary      `json:"new"`
	Summary        DiffSummary          `json:"summary"`
	Churn          ChurnMetrics         `json:"churn"`
	Rank1Flips     Rank1FlipMetrics     `json:"rank1_flips"`
	ReadingChanges ReadingChangeMetrics `json:"reading_changes"`
	Samples        DiffSamples          `json:"samples"`
	GateViolations []string             `json:"gate_violations,omitempty"`
}

type diffEntryKey struct {
	pinyin string
	word   string
}

type oldEntrySlot struct {
	rank int
	seen bool
}

type winnerSlot struct {
	word string
	rank int
}

// DiffFiles parses two mschxudp .dat files in strict mode and compares them.
func DiffFiles(oldPath, newPath string, opts DiffOptions) (*DiffReport, error) {
	oldParser := NewParser()
	if _, err := oldParser.Load(oldPath, true); err != nil {
		return nil, fmt.Errorf("解析旧词库失败 (%s): %w", oldPath, err)
	}
	newParser := NewParser()
	if _, err := newParser.Load(newPath, true); err != nil {
		return nil, fmt.Errorf("解析新词库失败 (%s): %w", newPath, err)
	}
	rep := DiffEntries(oldParser.Entries, newParser.Entries, opts)
	rep.Old.Path = oldPath
	rep.New.Path = newPath
	return rep, nil
}

// DiffEntries compares two slices of DictEntry using single-map streaming
// over newEntries to keep memory bounded on 2.2M+ entry dictionaries.
func DiffEntries(oldEntries, newEntries []DictEntry, opts DiffOptions) *DiffReport {
	opts = normalizeDiffOptions(opts)

	oldMap := make(map[diffEntryKey]oldEntrySlot, len(oldEntries))
	oldWinners := make(map[string]winnerSlot, len(oldEntries)/2+1)
	oldDup := 0

	for _, e := range oldEntries {
		k := diffEntryKey{pinyin: e.Pinyin, word: e.Text}
		if _, exists := oldMap[k]; exists {
			oldDup++
			continue
		}
		oldMap[k] = oldEntrySlot{rank: e.Rank, seen: false}
		if w, ok := oldWinners[e.Pinyin]; !ok || e.Rank < w.rank {
			oldWinners[e.Pinyin] = winnerSlot{word: e.Text, rank: e.Rank}
		}
	}

	// Track only newly added keys to detect duplicates within newEntries without
	// allocating a second full map for retained entries.
	addedSet := make(map[diffEntryKey]struct{})
	newWinners := make(map[string]winnerSlot, len(oldWinners))
	newDup := 0
	retained := 0
	added := 0
	rankChanged := 0

	var addedSamples []DiffEntrySample
	var rankChangedSamples []RankChangeSample

	for _, e := range newEntries {
		k := diffEntryKey{pinyin: e.Pinyin, word: e.Text}
		if slot, inOld := oldMap[k]; inOld {
			if slot.seen {
				newDup++
				continue
			}
			slot.seen = true
			oldMap[k] = slot
			retained++
			if slot.rank != e.Rank {
				rankChanged++
				if opts.TopN > 0 {
					rankChangedSamples = append(rankChangedSamples, RankChangeSample{
						Pinyin:  e.Pinyin,
						Word:    e.Text,
						OldRank: slot.rank,
						NewRank: e.Rank,
					})
				}
			}
		} else {
			if _, dupAdded := addedSet[k]; dupAdded {
				newDup++
				continue
			}
			addedSet[k] = struct{}{}
			added++
			if opts.TopN > 0 {
				addedSamples = append(addedSamples, DiffEntrySample{
					Pinyin: e.Pinyin,
					Word:   e.Text,
					Rank:   e.Rank,
				})
			}
		}

		if w, ok := newWinners[e.Pinyin]; !ok || e.Rank < w.rank {
			newWinners[e.Pinyin] = winnerSlot{word: e.Text, rank: e.Rank}
		}
	}

	// Release addedSet before reading-change scan.
	addedSet = nil

	// Collect removed entries and their word set for targeted reading-change scan.
	removed := 0
	removedByWord := make(map[string][]string)
	var removedSamples []DiffEntrySample

	for k, slot := range oldMap {
		if slot.seen {
			continue
		}
		removed++
		removedByWord[k.word] = append(removedByWord[k.word], k.pinyin)
		if opts.TopN > 0 {
			removedSamples = append(removedSamples, DiffEntrySample{
				Pinyin: k.pinyin,
				Word:   k.word,
				Rank:   slot.rank,
			})
		}
	}

	// Rank-1 flips across common pinyins.
	commonPinyins := 0
	totalFlips := 0
	shortFlips := 0
	var causes Rank1FlipCauses
	var flipSamples []Rank1FlipSample

	for py, oldW := range oldWinners {
		newW, inNew := newWinners[py]
		if !inNew {
			continue
		}
		commonPinyins++
		if oldW.word == newW.word {
			continue
		}
		totalFlips++

		oldSlot := oldMap[diffEntryKey{pinyin: py, word: oldW.word}]
		var cause string
		if !oldSlot.seen {
			cause = FlipCauseOldWinnerRemoved
			causes.OldWinnerRemoved++
		} else if _, newInOld := oldMap[diffEntryKey{pinyin: py, word: newW.word}]; !newInOld {
			cause = FlipCauseNewWinnerAdded
			causes.NewWinnerAdded++
		} else {
			cause = FlipCauseReorderedExisting
			causes.ReorderedExisting++
		}

		isShort := utf8.RuneCountInString(oldW.word) <= opts.ShortMaxRunes ||
			utf8.RuneCountInString(newW.word) <= opts.ShortMaxRunes
		if isShort {
			shortFlips++
		}

		if opts.TopN > 0 {
			flipSamples = append(flipSamples, Rank1FlipSample{
				Pinyin:      py,
				OldWord:     oldW.word,
				OldRank:     oldW.rank,
				NewWord:     newW.word,
				NewRank:     newW.rank,
				Cause:       cause,
				IsShortWord: isShort,
			})
		}
	}

	// Targeted reading-change scan only for words that had at least one removed entry.
	var readingSamples []ReadingChangeSample
	readingTotal := 0
	if len(removedByWord) > 0 {
		newPinyinsByWord := make(map[string][]string, len(removedByWord))
		for _, e := range newEntries {
			if _, ok := removedByWord[e.Text]; ok {
				newPinyinsByWord[e.Text] = append(newPinyinsByWord[e.Text], e.Pinyin)
			}
		}
		for word, remPys := range removedByWord {
			newPys := newPinyinsByWord[word]
			if len(newPys) == 0 {
				continue
			}
			readingTotal++
			if opts.TopN > 0 {
				readingSamples = append(readingSamples, ReadingChangeSample{
					Word:           word,
					RemovedPinyins: uniqueSortedStrings(remPys),
					NewPinyins:     uniqueSortedStrings(newPys),
				})
			}
		}
	}

	// Deterministic sorting and TopN truncation.
	if opts.TopN == 0 {
		addedSamples = []DiffEntrySample{}
		removedSamples = []DiffEntrySample{}
		rankChangedSamples = []RankChangeSample{}
		flipSamples = []Rank1FlipSample{}
		readingSamples = []ReadingChangeSample{}
	} else {
		slices.SortFunc(flipSamples, func(a, b Rank1FlipSample) int {
			if a.IsShortWord != b.IsShortWord {
				if a.IsShortWord {
					return -1
				}
				return 1
			}
			if c := cmp.Compare(a.Pinyin, b.Pinyin); c != 0 {
				return c
			}
			if c := cmp.Compare(a.OldWord, b.OldWord); c != 0 {
				return c
			}
			return cmp.Compare(a.NewWord, b.NewWord)
		})
		flipSamples = truncateSlice(flipSamples, opts.TopN)

		sortEntrySamples(addedSamples)
		addedSamples = truncateSlice(addedSamples, opts.TopN)

		sortEntrySamples(removedSamples)
		removedSamples = truncateSlice(removedSamples, opts.TopN)

		slices.SortFunc(rankChangedSamples, func(a, b RankChangeSample) int {
			if c := cmp.Compare(a.NewRank, b.NewRank); c != 0 {
				return c
			}
			if c := cmp.Compare(a.OldRank, b.OldRank); c != 0 {
				return c
			}
			if c := cmp.Compare(a.Pinyin, b.Pinyin); c != 0 {
				return c
			}
			return cmp.Compare(a.Word, b.Word)
		})
		rankChangedSamples = truncateSlice(rankChangedSamples, opts.TopN)

		slices.SortFunc(readingSamples, func(a, b ReadingChangeSample) int {
			return cmp.Compare(a.Word, b.Word)
		})
		readingSamples = truncateSlice(readingSamples, opts.TopN)
	}

	if addedSamples == nil {
		addedSamples = []DiffEntrySample{}
	}
	if removedSamples == nil {
		removedSamples = []DiffEntrySample{}
	}
	if rankChangedSamples == nil {
		rankChangedSamples = []RankChangeSample{}
	}
	if flipSamples == nil {
		flipSamples = []Rank1FlipSample{}
	}
	if readingSamples == nil {
		readingSamples = []ReadingChangeSample{}
	}

	oldUnique := len(oldMap)
	newUnique := retained + added

	var churnPct, removedPct, addedPct, flipRatePct float64
	if oldUnique+newUnique > 0 {
		churnPct = float64(added+removed) / float64(oldUnique+newUnique) * 100.0
	}
	if oldUnique > 0 {
		removedPct = float64(removed) / float64(oldUnique) * 100.0
	}
	if newUnique > 0 {
		addedPct = float64(added) / float64(newUnique) * 100.0
	}
	if commonPinyins > 0 {
		flipRatePct = float64(totalFlips) / float64(commonPinyins) * 100.0
	}

	return &DiffReport{
		SchemaVersion: DiffSchemaVersion,
		Old: DiffFileSummary{
			Entries:       len(oldEntries),
			UniqueKeys:    oldUnique,
			DuplicateKeys: oldDup,
			UniquePinyins: len(oldWinners),
		},
		New: DiffFileSummary{
			Entries:       len(newEntries),
			UniqueKeys:    newUnique,
			DuplicateKeys: newDup,
			UniquePinyins: len(newWinners),
		},
		Summary: DiffSummary{
			Retained:    retained,
			Added:       added,
			Removed:     removed,
			NetDelta:    newUnique - oldUnique,
			RankChanged: rankChanged,
		},
		Churn: ChurnMetrics{
			ChurnPct:   churnPct,
			RemovedPct: removedPct,
			AddedPct:   addedPct,
		},
		Rank1Flips: Rank1FlipMetrics{
			CommonPinyins:  commonPinyins,
			TotalFlips:     totalFlips,
			FlipRatePct:    flipRatePct,
			ShortWordFlips: shortFlips,
			ByCause:        causes,
			Samples:        flipSamples,
		},
		ReadingChanges: ReadingChangeMetrics{
			TotalWords: readingTotal,
			Samples:    readingSamples,
		},
		Samples: DiffSamples{
			Added:       addedSamples,
			Removed:     removedSamples,
			RankChanged: rankChangedSamples,
		},
	}
}

func sortEntrySamples(s []DiffEntrySample) {
	slices.SortFunc(s, func(a, b DiffEntrySample) int {
		if c := cmp.Compare(a.Rank, b.Rank); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Pinyin, b.Pinyin); c != 0 {
			return c
		}
		return cmp.Compare(a.Word, b.Word)
	})
}

func truncateSlice[T any](s []T, n int) []T {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func uniqueSortedStrings(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	cp := slices.Clone(items)
	slices.Sort(cp)
	return slices.Compact(cp)
}

// DiffGateThresholds configures optional regression gates. Negative values disable checks.
type DiffGateThresholds struct {
	MaxChurnPct    float64
	MaxRank1Flips  int
	MaxShortFlips  int
}

// EvaluateGates checks enabled thresholds and populates r.GateViolations.
// It returns true if at least one gate was enabled.
func (r *DiffReport) EvaluateGates(th DiffGateThresholds) bool {
	enabled := false
	r.GateViolations = nil

	if th.MaxChurnPct >= 0 {
		enabled = true
		if r.Churn.ChurnPct > th.MaxChurnPct {
			r.GateViolations = append(r.GateViolations,
				fmt.Sprintf("churn_pct %.2f%% > max %.2f%%", r.Churn.ChurnPct, th.MaxChurnPct))
		}
	}
	if th.MaxRank1Flips >= 0 {
		enabled = true
		if r.Rank1Flips.TotalFlips > th.MaxRank1Flips {
			r.GateViolations = append(r.GateViolations,
				fmt.Sprintf("rank1_flips %d > max %d", r.Rank1Flips.TotalFlips, th.MaxRank1Flips))
		}
	}
	if th.MaxShortFlips >= 0 {
		enabled = true
		if r.Rank1Flips.ShortWordFlips > th.MaxShortFlips {
			r.GateViolations = append(r.GateViolations,
				fmt.Sprintf("short_word_flips %d > max %d", r.Rank1Flips.ShortWordFlips, th.MaxShortFlips))
		}
	}
	return enabled
}

// FormatText formats the DiffReport as a human-readable multi-section report.
func (r *DiffReport) FormatText(gateEnabled bool) string {
	var sb strings.Builder

	oldLabel := r.Old.Path
	if oldLabel == "" {
		oldLabel = "<memory>"
	}
	newLabel := r.New.Path
	if newLabel == "" {
		newLabel = "<memory>"
	}

	fmt.Fprintf(&sb, "Old: %s (entries=%d, unique=%d, dup=%d, pinyins=%d)\n",
		oldLabel, r.Old.Entries, r.Old.UniqueKeys, r.Old.DuplicateKeys, r.Old.UniquePinyins)
	fmt.Fprintf(&sb, "New: %s (entries=%d, unique=%d, dup=%d, pinyins=%d)\n",
		newLabel, r.New.Entries, r.New.UniqueKeys, r.New.DuplicateKeys, r.New.UniquePinyins)

	sb.WriteString("\n[ENTRIES & CHURN]\n")
	fmt.Fprintf(&sb, "  retained=%d, added=%d, removed=%d, net_delta=%+d, rank_changed=%d\n",
		r.Summary.Retained, r.Summary.Added, r.Summary.Removed, r.Summary.NetDelta, r.Summary.RankChanged)
	fmt.Fprintf(&sb, "  churn_pct=%.2f%%, removed_pct=%.2f%%, added_pct=%.2f%%\n",
		r.Churn.ChurnPct, r.Churn.RemovedPct, r.Churn.AddedPct)

	if len(r.Samples.Added) > 0 {
		fmt.Fprintf(&sb, "  added samples (%d):\n", len(r.Samples.Added))
		for _, s := range r.Samples.Added {
			fmt.Fprintf(&sb, "    + [%s] %s (rank=%d)\n", s.Pinyin, s.Word, s.Rank)
		}
	}
	if len(r.Samples.Removed) > 0 {
		fmt.Fprintf(&sb, "  removed samples (%d):\n", len(r.Samples.Removed))
		for _, s := range r.Samples.Removed {
			fmt.Fprintf(&sb, "    - [%s] %s (rank=%d)\n", s.Pinyin, s.Word, s.Rank)
		}
	}
	if len(r.Samples.RankChanged) > 0 {
		fmt.Fprintf(&sb, "  rank_changed samples (%d):\n", len(r.Samples.RankChanged))
		for _, s := range r.Samples.RankChanged {
			fmt.Fprintf(&sb, "    ~ [%s] %s (rank %d -> %d)\n", s.Pinyin, s.Word, s.OldRank, s.NewRank)
		}
	}

	sb.WriteString("\n[RANK-1 FLIPS]\n")
	fmt.Fprintf(&sb, "  common_pinyins=%d, total_flips=%d (%.2f%%), short_word_flips=%d\n",
		r.Rank1Flips.CommonPinyins, r.Rank1Flips.TotalFlips, r.Rank1Flips.FlipRatePct, r.Rank1Flips.ShortWordFlips)
	fmt.Fprintf(&sb, "  by_cause: old_winner_removed=%d, new_winner_added=%d, reordered_existing=%d\n",
		r.Rank1Flips.ByCause.OldWinnerRemoved, r.Rank1Flips.ByCause.NewWinnerAdded, r.Rank1Flips.ByCause.ReorderedExisting)
	if len(r.Rank1Flips.Samples) > 0 {
		fmt.Fprintf(&sb, "  samples (%d):\n", len(r.Rank1Flips.Samples))
		for _, s := range r.Rank1Flips.Samples {
			tag := ""
			if s.IsShortWord {
				tag = " [SHORT]"
			}
			fmt.Fprintf(&sb, "    * [%s] %s(r%d) -> %s(r%d) [%s]%s\n",
				s.Pinyin, s.OldWord, s.OldRank, s.NewWord, s.NewRank, s.Cause, tag)
		}
	}

	sb.WriteString("\n[READING CHANGES]\n")
	fmt.Fprintf(&sb, "  total_words=%d\n", r.ReadingChanges.TotalWords)
	if len(r.ReadingChanges.Samples) > 0 {
		fmt.Fprintf(&sb, "  samples (%d):\n", len(r.ReadingChanges.Samples))
		for _, s := range r.ReadingChanges.Samples {
			fmt.Fprintf(&sb, "    ? %s: removed=%v new=%v\n",
				s.Word, s.RemovedPinyins, s.NewPinyins)
		}
	}

	if gateEnabled {
		if len(r.GateViolations) == 0 {
			sb.WriteString("\n[GATE] PASS\n")
		} else {
			fmt.Fprintf(&sb, "\n[GATE] FAIL: %s\n", strings.Join(r.GateViolations, "; "))
		}
	}

	return sb.String()
}
