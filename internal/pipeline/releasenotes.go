package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

const releaseProvenance = "<!-- entries: dat-parse -->"

var (
	prevRowRe = regexp.MustCompile(`^\|\s*\*{0,2}(msp_\w+\.dat)\*{0,2}\s*\|\s*([\d,]+)\s*\|`)
	statRowRe = regexp.MustCompile(`^\|\s*([^|]+?)\s*\|\s*([\d,]+)\s*\|`)
)

// ReleaseNotesOptions configures GenReleaseNotes.
type ReleaseNotesOptions struct {
	Tag          string
	DatDir       string
	PreviousBody string
	Changelog    string
	Template     string
	Output       string
	NoCompare    bool
	// VAliasSummary is an optional path to build_summary_valias.json. When set
	// and the file exists, a *-valias.dat variant section is appended. When
	// empty, the mainline release notes are byte-for-byte unchanged.
	VAliasSummary string
	// NoValidate suppresses the "validated" claim in the changes section when
	// artifacts were built with validation disabled.
	NoValidate bool
}

// GenReleaseNotes renders release_notes.md from parsed DAT files and template placeholders.
func GenReleaseNotes(opts ReleaseNotesOptions) error {
	if opts.DatDir == "" {
		opts.DatDir = "."
	}
	if opts.Template == "" {
		opts.Template = filepath.Join("docs", "templates", "release-notes-template.md")
	}
	if opts.Output == "" {
		opts.Output = "release_notes.md"
	}

	files := []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"}
	labels := map[string]string{
		"msp_lite.dat":     "**核心主力档**：日常使用首选",
		"msp_standard.dat": "全能进阶档：覆盖更广",
		"msp_full.dat":     "全量档：仅供存档 / 转 Rime 等其他输入法",
	}

	counts := make(map[string]int, len(files))
	sizes := make(map[string]int64, len(files))
	for _, name := range files {
		p := filepath.Join(opts.DatDir, name)
		info, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("发布产物缺失: %s（目录: %s）", name, opts.DatDir)
		}
		parser := mschxudp.NewParser()
		cnt, err := parser.Load(p, false)
		if err != nil {
			return fmt.Errorf("%s 解析失败: %w", name, err)
		}
		if parser.InvalidEntries > 0 {
			return fmt.Errorf("%s 有 %d 条记录无法解析", name, parser.InvalidEntries)
		}
		if len(parser.Warnings) > 0 {
			return fmt.Errorf("%s 结构告警: %s", name, parser.Warnings[0])
		}
		counts[name] = cnt
		sizes[name] = info.Size()
	}

	tmplBytes, err := os.ReadFile(opts.Template)
	if err != nil {
		return err
	}
	tmpl := string(tmplBytes)
	for _, ph := range []string{"{{TAG}}", "{{CHANGES}}", "{{TABLE_HEADER}}", "{{TABLE}}"} {
		if strings.Count(tmpl, ph) != 1 {
			return fmt.Errorf("模板占位符 %s 必须恰好出现 1 次（当前 %d 次）", ph, strings.Count(tmpl, ph))
		}
	}

	prevCounts := make(map[string]int)
	compare := !opts.NoCompare
	if compare && opts.PreviousBody != "" {
		if b, err := os.ReadFile(opts.PreviousBody); err == nil {
			text := string(b)
			if strings.Contains(text, releaseProvenance) {
				for _, ln := range strings.Split(text, "\n") {
					if m := prevRowRe.FindStringSubmatch(strings.TrimSpace(ln)); m != nil {
						if n, err := strconv.Atoi(strings.ReplaceAll(m[2], ",", "")); err == nil {
							prevCounts[m[1]] = n
						}
					}
				}
			}
		}
	}
	if len(prevCounts) == 0 {
		compare = false
	}

	var tableHeader string
	if compare {
		tableHeader = "| 文件 | 词条数 | 较上版 | 大小 | 说明 |\n|---|---:|---:|---:|---|"
	} else {
		tableHeader = "| 文件 | 词条数 | 大小 | 说明 |\n|---|---:|---:|---|"
	}

	var rows []string
	for _, name := range files {
		display := name
		if name == "msp_lite.dat" {
			display = "**" + name + "**"
		}
		sizeStr := formatSizeHuman(sizes[name])
		sizeStr = strings.TrimPrefix(sizeStr, "~")
		if compare {
			prev, ok := prevCounts[name]
			delta := "—"
			if ok {
				diff := counts[name] - prev
				if diff == 0 {
					delta = "±0"
				} else if diff > 0 {
					delta = "+" + formatCommaInt(diff)
				} else {
					delta = formatCommaInt(diff)
				}
			}
			rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s | %s |",
				display, formatCommaInt(counts[name]), delta, sizeStr, labels[name]))
		} else {
			rows = append(rows, fmt.Sprintf("| %s | %s | %s | %s |",
				display, formatCommaInt(counts[name]), sizeStr, labels[name]))
		}
	}

	changes := buildChangesSection(changesSectionOptions{
		changelogPath: opts.Changelog, counts: counts, prevCounts: prevCounts,
		compare: compare, tierCount: len(counts), validated: !opts.NoValidate,
	})
	out := tmpl
	out = strings.Replace(out, "{{TAG}}", opts.Tag, 1)
	out = strings.Replace(out, "{{CHANGES}}", changes, 1)
	out = strings.Replace(out, "{{TABLE_HEADER}}", tableHeader, 1)
	out = strings.Replace(out, "{{TABLE}}", strings.Join(rows, "\n")+"\n"+releaseProvenance, 1)

	// Optional *-valias.dat variant section. Only appended when a summary path
	// was supplied AND the file exists; otherwise mainline output is untouched.
	if opts.VAliasSummary != "" {
		if section, ok := renderVAliasSection(opts.VAliasSummary); ok {
			out += "\n" + section
		} else {
			// The summary was explicitly requested but could not be rendered.
			// Keep the mainline body unchanged (byte-for-byte), but make the
			// failure visible so asset/section asymmetry is not silent.
			warnf("Warning: 变体摘要 %s 读取或解析失败，Release Notes 未包含变体小节\n", opts.VAliasSummary)
		}
	}

	return writeFileAtomic(opts.Output, []byte(out), 0o644)
}

