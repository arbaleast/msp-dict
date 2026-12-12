// Command msp-dict is the unified Go CLI for building, validating, editing,
// converting, releasing, and crawling Windows Microsoft Pinyin (mschxudp) dictionaries.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/arbaleast/msp-dict/internal/crawler"
	"github.com/arbaleast/msp-dict/internal/crawler/fetchers"
	"github.com/arbaleast/msp-dict/internal/mschxudp"
	"github.com/arbaleast/msp-dict/internal/pipeline"
	"github.com/arbaleast/msp-dict/internal/profile"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(cliArgs []string) int {
	if len(cliArgs) < 1 {
		printUsage()
		return 0
	}

	cmd := cliArgs[0]
	args := cliArgs[1:]

	switch cmd {
	case "-h", "--help", "help":
		printUsage()
		return 0
	case "parse":
		return cmdParse(args)
	case "export":
		return cmdExport(args)
	case "import":
		return cmdImport(args)
	case "convert":
		return cmdConvert(args)
	case "add":
		return cmdAdd(args)
	case "remove":
		return cmdRemove(args)
	case "stats":
		return cmdStats(args)
	case "build":
		return cmdBuild(args)
	case "validate":
		return cmdValidate(args)
	case "check-canary":
		return cmdCheckCanary(args)
	case "diff":
		return cmdDiff(args)
	case "patch":
		return cmdPatch(args)
	case "download":
		return cmdDownload(args)
	case "merge":
		return cmdMerge(args)
	case "build-releases":
		return cmdBuildReleases(args)
	case "update-readme":
		return cmdUpdateReadme(args)
	case "gen-release-notes":
		return cmdGenReleaseNotes(args)
	case "make-scale-samples":
		return cmdMakeScaleSamples(args)
	case "crawl":
		return cmdCrawl(args)
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", cmd)
		printUsage()
		return 2
	}
}

func printUsage() {
	fmt.Print(`微软拼音词库管理工具 (mschxudp 格式, Go 版)

用法:
  msp-dict <command> [options]

核心命令:
  parse               解析词库并显示统计信息
  export              导出词库为 TXT/CSV/JSON
  import              批量导入词条 (TXT/CSV/Rime)
  convert             格式转换 (rime/msp)
  add                 添加单个词条
  remove              删除单个词条
  stats               显示统计信息
  build               从文本构建 mschxudp 词库 (支持 lite/standard/full 三档及 canary)
  validate            校验 DAT 文件是否可被 Windows 导入 (0=通过, 2=格式, 3=损坏, 4=内容)
  check-canary        核对 Canary 词库与其 manifest (STRUCT/CANARY/MANIFEST/WINDOWS)
  diff                语义对比两版 DAT 词库并支持回归门禁 (0=通过, 1=错误, 2=门禁超限)
  patch               基于规则叠加个人置顶词条与黑名单剔除 (0=成功, 1=错误)

发布流水线命令:
  download            下载 rime-ice/rime-frost 与扩展源到 .cache/
  merge               合并基础源与扩展源生成 msp_full.txt
  build-releases      构建三档发布词库与 build_summary.json
  update-readme       根据 DAT 回读更新 README.md 统计块
  gen-release-notes   生成 release_notes.md
  make-scale-samples  生成压测规模样本

爬虫与细胞词库:
  crawl               在线词库抓取、更新 DAT 与 .scel 解析 (msp-dict crawl --help)
`)
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// parseMixedFlags allows flags to appear before or after positional arguments,
// matching Python argparse behavior.
func parseMixedFlags(fs *flag.FlagSet, args []string) error {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if f := fs.Lookup(name); f != nil {
					if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						if i+1 >= len(args) {
							return fmt.Errorf("flag needs an argument: %s", a)
						}
						i++
						flags = append(flags, args[i])
					}
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) > 0 {
		flags = append(flags, "--")
		flags = append(flags, pos...)
	}
	return fs.Parse(flags)
}

