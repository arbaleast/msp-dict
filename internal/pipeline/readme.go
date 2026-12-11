package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

const (
	statsStart   = "<!-- STATS:START -->"
	statsEnd     = "<!-- STATS:END -->"
	taglineStart = "<!-- TAGLINE:START -->"
	taglineEnd   = "<!-- TAGLINE:END -->"
)

var (
	buildDateRe = regexp.MustCompile(`<!--\s*BUILD_DATE:\s*[^>]*-->`)
	badgeRe     = regexp.MustCompile(`词条-\d+万\+-blue`)
)

type datStat struct {
	Count  int
	Size   int64
	Source string
}

// UpdateReadme updates README.md's STATS, TAGLINE, badge, and BUILD_DATE blocks
// using parsed DAT files (falling back to build_summary.json only if no DAT exists).
func UpdateReadme(rootDir, readmePath string) error {
	if rootDir == "" {
		rootDir = "."
	}
	if readmePath == "" {
		readmePath = filepath.Join(rootDir, "README.md")
	}

	datStats, err := loadDatStats(rootDir)
	if err != nil {
		return err
	}
	if len(datStats) == 0 {
		sumStats := loadSummaryStats(rootDir)
		if len(sumStats) == 0 {
			return fmt.Errorf("未找到任何 msp_*.dat 或 build_summary.json")
		}
		datStats = sumStats
	}

	raw, err := os.ReadFile(readmePath)
	if err != nil {
		return err
	}
	content := string(raw)

	table := renderReadmeStats(datStats, rootDir)
	updated, ok := replaceBetween(content, statsStart, statsEnd, "\n"+table+"\n")
	if !ok {
		return fmt.Errorf("README 缺少 %s / %s 标记", statsStart, statsEnd)
	}

	if full, exists := datStats["msp_full.dat"]; exists && full.Count > 0 {
		wan := full.Count / 10000
		tagline := fmt.Sprintf("\n<p><strong>%d万+</strong> 条有效词条 · 三档可选 · 每月自动更新</p>\n", wan)
		if u2, ok2 := replaceBetween(updated, taglineStart, taglineEnd, tagline); ok2 {
			updated = u2
		}
		updated = badgeRe.ReplaceAllString(updated, fmt.Sprintf("词条-%d万+-blue", wan))
	}

	today := time.Now().Format("2006-01-02")
	updated = buildDateRe.ReplaceAllString(updated, fmt.Sprintf("<!-- BUILD_DATE: %s -->", today))

	return writeFileAtomic(readmePath, []byte(updated), 0o644)
}

func replaceBetween(text, startMark, endMark, replacement string) (string, bool) {
	sIdx := strings.Index(text, startMark)
	if sIdx < 0 {
		return text, false
	}
	afterStart := sIdx + len(startMark)
	eIdx := strings.Index(text[afterStart:], endMark)
	if eIdx < 0 {
		return text, false
	}
	return text[:afterStart] + replacement + text[afterStart+eIdx:], true
}

func loadDatStats(rootDir string) (map[string]datStat, error) {
	files := []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"}
	dirs := []string{rootDir, filepath.Join(rootDir, ".tmp", "dist")}
	out := make(map[string]datStat)

	for _, name := range files {
		var candidates []string
		for _, d := range dirs {
			p := filepath.Join(d, name)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				candidates = append(candidates, p)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		sort.Slice(candidates, func(i, j int) bool {
			i1, err1 := os.Stat(candidates[i])
			i2, err2 := os.Stat(candidates[j])
			if err1 != nil || err2 != nil {
				return err2 == nil
			}
			return i1.ModTime().After(i2.ModTime())
		})
		latest := candidates[0]
		info, err := os.Stat(latest)
		if err != nil {
			return nil, fmt.Errorf("%s 读取失败: %w", latest, err)
		}
		p := mschxudp.NewParser()
		count, err := p.Load(latest, false)
		if err != nil {
			return nil, fmt.Errorf("%s 解析失败: %w", name, err)
		}
		if p.InvalidEntries > 0 {
			return nil, fmt.Errorf("%s 有 %d 条记录无法解析", name, p.InvalidEntries)
		}
		if len(p.Warnings) > 0 {
			return nil, fmt.Errorf("%s 结构告警: %s", name, p.Warnings[0])
		}
		out[name] = datStat{Count: count, Size: info.Size(), Source: latest}
	}
	return out, nil
}

func loadSummaryStats(rootDir string) map[string]datStat {
	candidates := []string{
		filepath.Join(rootDir, "build_summary.json"),
		filepath.Join(rootDir, ".tmp", "dist", "build_summary.json"),
	}
	out := make(map[string]datStat)
	for _, p := range candidates {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var payload struct {
			Profiles []struct {
				File      string `json:"file"`
				Entries   int    `json:"entries"`
				SizeBytes int64  `json:"size_bytes"`
			} `json:"profiles"`
		}
		if err := json.Unmarshal(b, &payload); err != nil {
			continue
		}
		for _, pr := range payload.Profiles {
			out[pr.File] = datStat{Count: pr.Entries, Size: pr.SizeBytes, Source: p}
		}
		if len(out) > 0 {
			return out
		}
	}
	return out
}

func renderReadmeStats(stats map[string]datStat, rootDir string) string {
	var lines []string
	lines = append(lines, "| 文件 | 词条数 | 大小 | 适用场景 |")
	lines = append(lines, "|:---|---:|---:|:---|")

	scenes := map[string]string{
		"msp_lite.dat":     "系统自带微软拼音（旧版设置页，≤20 万条）",
		"msp_standard.dat": "商店新版中文输入法 App（含单字）",
		"msp_full.dat":     "商店新版 App / 全量存档、转其他输入法",
	}
	for _, name := range []string{"msp_lite.dat", "msp_standard.dat", "msp_full.dat"} {
		st, ok := stats[name]
		if !ok {
			continue
		}
		display := name
		if name == "msp_lite.dat" {
			display = "**" + name + "**"
		}
		lines = append(lines, fmt.Sprintf("| %s | %s | %s | %s |",
			display, formatCommaInt(st.Count), formatSizeHuman(st.Size), scenes[name]))
	}
	return strings.Join(lines, "\n")
}

func formatSizeHuman(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.0f KB", float64(b)/1024)
	}
	return fmt.Sprintf("~%.0f MB", float64(b)/(1024*1024))
}

func formatCommaInt(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var buf []byte
	rem := len(s) % 3
	if rem > 0 {
		buf = append(buf, s[:rem]...)
	}
	for i := rem; i < len(s); i += 3 {
		if len(buf) > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, s[i:i+3]...)
	}
	if neg {
		return "-" + string(buf)
	}
	return string(buf)
}