// renderVAliasSection renders the *-valias.dat variant section from a
// build_summary_valias.json. It returns false when the file cannot be read so
// a stale/missing path never breaks mainline release notes.
func renderVAliasSection(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var payload struct {
		Profiles []struct {
			File    string `json:"file"`
			Entries int    `json:"entries"`
			Build   struct {
				Aliases int `json:"aliases"`
			} `json:"build"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(b, &payload); err != nil {
		return "", false
	}
	if len(payload.Profiles) == 0 {
		return "", false
	}

	var sb strings.Builder
	sb.WriteString("## 可选变体（*-valias.dat 双编码）\n\n")
	sb.WriteString("| 文件 | 词条数 | 别名数 |\n|---|---:|---:|\n")
	for _, pr := range payload.Profiles {
		sb.WriteString(fmt.Sprintf("| %s | %s | %s |\n",
			pr.File, formatCommaInt(pr.Entries), formatCommaInt(pr.Build.Aliases)))
	}
	sb.WriteString("\n> 说明：16 个 v 别名码位均已在 Windows 微软拼音实机验证通过；")
	sb.WriteString("自定义短语仅精确匹配单字/整词，不参与整句连打。\n")
	return sb.String(), true
}

type changesSectionOptions struct {
	changelogPath string
	counts        map[string]int
	prevCounts    map[string]int
	compare       bool
	tierCount     int
	validated     bool
}

func buildChangesSection(opts changesSectionOptions) string {
	changelogPath, counts, prevCounts := opts.changelogPath, opts.counts, opts.prevCounts
	compare, tierCount, validated := opts.compare, opts.tierCount, opts.validated
	var bullets []string
	if changelogPath != "" {
		if b, err := os.ReadFile(changelogPath); err == nil {
			for _, ln := range strings.Split(string(b), "\n") {
				if m := statRowRe.FindStringSubmatch(strings.TrimSpace(ln)); m != nil {
					k := strings.TrimSpace(m[1])
					if k == "去重后总词条" || strings.HasPrefix(k, "可写入 DAT") {
						bullets = append(bullets, fmt.Sprintf("- %s：%s 条", k, m[2]))
					}
				}
			}
		}
	}
	if compare {
		if prev, ok := prevCounts["msp_full.dat"]; ok {
			diff := counts["msp_full.dat"] - prev
			if diff == 0 {
				bullets = append(bullets, "- 全量词条数与上一版持平")
			} else if diff > 0 {
				bullets = append(bullets, fmt.Sprintf("- 全量词条数较上一版 +%s 条", formatCommaInt(diff)))
			} else {
				bullets = append(bullets, fmt.Sprintf("- 全量词条数较上一版 %s 条", formatCommaInt(diff)))
			}
		}
	}
	if validated {
		bullets = append(bullets, fmt.Sprintf("- %d 档产物均已通过 `mschxudp` 结构与内容校验", tierCount))
	} else {
		bullets = append(bullets, "- 本次构建跳过了 `mschxudp` 校验（--no-validate）")
	}
	return strings.Join(bullets, "\n")
}
