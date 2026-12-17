// Online crawl and .scel commands.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/arbaleast/msp-dict/internal/crawler"
	"github.com/arbaleast/msp-dict/internal/crawler/fetchers"
)

func cmdCrawl(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(stdout, `用法: msp-dict crawl <subcommand> [options]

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
			fmt.Fprintf(stdout, "  %-12s %s\n", name, f.Description())
		}
		return 0
	case "fetch":
		fs := flag.NewFlagSet("crawl fetch", flag.ContinueOnError)
		fs.SetOutput(stderr)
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
			fmt.Fprintf(stderr, "Warning: %s\n", e)
		}
		if *out != "" {
			b, err := json.MarshalIndent(words, "", "  ")
			if err != nil {
				fmt.Fprintf(stderr, "JSON 编码失败: %v\n", err)
				return 1
			}
			if err := os.WriteFile(*out, b, 0o644); err != nil {
				fmt.Fprintf(stderr, "写入失败: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "抓取 %d 条词条到 %s\n", len(words), *out)
		} else {
			fmt.Fprintf(stdout, "抓取 %d 条词条\n", len(words))
		}
		return 0
	case "update":
		fs := flag.NewFlagSet("crawl update", flag.ContinueOnError)
		fs.SetOutput(stderr)
		all := fs.Bool("all", false, "启用全部数据源")
		sourcesFlag := fs.String("sources", "", "数据源（逗号分隔）")
		limit := fs.Int("limit", 100, "每个源最多抓取条数")
		mspinyin := fs.String("mspinyin", "", "目标 .dat 文件（必须已存在）")
		unresolved := fs.String("unresolved", "unresolved.txt", "无法解析拼音的词条输出路径")
		if err := parseMixedFlags(fs, subArgs); err != nil {
			return 2
		}
		if *mspinyin == "" {
			fmt.Fprintln(stderr, "必须指定 --mspinyin <file.dat>")
			return 2
		}
		var srcs []string
		// --all 优先于 --sources；空 srcs 交给 crawler.Pipeline.Fetch 表示“全部数据源”。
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
			fmt.Fprintf(stderr, "更新失败: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "更新完成: 抓取=%d, 补全=%d, 未解析=%d, 新增=%d, 跳过=%d\n",
			res.FetchedCount, res.ResolvedCount, res.UnresolvedCount, res.ImportedCount, res.SkippedCount)
		return 0
	case "scel":
		fs := flag.NewFlagSet("crawl scel", flag.ContinueOnError)
		fs.SetOutput(stderr)
		out := fs.String("o", "", "输出 TSV 文件")
		if err := parseMixedFlags(fs, subArgs); err != nil {
			return 2
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(stderr, "用法: msp-dict crawl scel <file.scel> [-o out.txt]")
			return 2
		}
		sp := crawler.NewScelParser()
		n, err := sp.Load(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(stderr, "解析 SCEL 失败: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "词库名: %s, 词条数: %d\n", sp.Name, n)
		if *out != "" {
			var lines []string
			for _, e := range sp.Entries {
				lines = append(lines, fmt.Sprintf("%s\t%s\t%d", e.Word, e.Pinyin, e.Freq))
			}
			if err := os.WriteFile(*out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				fmt.Fprintf(stderr, "写入失败: %v\n", err)
				return 1
			}
		}
		return 0
	default:
		fmt.Fprintf(stderr, "未知 crawl 子命令: %s\n", sub)
		return 2
	}
}
