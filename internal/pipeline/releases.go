package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
	"github.com/arbaleast/msp-dict/internal/profile"
)

// ReleaseOptions configures BuildReleases.
type ReleaseOptions struct {
	Input       string
	OutputDir   string
	Profiles    []string
	SummaryPath string
	Timestamp   int64
	WithCanary  bool
	CanaryOnly  bool
	NoValidate  bool
	VAlias      bool
	FileSuffix  string // appended to DAT filenames, e.g. "-valias"; empty for mainline
}

// ReleaseRecord captures per-profile build & validation output for build_summary.json.
type ReleaseRecord struct {
	Profile       string              `json:"profile"`
	Label         string              `json:"label"`
	Source        string              `json:"source"`
	File          string              `json:"file"`
	Selected      int                 `json:"selected"`
	Entries       int                 `json:"entries"`
	EntriesParsed int                 `json:"entries_parsed"`
	SizeBytes     int64               `json:"size_bytes"`
	SizeMB        float64             `json:"size_mb"`
	Build         mschxudp.BuildStats `json:"build"`
	Validation    *ValidationSummary  `json:"validation,omitempty"`
}

// ValidationSummary is embedded in ReleaseRecord.
type ValidationSummary struct {
	ExitCode int              `json:"exit_code"`
	Verdict  string           `json:"verdict"`
	Issues   []mschxudp.Issue `json:"issues"`
}

// BuildReleases builds tiered DAT files, msp_win10.dat copy, optional canary DATs, and build_summary.json.
func BuildReleases(opts ReleaseOptions) error {
	if opts.Input == "" {
		opts.Input = filepath.Join(".tmp", "msp_full.txt")
	}
	if opts.OutputDir == "" {
		opts.OutputDir = filepath.Join(".tmp", "dist")
	}
	if len(opts.Profiles) == 0 {
		opts.Profiles = profile.Names()
	}
	if opts.SummaryPath == "" {
		opts.SummaryPath = filepath.Join(opts.OutputDir, "build_summary.json")
	}
	if opts.Timestamp == 0 {
		opts.Timestamp = time.Now().Unix()
	}
	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(opts.SummaryPath), 0o755); err != nil {
		return err
	}
	// Canary is only defined for lite/standard; full has no cap and no probe reservation.
	if opts.WithCanary {
		for _, name := range opts.Profiles {
			if name == "full" {
				return fmt.Errorf("full 档不支持 Canary（探针预留依赖档位上限）")
			}
		}
	}

	var records []ReleaseRecord
	if !opts.CanaryOnly {
		for _, name := range opts.Profiles {
			rec, err := buildOneRelease(releaseBuildOptions{
				profileName: name, source: opts.Input, outputDir: opts.OutputDir,
				timestamp: opts.Timestamp, validate: !opts.NoValidate,
				vAlias: opts.VAlias, fileSuffix: opts.FileSuffix,
			})
			if err != nil {
				return err
			}
			if rec.Entries != rec.EntriesParsed {
				return fmt.Errorf("词条计数漂移 (%s): build=%d parsed=%d", rec.File, rec.Entries, rec.EntriesParsed)
			}
			if rec.Validation != nil && rec.Validation.ExitCode != 0 {
				return fmt.Errorf("校验失败 (%s): exit=%d", rec.File, rec.Validation.ExitCode)
			}
			records = append(records, rec)
		}
	}

	if opts.WithCanary {
		for _, name := range opts.Profiles {
			if err := buildCanaryRelease(canaryBuildOptions{
				profileName: name, source: opts.Input, outputDir: opts.OutputDir,
				timestamp: opts.Timestamp, vAlias: opts.VAlias, fileSuffix: opts.FileSuffix,
			}); err != nil {
				return err
			}
		}
	}

	summary := map[string]any{
		"generated_at": time.Unix(opts.Timestamp, 0).UTC().Format(time.RFC3339),
		"timestamp":    opts.Timestamp,
		"source":       opts.Input,
		"profiles":     records,
	}
	b, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return writeFileAtomic(opts.SummaryPath, b, 0o644)
}

type releaseBuildOptions struct {
	profileName string
	source      string
	outputDir   string
	timestamp   int64
	validate    bool
	vAlias      bool
	fileSuffix  string
}

