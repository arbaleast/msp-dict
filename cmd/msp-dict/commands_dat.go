// DAT build, validation, canary, diff and patch commands.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
	"github.com/arbaleast/msp-dict/internal/profile"
)

func cmdBuild(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	output := fs.String("o", "", "输出 .dat 文件")
	outputLong := fs.String("output", "", "输出 .dat 文件")
	profileName := fs.String("profile", "", "三档发布策略 (lite/standard/full)")
	limitFlag := fs.Int("limit", -1, "最多写入多少条")
	minFreqFlag := fs.Int("min-freq", -1, "最低词频")
	maxWordChars := fs.Int("max-word-chars", -1, "词条最大 UTF-16 单元")
	excludeSingle := fs.Bool("exclude-single", false, "剔除单字词")
	timestamp := fs.Int64("timestamp", 0, "Unix 时间戳")
	withCanary := fs.Bool("with-canary", false, "注入诊断探针并生成 manifest")
	var canaryPinyins, canaryWords stringSliceFlag
	fs.Var(&canaryPinyins, "canary-pinyin", "自定义探针拼音")
	fs.Var(&canaryWords, "canary-word", "自定义探针词条")
	manifestPath := fs.String("manifest", "", "Canary manifest 输出路径")
	rankMode := fs.String("rank-mode", "frequency", "排序模式: frequency|position")
	vAlias := fs.Bool("v-alias", false, "为 ju/qu/xu/yu 额外生成 jv/qv/xv/yv 别名（默认关闭）")
	maxTotalEntries := fs.Int("max-total-entries", -1, "别名模式打包预算上界（仅 --v-alias 时生效；<0=用 profile 值，0=禁用）")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "用法: msp-dict build <input.txt> [-o output.dat] [--profile lite|standard|full]")
		return 2
	}
	inputFile := fs.Arg(0)

	var prof *profile.Profile
	if *profileName != "" {
		p, err := profile.Get(*profileName)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		prof = &p
	}

	var limitPtr *int
	if *limitFlag >= 0 {
		limitPtr = limitFlag
	} else if prof != nil && prof.Limit > 0 {
		l := prof.Limit
		limitPtr = &l
	}

	var minFreqPtr *int
	if *minFreqFlag >= 0 {
		minFreqPtr = minFreqFlag
	} else if prof != nil {
		m := prof.MinFreq
		minFreqPtr = &m
	}

	var maxWordPtr *int
	if *maxWordChars >= 0 {
		maxWordPtr = maxWordChars
	} else if prof != nil {
		m := prof.MaxWordUnits
		maxWordPtr = &m
	}

	exclSingle := *excludeSingle
	if prof != nil && !*excludeSingle {
		exclSingle = prof.ExcludeSingle
	}

	maxTotal := *maxTotalEntries
	if maxTotal < 0 {
		maxTotal = 0
		if prof != nil {
			maxTotal = prof.MaxTotalEntries
		}
	}

	var probes []mschxudp.CanaryProbe
	if *withCanary {
		var err error
		probes, err = mschxudp.ResolveProbes(canaryPinyins, canaryWords)
		if err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 2
		}
		if limitPtr != nil {
			adj := *limitPtr - len(probes)
			if adj < 0 {
				adj = 0
			}
			limitPtr = &adj
		}
		// Canary probes are appended via AddWord outside selection; deduct them
		// from the packing budget so total entries stay <= MaxTotalEntries.
		if maxTotal > 0 {
			maxTotal -= len(probes)
			if maxTotal < 0 {
				maxTotal = 0
			}
		}
	}

	b, err := mschxudp.NewBuilder(*timestamp, mschxudp.RankMode(*rankMode))
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 2
	}
	b.AliasV = *vAlias || (prof != nil && prof.AliasV)

	var extRatioPtr *float64
	extMax, extMin := 6, 2
	if prof != nil {
		if prof.ExtendedRatio > 0 {
			r := prof.ExtendedRatio
			extRatioPtr = &r
		}
		extMax = prof.ExtendedMaxWordUnits
		extMin = prof.ExtendedMinWordUnits
	}

	selected, err := b.AddFromTextFile(inputFile, mschxudp.TextFilterOptions{
		MinFreq:              minFreqPtr,
		ExcludeSingle:        exclSingle,
		MaxWordUnits:         maxWordPtr,
		Limit:                limitPtr,
		ExtendedRatio:        extRatioPtr,
		ExtendedMaxWordUnits: extMax,
		ExtendedMinWordUnits: extMin,
		MaxTotalEntries:      maxTotal,
	})
	if err != nil {
		fmt.Fprintf(stderr, "读取失败: %v\n", err)
		return 1
	}

	for _, pr := range probes {
		b.AddWord(pr.Word, pr.Pinyin, mschxudp.CanarySourceRank, "base")
	}

	outPath := *output
	if *outputLong != "" {
		outPath = *outputLong
	}
	if outPath == "" {
		ext := filepath.Ext(inputFile)
		outPath = strings.TrimSuffix(inputFile, ext) + ".dat"
	}

	data, err := b.BuildChecked()
	if err != nil {
		fmt.Fprintf(stderr, "构建失败: %v\n", err)
		return 1
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		fmt.Fprintf(stderr, "写入失败: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "构建完成:")
	fmt.Fprintf(stdout, "  输入文件: %s\n", inputFile)
	fmt.Fprintf(stdout, "  输出文件: %s (%.2f MB)\n", outPath, float64(len(data))/1024/1024)
	if prof != nil {
		fmt.Fprintf(stdout, "  策略: %s\n", prof.Describe())
	}
	fmt.Fprintf(stdout, "  读取词条: %d\n", selected)
	fmt.Fprintf(stdout, "  写入词条: %d\n", b.Stats.Accepted)
	fmt.Fprintf(stdout, "  清洗统计: %s\n", b.Stats.Summary())

	if len(probes) > 0 {
		mPath := *manifestPath
		if mPath == "" {
			mPath = strings.TrimSuffix(outPath, filepath.Ext(outPath)) + ".json"
		}
		located := mschxudp.LocateProbes(data, probes)
		ts := *timestamp
		if ts == 0 {
			ts = time.Now().Unix()
		}
		manifest := mschxudp.BuildManifest(
			func() string {
				if prof != nil {
					return prof.Name
				}
				return "custom"
			}(),
			outPath,
			data,
			selected,
			located,
			time.Unix(ts, 0).Format(time.RFC3339),
		)
		if err := mschxudp.WriteManifest(mPath, manifest); err != nil {
			fmt.Fprintf(stderr, "写入 manifest 失败: %v\n", err)
			return 1
		}
		missing := 0
		for _, item := range located {
			if idx, off, rank, ok := item.Location(); ok {
				fmt.Fprintf(stdout, "    ✅ %s → %s  物理索引 %d, 偏移 0x%X, 候选位 %d\n",
					item.Pinyin, item.Word, idx, off, rank)
			} else {
				fmt.Fprintf(stdout, "    ❌ %s → %s 未写入文件！\n", item.Pinyin, item.Word)
				missing++
			}
		}
		if missing > 0 {
			return 1
		}
	}
	return 0
}

func cmdValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "输出 JSON 报告")
	samples := fs.Int("n", 5, "每类问题展示样本数")
	strict := fs.Bool("strict", false, "严格模式（将告警也视为失败）")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "用法: msp-dict validate <file.dat> [--json] [--strict]")
		return 2
	}
	rep := mschxudp.NewDatValidator(mschxudp.UseCurrentTime).Validate(fs.Arg(0))
	if *asJSON {
		b, err := mschxudp.MarshalJSONIndent(rep.ToJSONMap())
		if err != nil {
			fmt.Fprintf(stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
		fmt.Fprint(stdout, string(b))
	} else {
		fmt.Fprintln(stdout, rep.FormatText(*samples))
	}
	if code := rep.ExitCode(); code != 0 {
		return code
	}
	if *strict && len(rep.Issues) > 0 {
		return 4
	}
	return 0
}

func cmdCheckCanary(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check-canary", flag.ContinueOnError)
	fs.SetOutput(stderr)
	manifest := fs.String("manifest", "", "manifest JSON 路径")
	asJSON := fs.Bool("json", false, "输出 JSON 报告")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 || *manifest == "" {
		fmt.Fprintln(stderr, "用法: msp-dict check-canary <file.dat> --manifest <file.json> [--json]")
		return 2
	}
	rep := mschxudp.NewCanaryChecker(mschxudp.UseCurrentTime).Check(fs.Arg(0), *manifest)
	if *asJSON {
		b, err := mschxudp.MarshalJSONIndent(rep.ToJSONMap())
		if err != nil {
			fmt.Fprintf(stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
		fmt.Fprint(stdout, string(b))
	} else {
		fmt.Fprintln(stdout, rep.FormatText())
	}
	return rep.ExitCode()
}

func cmdDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "输出 JSON 报告 (Schema v1)")
	topN := fs.Int("top", 20, "每类样例最大输出条数 (0=仅汇总)")
	shortMaxRunes := fs.Int("short-max-runes", 3, "短词最大汉字数")
	maxChurnPct := fs.Float64("max-churn-pct", -1, "换血率门禁上限百分比 (<0 禁用)")
	maxRank1Flips := fs.Int("max-rank1-flips", -1, "Rank-1 首位漂移总数门禁上限 (<0 禁用)")
	maxShortFlips := fs.Int("max-short-flips", -1, "短词 Rank-1 首位漂移门禁上限 (<0 禁用)")

	if err := parseMixedFlags(fs, args); err != nil {
		if strings.HasPrefix(err.Error(), "flag needs an argument:") {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(stderr, "用法: msp-dict diff <old.dat> <new.dat> [--json] [--top N] [--short-max-runes N] [--max-churn-pct P] [--max-rank1-flips N] [--max-short-flips N]")
		return 1
	}
	if *topN < 0 {
		fmt.Fprintf(stderr, "错误: --top 不能为负数 (%d)\n", *topN)
		return 1
	}
	if *shortMaxRunes <= 0 {
		fmt.Fprintf(stderr, "错误: --short-max-runes 必须大于 0 (%d)\n", *shortMaxRunes)
		return 1
	}

	rep, err := mschxudp.DiffFiles(fs.Arg(0), fs.Arg(1), mschxudp.DiffOptions{
		TopN:          *topN,
		ShortMaxRunes: *shortMaxRunes,
	})
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}

	gateEnabled := rep.EvaluateGates(mschxudp.DiffGateThresholds{
		MaxChurnPct:   *maxChurnPct,
		MaxRank1Flips: *maxRank1Flips,
		MaxShortFlips: *maxShortFlips,
	})

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprint(stdout, rep.FormatText(gateEnabled))
	}

	if len(rep.GateViolations) > 0 {
		return 2
	}
	return 0
}