func cmdParse(args []string) int {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	verbose := fs.Bool("v", false, "详细输出")
	verboseLong := fs.Bool("verbose", false, "详细输出")
	list := fs.Bool("l", false, "列出词条")
	listLong := fs.Bool("list", false, "列出词条")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict parse <file.dat> [-v] [-l]")
		return 2
	}
	file := fs.Arg(0)
	p := mschxudp.NewParser()
	count, err := p.Load(file, false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 1
	}

	fmt.Printf("文件: %s\n", file)
	fmt.Printf("文件大小: %d 字节\n", p.GetFileSize())
	fmt.Printf("词条数量: %d\n", count)
	if p.InvalidEntries > 0 {
		fmt.Printf("⚠️  无法解析的词条: %d\n", p.InvalidEntries)
	}
	for i, w := range p.Warnings {
		if i >= 5 {
			break
		}
		fmt.Printf("⚠️  %s\n", w)
	}
	if *verbose || *verboseLong {
		ed := mschxudp.NewEditor()
		ed.Parser = p
		st := ed.GetStats()
		fmt.Printf("\n统计:\n")
		fmt.Printf("  平均长度: %.2f\n", st.AvgLength)
		fmt.Printf("  单字词: %d\n", st.SingleChar)
		fmt.Printf("  双字词: %d\n", st.DoubleChar)
		fmt.Printf("  三字词: %d\n", st.TripleChar)
		fmt.Printf("  四字词: %d\n", st.QuadChar)
		fmt.Printf("  四字以上: %d\n", st.Longer)
	}
	if *list || *listLong {
		limit := len(p.Entries)
		if limit > 20 {
			limit = 20
		}
		fmt.Printf("\n词条列表 (前 %d 条):\n", limit)
		for i := 0; i < limit; i++ {
			e := p.Entries[i]
			fmt.Printf("  %d. %s  [%s]\n", i+1, e.Text, e.Pinyin)
		}
	}
	return 0
}

func cmdExport(args []string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	out := fs.String("o", "dict.txt", "输出文件")
	outLong := fs.String("output", "", "输出文件")
	fmtFlag := fs.String("f", "txt", "输出格式 (txt/csv/json)")
	fmtLong := fs.String("format", "", "输出格式")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict export <file.dat> [-f txt|csv|json] [-o output]")
		return 2
	}
	outPath := *out
	if *outLong != "" {
		outPath = *outLong
	}
	formatName := *fmtFlag
	if *fmtLong != "" {
		formatName = *fmtLong
	}

	p := mschxudp.NewParser()
	if _, err := p.Load(fs.Arg(0), false); err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 1
	}
	exp := mschxudp.NewExporter(p)
	var count int
	var err error
	switch formatName {
	case "txt":
		count, err = exp.ExportTXT(outPath)
	case "csv":
		count, err = exp.ExportCSV(outPath)
	case "json":
		count, err = exp.ExportJSON(outPath)
	default:
		fmt.Fprintf(os.Stderr, "不支持的导出格式: %s\n", formatName)
		return 2
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "导出失败: %v\n", err)
		return 1
	}
	fmt.Printf("导出 %d 个词条到 %s\n", count, outPath)
	return 0
}

func cmdImport(args []string) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict import <file.dat> <input>")
		return 2
	}
	datFile := fs.Arg(0)
	inputFile := fs.Arg(1)

	ed := mschxudp.NewEditor()
	if _, err := ed.Load(datFile, false); err != nil {
		fmt.Fprintf(os.Stderr, "加载失败: %v\n", err)
		return 1
	}
	fmt.Printf("导入前词条数: %d\n", ed.GetEntryCount())

	fmtName := mschxudp.DetectFormat(inputFile)
	fmt.Printf("检测到格式: %s\n", fmtName)

	imp := mschxudp.NewBatchImporter(ed)
	var err error
	switch fmtName {
	case "rime", "tsv":
		_, _, _, err = imp.ImportRime(inputFile)
	case "csv":
		_, _, _, err = imp.ImportCSV(inputFile, 0, 1)
	default:
		_, _, _, err = imp.ImportTXT(inputFile)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "导入失败: %v\n", err)
		return 1
	}
	st := imp.GetStats()
	fmt.Printf("\n导入结果:\n  成功: %d\n  跳过: %d\n  错误: %d\n", st.Imported, st.Skipped, st.Errors)
	if st.Imported > 0 {
		if err := ed.Save(datFile); err != nil {
			fmt.Fprintf(os.Stderr, "保存失败: %v\n", err)
			return 1
		}
		fmt.Printf("\n已保存到: %s\n导入后词条数: %d\n", datFile, ed.GetEntryCount())
	}
	return 0
}

