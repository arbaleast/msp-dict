//go:build ignore

// check_docs.go performs a fully offline audit of Markdown links and anchors.
// It is invoked by verify.sh via `go run scripts/check_docs.go` and is excluded
// from normal builds/tests by the build tag above. Only the Go standard library
// is used; no network requests are ever made.
package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

type finding struct {
	file   string
	line   int
	target string
	reason string
}

var (
	linkRe    = regexp.MustCompile(`!?\[[^]]*\]\(([^)\s]+)(?:\s+[^)]*)?\)`)
	htmlHref  = regexp.MustCompile(`<a\s[^>]*\bhref\s*=\s*["']([^"']+)["']`)
	htmlNamed = regexp.MustCompile(`<a\s[^>]*\b(?:id|name)\s*=\s*["']([^"']+)["']`)
	headingRe = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	dateRe    = regexp.MustCompile(`<!--\s*BUILD_DATE:\s*[^>]*-->`)
)

const (
	readme = "README.md"
	contentRoot = "docs/content"
)

func main() {
	issues := []finding{}
	files := []string{}
	if _, err := os.Stat(readme); err == nil {
		files = append(files, readme)
	}
	err := filepath.WalkDir(contentRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".md") {
			files = append(files, filepath.ToSlash(p))
		}
		return nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "check_docs: 扫描 %s 失败: %v\n", contentRoot, err)
		os.Exit(1)
	}

	anchorCache := map[string]map[string]bool{}
	linksChecked, anchorsChecked := 0, 0

	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			issues = append(issues, finding{file, 0, "", "读取失败: " + err.Error()})
			continue
		}
		text := string(raw)
		clean := stripCode(text)

		// README automation contract guards.
		if file == readme {
			for _, m := range []string{
				"<!-- TAGLINE:START -->", "<!-- TAGLINE:END -->",
				"<!-- STATS:START -->", "<!-- STATS:END -->",
			} {
				if strings.Count(text, m) != 1 {
					issues = append(issues, finding{file, 0, m, "自动化标记必须恰好出现 1 次"})
				}
			}
			if len(dateRe.FindAllString(text, -1)) == 0 {
				issues = append(issues, finding{file, 0, "BUILD_DATE", "缺少 <!-- BUILD_DATE: ... --> 标记"})
			}
		}

		cleanLines := strings.Split(clean, "\n")
		for i, line := range cleanLines {
			lineNo := i + 1
			for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
				target, frag, skip := resolveTarget(file, m[1])
				if skip {
					continue
				}
				linksChecked++
				if _, err := os.Stat(target); err != nil {
					issues = append(issues, finding{file, lineNo, m[1], "本地目标不存在: " + target})
					continue
				}
				if frag == "" {
					continue
				}
				if !strings.EqualFold(filepath.Ext(target), ".md") {
					continue
				}
				set, ok := anchorCache[target]
				if !ok {
					set = collectAnchors(target)
					anchorCache[target] = set
				}
				anchorsChecked++
				decoded, err := url.PathUnescape(frag)
				if err != nil {
					decoded = frag
				}
				if !set[decoded] {
					issues = append(issues, finding{file, lineNo, m[1], "锚点不存在于 " + target + ": " + decoded})
				}
			}
			for _, m := range htmlHref.FindAllStringSubmatch(line, -1) {
				target, frag, skip := resolveTarget(file, m[1])
				if skip {
					continue
				}
				linksChecked++
				if _, err := os.Stat(target); err != nil {
					issues = append(issues, finding{file, lineNo, m[1], "本地目标不存在: " + target})
					continue
				}
				if frag == "" || !strings.EqualFold(filepath.Ext(target), ".md") {
					continue
				}
				set, ok := anchorCache[target]
				if !ok {
					set = collectAnchors(target)
					anchorCache[target] = set
				}
				anchorsChecked++
				if !set[frag] {
					issues = append(issues, finding{file, lineNo, m[1], "锚点不存在于 " + target + ": " + frag})
				}
			}
		}
	}

	if len(issues) > 0 {
		for _, f := range issues {
			loc := f.file
			if f.line > 0 {
				loc = fmt.Sprintf("%s:%d", f.file, f.line)
			}
			fmt.Printf("%s -> %s (%s)\n", loc, f.target, f.reason)
		}
		fmt.Fprintf(os.Stderr, "check_docs: FAIL — %d 项问题\n", len(issues))
		os.Exit(1)
	}
	fmt.Printf("check_docs: PASS — 文件 %d，本地链接 %d，锚点 %d\n", len(files), linksChecked, anchorsChecked)
}

