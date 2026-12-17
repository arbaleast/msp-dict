// DAT dictionary inspection and editing commands.
package main

import (
	"flag"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func cmdParse(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	fs.SetOutput(stderr)
	verbose := fs.Bool("v", false, "详细输出")
	verboseLong := fs.Bool("verbose", false, "详细输出")
	list := fs.Bool("l", false, "列出词条")
	listLong := fs.Bool("list", false, "列出词条")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "用法: msp-dict parse <file.dat> [-v] [-l]")
		return 2
	}
	file := fs.Arg(0)
	p := mschxudp.NewParser()
	count, err := p.Load(file, false)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "文件: %s\n", file)
	fmt.Fprintf(stdout, "文件大小: %d 字节\n", p.GetFileSize())
	fmt.Fprintf(stdout, "词条数量: %d\n", count)
	if p.InvalidEntries > 0 {
		fmt.Fprintf(stdout, "⚠️  无法解析的词条: %d\n", p.InvalidEntries)
	}
	for i, w := range p.Warnings {
		if i >= 5 {
			break
		}
		fmt.Fprintf(stdout, "⚠️  %s\n", w)
	}
	if *verbose || *verboseLong {
		ed := mschxudp.NewEditor()
		ed.Parser = p
		st := ed.GetStats()
		fmt.Fprintf(stdout, "\n统计:\n")
		fmt.Fprintf(stdout, "  平均长度: %.2f\n", st.AvgLength)
		fmt.Fprintf(stdout, "  单字词: %d\n", st.SingleChar)
		fmt.Fprintf(stdout, "  双字词: %d\n", st.DoubleChar)
		fmt.Fprintf(stdout, "  三字词: %d\n", st.TripleChar)
		fmt.Fprintf(stdout, "  四字词: %d\n", st.QuadChar)
		fmt.Fprintf(stdout, "  四字以上: %d\n", st.Longer)
	}
	if *list || *listLong {
		limit := len(p.Entries)
		if limit > 20 {
			limit = 20
		}
		fmt.Fprintf(stdout, "\n词条列表 (前 %d 条):\n", limit)
		for i := 0; i < limit; i++ {
			e := p.Entries[i]
			fmt.Fprintf(stdout, "  %d. %s  [%s]\n", i+1, e.Text, e.Pinyin)
		}
	}
	return 0
}

func cmdExport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "dict.txt", "输出文件")
	outLong := fs.String("output", "", "输出文件")
	fmtFlag := fs.String("f", "txt", "输出格式 (txt/csv/json)")
	fmtLong := fs.String("format", "", "输出格式")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "用法: msp-dict export <file.dat> [-f txt|csv|json] [-o output]")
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
		fmt.Fprintf(stderr, "错误: %v\n", err)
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
		fmt.Fprintf(stderr, "不支持的导出格式: %s\n", formatName)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "导出失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "导出 %d 个词条到 %s\n", count, outPath)
	return 0
}

func cmdImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(stderr, "用法: msp-dict import <file.dat> <input>")
		return 2
	}
	datFile := fs.Arg(0)
	inputFile := fs.Arg(1)

	ed := mschxudp.NewEditor()
	if _, err := ed.Load(datFile, false); err != nil {
		fmt.Fprintf(stderr, "加载失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "导入前词条数: %d\n", ed.GetEntryCount())

	fmtName := mschxudp.DetectFormat(inputFile)
	fmt.Fprintf(stdout, "检测到格式: %s\n", fmtName)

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
		fmt.Fprintf(stderr, "导入失败: %v\n", err)
		return 1
	}
	st := imp.GetStats()
	fmt.Fprintf(stdout, "\n导入结果:\n  成功: %d\n  跳过: %d\n  错误: %d\n", st.Imported, st.Skipped, st.Errors)
	if st.Imported > 0 {
		if err := ed.Save(datFile); err != nil {
			fmt.Fprintf(stderr, "保存失败: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "\n已保存到: %s\n导入后词条数: %d\n", datFile, ed.GetEntryCount())
	}
	return 0
}

func cmdConvert(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fmtFlag := fs.String("f", "rime", "目标格式 (rime/msp)")
	fmtLong := fs.String("format", "", "目标格式 (rime/msp)")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(stderr, "用法: msp-dict convert <input> <output> [-f rime|msp]")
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
			fmt.Fprintf(stderr, "转换失败: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "转换完成: %d 词条\n", cnt)
	case "msp":
		res, err := conv.RimeToMSP(fs.Arg(0), fs.Arg(1))
		if err != nil {
			fmt.Fprintf(stderr, "转换失败: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "转换完成: total=%d, auto=%d, unresolved=%d\n", res.Total, res.AutoPinyin, res.Unresolved)
	default:
		fmt.Fprintf(stderr, "未知目标格式: %s\n", target)
		return 2
	}
	return 0
}

func cmdAdd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	py := fs.String("p", "", "拼音")
	pyLong := fs.String("pinyin", "", "拼音")
	rank := fs.Int("r", 1, "词频排名")
	rankLong := fs.Int("rank", 0, "词频排名")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(stderr, "用法: msp-dict add <file.dat> <text> -p <pinyin> [-r rank]")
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
		fmt.Fprintf(stderr, "加载失败: %v\n", err)
		return 1
	}
	text := fs.Arg(1)
	if ed.AddEntry(text, pinyin, rk) {
		if err := ed.Save(fs.Arg(0)); err != nil {
			fmt.Fprintf(stderr, "保存失败: %v\n", err)
			return 1
		}
		if ed.LastBuildStats != nil && ed.LastBuildStats.Skipped > 0 {
			fmt.Fprintf(stdout, "未写入: %s（%s）\n", text, ed.LastBuildStats.Summary())
		} else {
			fmt.Fprintf(stdout, "添加词条: %s  [%s] (候选位由构建器分配)\n", text, pinyin)
		}
	} else {
		fmt.Fprintf(stdout, "添加失败: %s (可能已存在)\n", text)
	}
	return 0
}

func cmdRemove(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 2 {
		fmt.Fprintln(stderr, "用法: msp-dict remove <file.dat> <text>")
		return 2
	}
	ed := mschxudp.NewEditor()
	if _, err := ed.Load(fs.Arg(0), false); err != nil {
		fmt.Fprintf(stderr, "加载失败: %v\n", err)
		return 1
	}
	text := fs.Arg(1)
	if ed.RemoveEntry(text) {
		if err := ed.Save(fs.Arg(0)); err != nil {
			fmt.Fprintf(stderr, "保存失败: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "删除词条: %s\n", text)
	} else {
		fmt.Fprintf(stdout, "删除失败: %s (未找到)\n", text)
	}
	return 0
}

func cmdStats(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "用法: msp-dict stats <file.dat>")
		return 2
	}
	p := mschxudp.NewParser()
	if _, err := p.Load(fs.Arg(0), false); err != nil {
		fmt.Fprintf(stderr, "加载失败: %v\n", err)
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
	fmt.Fprintf(stdout, "文件: %s\n文件大小: %d 字节\n词条数量: %d\n平均长度: %.2f\n最大长度: %d\n单字词: %d\n双字词: %d\n三字词: %d\n四字词: %d\n四字以上: %d\n",
		fs.Arg(0), p.GetFileSize(), p.GetEntryCount(), avg, maxLen, single, dbl, tri, quad, longer)
	return 0
}