func cmdConvert(args []string) int {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	fmtFlag := fs.String("f", "rime", "目标格式 (rime/msp)")
	fmtLong := fs.String("format", "", "目标格式 (rime/msp)")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict convert <input> <output> [-f rime|msp]")
		return 2
	}
	target := *fmtFlag
	if *fmtLong != "" {
		target = *fmtLong
	}
	conv := mschxudp.NewBidirectionalConverter()
	switch target {
	case "rime":
		cnt, err := conv.MSPToRime(fs.Arg(0), fs.Arg(1), true)
		if err != nil {
			fmt.Fprintf(os.Stderr, "转换失败: %v\n", err)
			return 1
		}
		fmt.Printf("转换完成: %d 词条\n", cnt)
	case "msp":
		res, err := conv.RimeToMSP(fs.Arg(0), fs.Arg(1))
		if err != nil {
			fmt.Fprintf(os.Stderr, "转换失败: %v\n", err)
			return 1
		}
		fmt.Printf("转换完成: total=%d, auto=%d, unresolved=%d\n", res.Total, res.AutoPinyin, res.Unresolved)
	default:
		fmt.Fprintf(os.Stderr, "未知目标格式: %s\n", target)
		return 2
	}
	return 0
}

func cmdAdd(args []string) int {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	py := fs.String("p", "", "拼音")
	pyLong := fs.String("pinyin", "", "拼音")
	rank := fs.Int("r", 1, "词频排名")
	rankLong := fs.Int("rank", 0, "词频排名")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict add <file.dat> <text> -p <pinyin> [-r rank]")
		return 2
	}
	pinyin := *py
	if *pyLong != "" {
		pinyin = *pyLong
	}
	rk := *rank
	if *rankLong > 0 {
		rk = *rankLong
	}

	ed := mschxudp.NewEditor()
	if _, err := ed.Load(fs.Arg(0), false); err != nil {
		fmt.Fprintf(os.Stderr, "加载失败: %v\n", err)
		return 1
	}
	text := fs.Arg(1)
	if ed.AddEntry(text, pinyin, rk) {
		if err := ed.Save(fs.Arg(0)); err != nil {
			fmt.Fprintf(os.Stderr, "保存失败: %v\n", err)
			return 1
		}
		if ed.LastBuildStats != nil && ed.LastBuildStats.Skipped > 0 {
			fmt.Printf("未写入: %s（%s）\n", text, ed.LastBuildStats.Summary())
		} else {
			fmt.Printf("添加词条: %s  [%s] (候选位由构建器分配)\n", text, pinyin)
		}
	} else {
		fmt.Printf("添加失败: %s (可能已存在)\n", text)
	}
	return 0
}

func cmdRemove(args []string) int {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict remove <file.dat> <text>")
		return 2
	}
	ed := mschxudp.NewEditor()
	if _, err := ed.Load(fs.Arg(0), false); err != nil {
		fmt.Fprintf(os.Stderr, "加载失败: %v\n", err)
		return 1
	}
	text := fs.Arg(1)
	if ed.RemoveEntry(text) {
		if err := ed.Save(fs.Arg(0)); err != nil {
			fmt.Fprintf(os.Stderr, "保存失败: %v\n", err)
			return 1
		}
		fmt.Printf("删除词条: %s\n", text)
	} else {
		fmt.Printf("删除失败: %s (未找到)\n", text)
	}
	return 0
}

func cmdStats(args []string) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict stats <file.dat>")
		return 2
	}
	p := mschxudp.NewParser()
	if _, err := p.Load(fs.Arg(0), false); err != nil {
		fmt.Fprintf(os.Stderr, "加载失败: %v\n", err)
		return 1
	}
	totalLen, maxLen, single, dbl, tri, quad, longer := 0, 0, 0, 0, 0, 0, 0
	for _, e := range p.Entries {
		l := utf8.RuneCountInString(e.Text)
		totalLen += l
		if l > maxLen {
			maxLen = l
		}
		switch l {
		case 1:
			single++
		case 2:
			dbl++
		case 3:
			tri++
		case 4:
			quad++
		default:
			longer++
		}
	}
	avg := 0.0
	if len(p.Entries) > 0 {
		avg = float64(totalLen) / float64(len(p.Entries))
	}
	fmt.Printf("文件: %s\n文件大小: %d 字节\n词条数量: %d\n平均长度: %.2f\n最大长度: %d\n单字词: %d\n双字词: %d\n三字词: %d\n四字词: %d\n四字以上: %d\n",
		fs.Arg(0), p.GetFileSize(), p.GetEntryCount(), avg, maxLen, single, dbl, tri, quad, longer)
	return 0
}