// stripFences blanks fenced code block lines while preserving line numbers.
func stripFences(text string) string {
	lines := strings.Split(text, "\n")
	fence := ""
	out := make([]string, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			out[i] = strings.Repeat(" ", len(line))
			continue
		}
		if strings.HasPrefix(trimmed, "```") {
			fence = "```"
		} else if strings.HasPrefix(trimmed, "~~~") {
			fence = "~~~"
		}
		if fence != "" {
			out[i] = strings.Repeat(" ", len(line))
			continue
		}
		out[i] = line
	}
	return strings.Join(out, "\n")
}

// stripCode replaces fenced blocks and inline code spans with spaces while
// preserving line numbers and byte offsets, so findings keep accurate lines.
func stripCode(text string) string {
	lines := strings.Split(stripFences(text), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			lines[i] = blankInlineCode(line)
		}
	}
	return strings.Join(lines, "\n")
}

func blankInlineCode(line string) string {
	b := []byte(line)
	for i := 0; i < len(b); {
		if b[i] != '`' {
			i++
			continue
		}
		j := i + 1
		for j < len(b) && b[j] == '`' {
			j++
		}
		ticks := j - i
		close := strings.Index(string(b[j:]), strings.Repeat("`", ticks))
		if close < 0 {
			i = j
			continue
		}
		end := j + close + ticks
		for k := i; k < end; k++ {
			b[k] = ' '
		}
		i = end
	}
	return string(b)
}

// resolveTarget maps a Markdown link target to a local file path.
func resolveTarget(baseFile, raw string) (target, frag string, skip bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return "", "", true
	}
	u := fields[0]
	lower := strings.ToLower(u)
	for _, p := range []string{"http://", "https://", "mailto:", "tel:", "data:", "//"} {
		if strings.HasPrefix(lower, p) {
			return "", "", true
		}
	}
	if strings.HasPrefix(u, "#") {
		return filepath.ToSlash(baseFile), strings.TrimPrefix(u, "#"), false
	}
	if i := strings.Index(u, "#"); i >= 0 {
		frag = u[i+1:]
		u = u[:i]
	}
	if u == "" {
		return filepath.ToSlash(baseFile), frag, false
	}
	var abs string
	if strings.HasPrefix(u, "/") {
		rel := strings.TrimPrefix(u, "/")
		if strings.HasPrefix(rel, "docs/") {
			abs = filepath.Join(contentRoot, rel)
		} else {
			cand := filepath.Join("docs/static", rel)
			if _, err := os.Stat(cand); err == nil {
				abs = cand
			} else {
				abs = filepath.Join("docs", rel)
			}
		}
	} else {
		base := "."
		if baseFile != readme {
			base = filepath.Dir(baseFile)
		}
		abs = filepath.Join(base, u)
	}
	abs = filepath.Clean(abs)
	for _, cand := range candidates(abs) {
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return filepath.ToSlash(cand), frag, false
		}
	}
	return filepath.ToSlash(abs), frag, false
}

func candidates(abs string) []string {
	return []string{
		abs,
		abs + ".md",
		filepath.Join(abs, "index.md"),
		filepath.Join(abs, "_index.md"),
	}
}

// collectAnchors returns GitHub/Goldmark-compatible slugs plus explicit HTML anchors.
func collectAnchors(file string) map[string]bool {
	set := map[string]bool{}
	raw, err := os.ReadFile(file)
	if err != nil {
		return set
	}
	// Goldmark keeps inline-code text when deriving heading IDs (`1→5` -> 15),
	// so only fenced blocks are blanked here; inline code stays visible to slugify.
	clean := stripFences(string(raw))
	for _, m := range htmlNamed.FindAllStringSubmatch(string(raw), -1) {
		set[m[1]] = true
	}
	seen := map[string]int{}
	for _, line := range strings.Split(clean, "\n") {
		m := headingRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		base := slugify(m[1])
		if base == "" {
			continue
		}
		n := seen[base]
		seen[base] = n + 1
		if n == 0 {
			set[base] = true
		} else {
			set[fmt.Sprintf("%s-%d", base, n)] = true
		}
	}
	return set
}

func slugify(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "*", "")
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		default:
			// punctuation is dropped, no dash inserted
		}
	}
	return strings.Trim(b.String(), "-")
}