func buildOneRelease(opts releaseBuildOptions) (ReleaseRecord, error) {
	profileName, source, outputDir := opts.profileName, opts.source, opts.outputDir
	timestamp, validate, vAlias := opts.timestamp, opts.validate, opts.vAlias
	fileSuffix := opts.fileSuffix
	prof, err := profile.Get(profileName)
	if err != nil {
		return ReleaseRecord{}, err
	}
	b, err := mschxudp.NewBuilder(timestamp, mschxudp.RankModeFrequency)
	if err != nil {
		return ReleaseRecord{}, err
	}
	b.AliasV = vAlias || prof.AliasV
	var limitPtr *int
	if prof.Limit > 0 {
		l := prof.Limit
		limitPtr = &l
	}
	var extRatioPtr *float64
	if prof.ExtendedRatio > 0 {
		r := prof.ExtendedRatio
		extRatioPtr = &r
	}
	maxWord := prof.MaxWordUnits
	minFreq := prof.MinFreq
	selected, err := b.AddFromTextFile(source, mschxudp.TextFilterOptions{
		MinFreq:              &minFreq,
		ExcludeSingle:        prof.ExcludeSingle,
		MaxWordUnits:         &maxWord,
		Limit:                limitPtr,
		ExtendedRatio:        extRatioPtr,
		ExtendedMaxWordUnits: prof.ExtendedMaxWordUnits,
		ExtendedMinWordUnits: prof.ExtendedMinWordUnits,
		MaxTotalEntries:      prof.MaxTotalEntries,
	})
	if err != nil {
		return ReleaseRecord{}, err
	}

	outPath := filepath.Join(outputDir, fmt.Sprintf("msp_%s%s.dat", prof.Name, fileSuffix))
	data, err := b.BuildChecked()
	if err != nil {
		return ReleaseRecord{}, err
	}
	if err := writeFileAtomic(outPath, data, 0o644); err != nil {
		return ReleaseRecord{}, err
	}

	p := mschxudp.NewParser()
	parsedCount, err := p.Load(outPath, false)
	if err != nil {
		return ReleaseRecord{}, err
	}
	info, err := os.Stat(outPath)
	if err != nil {
		return ReleaseRecord{}, err
	}
	sizeBytes := info.Size()

	rec := ReleaseRecord{
		Profile:       prof.Name,
		Label:         prof.Label,
		Source:        source,
		File:          filepath.Base(outPath),
		Selected:      selected,
		Entries:       b.Stats.Accepted,
		EntriesParsed: parsedCount,
		SizeBytes:     sizeBytes,
		SizeMB:        float64(int(float64(sizeBytes)/1024/1024*100+0.5)) / 100,
		Build:         b.Stats,
	}

	if validate {
		vr := mschxudp.NewDatValidator(timestamp).Validate(outPath)
		rec.Validation = &ValidationSummary{
			ExitCode: vr.ExitCode(),
			Verdict:  vr.Verdict(),
			Issues:   vr.Issues,
		}
	}
	return rec, nil
}

type canaryBuildOptions struct {
	profileName string
	source      string
	outputDir   string
	timestamp   int64
	vAlias      bool
	fileSuffix  string
}

func buildCanaryRelease(opts canaryBuildOptions) error {
	profileName, source, outputDir := opts.profileName, opts.source, opts.outputDir
	timestamp, vAlias := opts.timestamp, opts.vAlias
	fileSuffix := opts.fileSuffix
	prof, err := profile.Get(profileName)
	if err != nil {
		return err
	}
	probes, err := mschxudp.ResolveProbes(nil, nil)
	if err != nil {
		return err
	}
	b, err := mschxudp.NewBuilder(timestamp, mschxudp.RankModeFrequency)
	if err != nil {
		return err
	}
	b.AliasV = vAlias || prof.AliasV

	var limitPtr *int
	if prof.Limit > 0 {
		l := prof.Limit - len(probes)
		if l < 0 {
			l = 0
		}
		limitPtr = &l
	}
	var extRatioPtr *float64
	if prof.ExtendedRatio > 0 {
		r := prof.ExtendedRatio
		extRatioPtr = &r
	}
	maxWord := prof.MaxWordUnits
	minFreq := prof.MinFreq
	// Canary appends len(probes) entries via AddWord outside the budget; deduct
	// them from MaxTotalEntries so probes never push the total past the cap.
	maxTotal := prof.MaxTotalEntries
	if maxTotal > 0 {
		maxTotal -= len(probes)
		if maxTotal < 0 {
			maxTotal = 0
		}
	}
	selected, err := b.AddFromTextFile(source, mschxudp.TextFilterOptions{
		MinFreq:              &minFreq,
		ExcludeSingle:        prof.ExcludeSingle,
		MaxWordUnits:         &maxWord,
		Limit:                limitPtr,
		ExtendedRatio:        extRatioPtr,
		ExtendedMaxWordUnits: prof.ExtendedMaxWordUnits,
		ExtendedMinWordUnits: prof.ExtendedMinWordUnits,
		MaxTotalEntries:      maxTotal,
	})
	if err != nil {
		return err
	}

	for _, pr := range probes {
		b.AddWord(pr.Word, pr.Pinyin, mschxudp.CanarySourceRank, "base")
	}

	datPath := filepath.Join(outputDir, fmt.Sprintf("msp_%s%s_canary.dat", prof.Name, fileSuffix))
	manifestPath := filepath.Join(outputDir, fmt.Sprintf("msp_%s%s_canary.json", prof.Name, fileSuffix))
	data, err := b.BuildChecked()
	if err != nil {
		return err
	}
	if err := writeFileAtomic(datPath, data, 0o644); err != nil {
		return err
	}

	located := mschxudp.LocateProbes(data, probes)
	manifest := mschxudp.BuildManifest(
		prof.Name,
		datPath,
		data,
		selected,
		located,
		time.Unix(timestamp, 0).Format(time.RFC3339),
	)
	if err := mschxudp.WriteManifest(manifestPath, manifest); err != nil {
		return err
	}

	rep := mschxudp.NewCanaryChecker(timestamp).Check(datPath, manifestPath)
	if !rep.OK() {
		return fmt.Errorf("Canary 校验失败 (%s): %s", datPath, rep.Verdict())
	}
	return nil
}