func cmdBuild(args []string) int {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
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
		fmt.Fprintln(os.Stderr, "用法: msp-dict build <input.txt> [-o output.dat] [--profile lite|standard|full]")
		return 2
	}
	inputFile := fs.Arg(0)

	var prof *profile.Profile
	if *profileName != "" {
		p, err := profile.Get(*profileName)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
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
			fmt.Fprintf(os.Stderr, "错误: %v\n", err)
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
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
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
		fmt.Fprintf(os.Stderr, "读取失败: %v\n", err)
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

	data := b.Build()
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "写入失败: %v\n", err)
		return 1
	}

	fmt.Println("构建完成:")
	fmt.Printf("  输入文件: %s\n", inputFile)
	fmt.Printf("  输出文件: %s (%.2f MB)\n", outPath, float64(len(data))/1024/1024)
	if prof != nil {
		fmt.Printf("  策略: %s\n", prof.Describe())
	}
	fmt.Printf("  读取词条: %d\n", selected)
	fmt.Printf("  写入词条: %d\n", b.Stats.Accepted)
	fmt.Printf("  清洗统计: %s\n", b.Stats.Summary())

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
			fmt.Fprintf(os.Stderr, "写入 manifest 失败: %v\n", err)
			return 1
		}
		missing := 0
		for _, item := range located {
			if item.Found {
				fmt.Printf("    ✅ %s → %s  物理索引 %d, 偏移 0x%X, 候选位 %d\n",
					item.Pinyin, item.Word, *item.PhysicalIndex, *item.ByteOffset, *item.Rank)
			} else {
				fmt.Printf("    ❌ %s → %s 未写入文件！\n", item.Pinyin, item.Word)
				missing++
			}
		}
		if missing > 0 {
			return 1
		}
	}
	return 0
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "输出 JSON 报告")
	samples := fs.Int("n", 5, "每类问题展示样本数")
	strict := fs.Bool("strict", false, "严格模式（将告警也视为失败）")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict validate <file.dat> [--json] [--strict]")
		return 2
	}
	rep := mschxudp.NewDatValidator(0).Validate(fs.Arg(0))
	if *asJSON {
		b, err := mschxudp.MarshalJSONIndent(rep.ToJSONMap())
		if err != nil {
			fmt.Fprintf(os.Stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
		fmt.Print(string(b))
	} else {
		fmt.Println(rep.FormatText(*samples))
	}
	if code := rep.ExitCode(); code != 0 {
		return code
	}
	if *strict && len(rep.Issues) > 0 {
		return 4
	}
	return 0
}

func cmdCheckCanary(args []string) int {
	fs := flag.NewFlagSet("check-canary", flag.ContinueOnError)
	manifest := fs.String("manifest", "", "manifest JSON 路径")
	asJSON := fs.Bool("json", false, "输出 JSON 报告")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 || *manifest == "" {
		fmt.Fprintln(os.Stderr, "用法: msp-dict check-canary <file.dat> --manifest <file.json> [--json]")
		return 2
	}
	rep := mschxudp.NewCanaryChecker(0).Check(fs.Arg(0), *manifest)
	if *asJSON {
		b, err := mschxudp.MarshalJSONIndent(rep.ToJSONMap())
		if err != nil {
			fmt.Fprintf(os.Stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
		fmt.Print(string(b))
	} else {
		fmt.Println(rep.FormatText())
	}
	return rep.ExitCode()
}

func cmdDiff(args []string) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	asJSON := fs.Bool("json", false, "输出 JSON 报告 (Schema v1)")
	topN := fs.Int("top", 20, "每类样例最大输出条数 (0=仅汇总)")
	shortMaxRunes := fs.Int("short-max-runes", 3, "短词最大汉字数")
	maxChurnPct := fs.Float64("max-churn-pct", -1, "换血率门禁上限百分比 (<0 禁用)")
	maxRank1Flips := fs.Int("max-rank1-flips", -1, "Rank-1 首位漂移总数门禁上限 (<0 禁用)")
	maxShortFlips := fs.Int("max-short-flips", -1, "短词 Rank-1 首位漂移门禁上限 (<0 禁用)")

	if err := parseMixedFlags(fs, args); err != nil {
		if strings.HasPrefix(err.Error(), "flag needs an argument:") {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict diff <old.dat> <new.dat> [--json] [--top N] [--short-max-runes N] [--max-churn-pct P] [--max-rank1-flips N] [--max-short-flips N]")
		return 1
	}
	if *topN < 0 {
		fmt.Fprintf(os.Stderr, "错误: --top 不能为负数 (%d)\n", *topN)
		return 1
	}
	if *shortMaxRunes <= 0 {
		fmt.Fprintf(os.Stderr, "错误: --short-max-runes 必须大于 0 (%d)\n", *shortMaxRunes)
		return 1
	}

	rep, err := mschxudp.DiffFiles(fs.Arg(0), fs.Arg(1), mschxudp.DiffOptions{
		TopN:          *topN,
		ShortMaxRunes: *shortMaxRunes,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 1
	}

	gateEnabled := rep.EvaluateGates(mschxudp.DiffGateThresholds{
		MaxChurnPct:   *maxChurnPct,
		MaxRank1Flips: *maxRank1Flips,
		MaxShortFlips: *maxShortFlips,
	})

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(os.Stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
	} else {
		fmt.Print(rep.FormatText(gateEnabled))
	}

	if len(rep.GateViolations) > 0 {
		return 2
	}
	return 0
}

func cmdPatch(args []string) int {
	fs := flag.NewFlagSet("patch", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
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
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "用法: msp-dict patch <base.dat> -o <out.dat> [--add FILE ...] [--drop FILE ...] [--pin-rank N] [--demote-existing] [--strict] [--dry-run] [--force] [--json]")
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
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		return 1
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintf(os.Stderr, "JSON 编码失败: %v\n", err)
			return 1
		}
	} else {
		fmt.Print(rep.FormatText())
	}
	return 0
}

func cmdDownload(args []string) int {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	cacheDir := fs.String("cache", ".cache", "缓存目录")
	force := fs.Bool("force", false, "强制重新下载")
	retries := fs.Int("retries", 3, "重试次数")
	strictExt := fs.Bool("strict-ext", false, "扩展源失败也视为错误")
	timeout := fs.Duration("timeout", 5*time.Minute, "单请求总超时")
	idleTimeout := fs.Duration("idle-timeout", 30*time.Second, "响应体读取空闲超时")
	concurrency := fs.Int("concurrency", 4, "进程内下载并发度（<=0 非法，1 等价串行）")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if *concurrency <= 0 {
		fmt.Fprintf(os.Stderr, "--concurrency 必须大于 0，实际为 %d\n", *concurrency)
		return 2
	}
	if *idleTimeout <= 0 {
		fmt.Fprintf(os.Stderr, "--idle-timeout 必须大于 0，实际为 %v\n", *idleTimeout)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := pipeline.DownloadSources(ctx, pipeline.DownloadOptions{
		CacheDir:    *cacheDir,
		Force:       *force,
		Retries:     *retries,
		StrictExt:   *strictExt,
		Timeout:     *timeout,
		IdleTimeout: *idleTimeout,
		Concurrency: *concurrency,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "下载失败: %v\n", err)
		return 1
	}
	fmt.Println("词源下载完成。")
	return 0
}

func cmdMerge(args []string) int {
	fs := flag.NewFlagSet("merge", flag.ContinueOnError)
	cacheDir := fs.String("cache", ".cache", "缓存目录")
	outputDir := fs.String("output", ".tmp", "输出目录")
	changelog := fs.String("changelog", pipeline.DefaultMergeChangelogPath, "CHANGELOG 输出路径")
	noExt := fs.Bool("no-extended", false, "仅合并基础源")
	strictExt := fs.Bool("strict-ext", false, "扩展源缺失视为失败")
	freqMode := fs.String("freq-mode", pipeline.FreqModeB1, "词频口径: b1 (默认) | b2 (跨源对齐) | rrf (倒数排名融合)")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	mode, err := pipeline.NormalizeFreqMode(*freqMode)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	cnt, err := pipeline.RunMerge(pipeline.MergeOptions{
		CacheDir:      *cacheDir,
		OutputDir:     *outputDir,
		ChangelogPath: *changelog,
		NoExtended:    *noExt,
		StrictExt:     *strictExt,
		FreqMode:      mode,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "合并失败: %v\n", err)
		return 1
	}
	fmt.Printf("合并完成: 写入 %d 条有效词条到 %s/msp_full.txt\n", cnt, *outputDir)
	return 0
}

func cmdBuildReleases(args []string) int {
	fs := flag.NewFlagSet("build-releases", flag.ContinueOnError)
	input := fs.String("input", filepath.Join(".tmp", "msp_full.txt"), "输入全量文本")
	outputDir := fs.String("output-dir", filepath.Join(".tmp", "dist"), "输出目录")
	profilesFlag := fs.String("profiles", "lite,standard,full", "要构建的档位（逗号分隔）")
	summary := fs.String("summary", "", "build_summary.json 路径")
	timestamp := fs.Int64("timestamp", 0, "Unix 时间戳")
	withCanary := fs.Bool("with-canary", false, "同时构建 canary 诊断词库")
	canaryOnly := fs.Bool("canary-only", false, "只构建 canary 词库")
	noValidate := fs.Bool("no-validate", false, "跳过校验")
	vAlias := fs.Bool("v-alias", false, "为 ju/qu/xu/yu 额外生成 jv/qv/xv/yv 别名（默认关闭）")
	fileSuffix := fs.String("file-suffix", "", "产物文件名后缀（如 -valias；默认空，主线文件名不变）")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	var profs []string
	for _, p := range strings.Split(*profilesFlag, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			profs = append(profs, p)
		}
	}
	if err := pipeline.BuildReleases(pipeline.ReleaseOptions{
		Input:       *input,
		OutputDir:   *outputDir,
		Profiles:    profs,
		SummaryPath: *summary,
		Timestamp:   *timestamp,
		WithCanary:  *withCanary,
		CanaryOnly:  *canaryOnly,
		NoValidate:  *noValidate,
		VAlias:      *vAlias,
		FileSuffix:  *fileSuffix,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "构建发布产物失败: %v\n", err)
		return 1
	}
	fmt.Println("三档产物构建完成。")
	return 0
}

func cmdUpdateReadme(args []string) int {
	fs := flag.NewFlagSet("update-readme", flag.ContinueOnError)
	rootDir := fs.String("root", ".", "仓库根目录")
	readme := fs.String("readme", "", "README.md 路径")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if err := pipeline.UpdateReadme(*rootDir, *readme); err != nil {
		fmt.Fprintf(os.Stderr, "更新 README 失败: %v\n", err)
		return 1
	}
	fmt.Println("README.md 统计信息已更新。")
	return 0
}

func cmdGenReleaseNotes(args []string) int {
	fs := flag.NewFlagSet("gen-release-notes", flag.ContinueOnError)
	tag := fs.String("tag", "", "Release tag")
	datDir := fs.String("dat-dir", ".", "DAT 文件目录")
	prevBody := fs.String("previous-body", "", "上一版 Release 正文")
	changelog := fs.String("changelog", "CHANGELOG.md", "CHANGELOG 路径")
	tmpl := fs.String("template", filepath.Join("docs", "templates", "release-notes-template.md"), "模板路径")
	output := fs.String("output", "release_notes.md", "输出文件路径")
	noCompare := fs.Bool("no-compare", false, "不对比上一版")
	valiasSummary := fs.String("valias-summary", "", "变体摘要 JSON 路径（可选；存在时追加 *-valias.dat 变体小节）")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if err := pipeline.GenReleaseNotes(pipeline.ReleaseNotesOptions{
		Tag:           *tag,
		DatDir:        *datDir,
		PreviousBody:  *prevBody,
		Changelog:     *changelog,
		Template:      *tmpl,
		Output:        *output,
		NoCompare:     *noCompare,
		VAliasSummary: *valiasSummary,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "生成 Release Notes 失败: %v\n", err)
		return 1
	}
	fmt.Printf("已生成 %s\n", *output)
	return 0
}

func cmdMakeScaleSamples(args []string) int {
	fs := flag.NewFlagSet("make-scale-samples", flag.ContinueOnError)
	input := fs.String("input", filepath.Join(".tmp", "msp_full.txt"), "输入文件")
	outDir := fs.String("output-dir", filepath.Join(".tmp", "scale_samples"), "输出目录")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	outputs, err := pipeline.MakeScaleSamples(*input, *outDir, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "生成压测样本失败: %v\n", err)
		return 1
	}
	fmt.Printf("已生成 %d 个样本文件到 %s\n", len(outputs), *outDir)
	return 0
}

func cmdCrawl(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(`用法: msp-dict crawl <subcommand> [options]

子命令:
  sources     列出所有可用数据源
  fetch       抓取词条并输出 JSON/TXT
  update      抓取词条并追加到现有 .dat 文件
  scel        解析 .scel 细胞词库文件
`)
		return 0
	}
	sub := args[0]
	subArgs := args[1:]
	switch sub {
	case "sources":
		reg := fetchers.Registry()
		for name, f := range reg {
			fmt.Printf("  %-12s %s\n", name, f.Description())
		}
		return 0
	case "fetch":
		fs := flag.NewFlagSet("crawl fetch", flag.ContinueOnError)
		sourcesFlag := fs.String("sources", "", "数据源（逗号分隔，空=全部）")
		limit := fs.Int("limit", 100, "每个源最多抓取条数")
		out := fs.String("output", "", "输出 JSON 文件")
		if err := parseMixedFlags(fs, subArgs); err != nil {
			return 2
		}
		var srcs []string
		if *sourcesFlag != "" {
			for _, s := range strings.Split(*sourcesFlag, ",") {
				if s = strings.TrimSpace(s); s != "" {
					srcs = append(srcs, s)
				}
			}
		}
		pipe := crawler.NewPipeline(nil)
		words, errs := pipe.Fetch(srcs, *limit)
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "Warning: %s\n", e)
		}
		if *out != "" {
			b, _ := json.MarshalIndent(words, "", "  ")
			if err := os.WriteFile(*out, b, 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "写入失败: %v\n", err)
				return 1
			}
			fmt.Printf("抓取 %d 条词条到 %s\n", len(words), *out)
		} else {
			fmt.Printf("抓取 %d 条词条\n", len(words))
		}
		return 0
	case "update":
		fs := flag.NewFlagSet("crawl update", flag.ContinueOnError)
		all := fs.Bool("all", false, "启用全部数据源")
		sourcesFlag := fs.String("sources", "", "数据源（逗号分隔）")
		limit := fs.Int("limit", 100, "每个源最多抓取条数")
		mspinyin := fs.String("mspinyin", "", "目标 .dat 文件（必须已存在）")
		unresolved := fs.String("unresolved", "unresolved.txt", "无法解析拼音的词条输出路径")
		if err := parseMixedFlags(fs, subArgs); err != nil {
			return 2
		}
		if *mspinyin == "" {
			fmt.Fprintln(os.Stderr, "必须指定 --mspinyin <file.dat>")
			return 2
		}
		var srcs []string
		if !*all && *sourcesFlag != "" {
			for _, s := range strings.Split(*sourcesFlag, ",") {
				if s = strings.TrimSpace(s); s != "" {
					srcs = append(srcs, s)
				}
			}
		}
		pipe := crawler.NewPipeline(nil)
		res, err := pipe.UpdateDAT(srcs, *limit, *mspinyin, *unresolved)
		if err != nil {
			fmt.Fprintf(os.Stderr, "更新失败: %v\n", err)
			return 1
		}
		fmt.Printf("更新完成: 抓取=%d, 补全=%d, 未解析=%d, 新增=%d, 跳过=%d\n",
			res.FetchedCount, res.ResolvedCount, res.UnresolvedCount, res.ImportedCount, res.SkippedCount)
		return 0
	case "scel":
		fs := flag.NewFlagSet("crawl scel", flag.ContinueOnError)
		out := fs.String("o", "", "输出 TSV 文件")
		if err := parseMixedFlags(fs, subArgs); err != nil {
			return 2
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "用法: msp-dict crawl scel <file.scel> [-o out.txt]")
			return 2
		}
		sp := crawler.NewScelParser()
		n, err := sp.Load(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "解析 SCEL 失败: %v\n", err)
			return 1
		}
		fmt.Printf("词库名: %s, 词条数: %d\n", sp.Name, n)
		if *out != "" {
			var lines []string
			for _, e := range sp.Entries {
				lines = append(lines, fmt.Sprintf("%s\t%s\t%d", e.Word, e.Pinyin, e.Freq))
			}
			if err := os.WriteFile(*out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				fmt.Fprintf(os.Stderr, "写入失败: %v\n", err)
				return 1
			}
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "未知 crawl 子命令: %s\n", sub)
		return 2
	}
}
