// Command msp-dict entry point, dispatch and shared flag helpers.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(cliArgs []string) int {
	return runWithIO(cliArgs, os.Stdout, os.Stderr)
}

// runWithIO dispatches a CLI command with injectable output streams.
func runWithIO(cliArgs []string, stdout, stderr io.Writer) int {
	if len(cliArgs) < 1 {
		printUsage(stdout)
		return 0
	}

	cmd := cliArgs[0]
	args := cliArgs[1:]

	switch cmd {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "parse":
		return cmdParse(args, stdout, stderr)
	case "export":
		return cmdExport(args, stdout, stderr)
	case "import":
		return cmdImport(args, stdout, stderr)
	case "convert":
		return cmdConvert(args, stdout, stderr)
	case "add":
		return cmdAdd(args, stdout, stderr)
	case "remove":
		return cmdRemove(args, stdout, stderr)
	case "stats":
		return cmdStats(args, stdout, stderr)
	case "build":
		return cmdBuild(args, stdout, stderr)
	case "validate":
		return cmdValidate(args, stdout, stderr)
	case "check-canary":
		return cmdCheckCanary(args, stdout, stderr)
	case "diff":
		return cmdDiff(args, stdout, stderr)
	case "patch":
		return cmdPatch(args, stdout, stderr)
	case "download":
		return cmdDownload(args, stdout, stderr)
	case "merge":
		return cmdMerge(args, stdout, stderr)
	case "build-releases":
		return cmdBuildReleases(args, stdout, stderr)
	case "update-readme":
		return cmdUpdateReadme(args, stdout, stderr)
	case "gen-release-notes":
		return cmdGenReleaseNotes(args, stdout, stderr)
	case "make-scale-samples":
		return cmdMakeScaleSamples(args, stdout, stderr)
	case "crawl":
		return cmdCrawl(args, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "未知子命令: %s\n\n", cmd)
		printUsage(stdout)
		return 2
	}
}

func printUsage(stdout io.Writer) {
	fmt.Fprint(stdout, `微软拼音词库管理工具 (mschxudp 格式, Go 版)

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