func cmdPatch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("patch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outShort := fs.String("o", "", "输出 .dat 文件路径")
	outLong := fs.String("output", "", "输出 .dat 文件路径")
	var addFiles stringSliceFlag
	var dropFiles stringSliceFlag
	fs.Var(&addFiles, "add", "个人置顶/补充词表路径（可重复）")
	fs.Var(&dropFiles, "drop", "黑名单剔除词表路径（可重复）")
	pinRank := fs.Int("pin-rank", 1, "默认置顶 Rank (1..255)")
	demoteExisting := fs.Bool("demote-existing", true, "同拼音竞争词条顺延降级")
	strict := fs.Bool("strict", false, "严格模式（规则非法行报错退出）")
	dryRun := fs.Bool("dry-run", false, "仅在内存中执行并输出报告，不写文件")
	force := fs.Bool("force", false, "允许覆盖基准文件")
	asJSON := fs.Bool("json", false, "输出 JSON 报告 (Schema v1)")

	if err := parseMixedFlags(fs, args); err != nil {
		if strings.HasPrefix(err.Error(), "flag needs an argument:") {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "用法: msp-dict patch <base.dat> -o <out.dat> [--add FILE ...] [--drop FILE ...] [--pin-rank N] [--demote-existing] [--strict] [--dry-run] [--force] [--json]")
		return 1
	}

	outPath := *outShort
	if *outLong != "" {
		outPath = *outLong
	}

	rep, err := mschxudp.PatchFile(mschxudp.PatchOptions{
		BasePath:       fs.Arg(0),
		OutputPath:     outPath,
		AddFiles:       addFiles,
		DropFiles:      dropFiles,
		PinRank:        *pinRank,
		DemoteExisting: *demoteExisting,
		Strict:         *strict,
		DryRun:         *dryRun,
		Force:          *force,
	})
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprint(stdout, rep.FormatText())
	}
	return 0
}
