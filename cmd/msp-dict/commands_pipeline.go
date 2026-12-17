// Release pipeline and sample generation commands.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/arbaleast/msp-dict/internal/pipeline"
)

func cmdDownload(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
		fmt.Fprintf(stderr, "--concurrency 必须大于 0，实际为 %d\n", *concurrency)
		return 2
	}
	if *idleTimeout <= 0 {
		fmt.Fprintf(stderr, "--idle-timeout 必须大于 0，实际为 %v\n", *idleTimeout)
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
		fmt.Fprintf(stderr, "下载失败: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "词源下载完成。")
	return 0
}

func cmdMerge(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("merge", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
		fmt.Fprintln(stderr, err)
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
		fmt.Fprintf(stderr, "合并失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "合并完成: 写入 %d 条有效词条到 %s/msp_full.txt\n", cnt, *outputDir)
	return 0
}

func cmdBuildReleases(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("build-releases", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
		fmt.Fprintf(stderr, "构建发布产物失败: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "三档产物构建完成。")
	return 0
}

func cmdUpdateReadme(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("update-readme", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rootDir := fs.String("root", ".", "仓库根目录")
	readme := fs.String("readme", "", "README.md 路径")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	if err := pipeline.UpdateReadme(*rootDir, *readme); err != nil {
		fmt.Fprintf(stderr, "更新 README 失败: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "README.md 统计信息已更新。")
	return 0
}

func cmdGenReleaseNotes(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gen-release-notes", flag.ContinueOnError)
	fs.SetOutput(stderr)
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
		fmt.Fprintf(stderr, "生成 Release Notes 失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "已生成 %s\n", *output)
	return 0
}

func cmdMakeScaleSamples(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("make-scale-samples", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", filepath.Join(".tmp", "msp_full.txt"), "输入文件")
	outDir := fs.String("output-dir", filepath.Join(".tmp", "scale_samples"), "输出目录")
	if err := parseMixedFlags(fs, args); err != nil {
		return 2
	}
	outputs, err := pipeline.MakeScaleSamples(*input, *outDir, nil)
	if err != nil {
		fmt.Fprintf(stderr, "生成压测样本失败: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "已生成 %d 个样本文件到 %s\n", len(outputs), *outDir)
	return 0
}
