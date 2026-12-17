//go:build ignore

// check_yaml.go is a degraded, zero-dependency fallback for workflow YAML
// syntax checks. It is used only when no actionlint/python3-yaml/ruby/js-yaml
// is available locally, and is never treated as a full YAML parse.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	files := os.Args[1:]
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "check_yaml: 未收到待校验文件")
		os.Exit(1)
	}
	issues := []string{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			issues = append(issues, fmt.Sprintf("%s: 读取失败: %v", file, err))
			continue
		}
		issues = append(issues, checkFile(file, string(raw))...)
	}
	if len(issues) > 0 {
		for _, s := range issues {
			fmt.Fprintln(os.Stderr, "check_yaml: "+s)
		}
		fmt.Fprintf(os.Stderr, "check_yaml [降级] FAIL — %d 项结构问题（仅最小检查，非完整 YAML 解析）\n", len(issues))
		os.Exit(1)
	}
	fmt.Printf("check_yaml [降级/非完整解析]: PASS — %d 个文件通过最小结构检查（缩进/Tab/引号/表达式配对）\n", len(files))
}

func checkFile(file, text string) []string {
	issues := []string{}
	lines := strings.Split(text, "\n")
	inBlock := false
	blockIndent := 0
	for i, line := range lines {
		no := i + 1
		trimmed := strings.TrimSpace(line)
		leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		indent := len(line) - len(strings.TrimLeft(line, " "))

		if inBlock {
			if trimmed == "" || indent > blockIndent {
				continue
			}
			inBlock = false
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(leading, "\t") {
			issues = append(issues, fmt.Sprintf("%s:%d: 缩进含 Tab（YAML 不允许）", file, no))
			continue
		}
		if indent%2 != 0 {
			issues = append(issues, fmt.Sprintf("%s:%d: 缩进 %d 非 2 的倍数", file, no, indent))
			continue
		}
		if strings.Count(trimmed, "{{") != strings.Count(trimmed, "}}") {
			issues = append(issues, fmt.Sprintf("%s:%d: GitHub 表达式 {{ }} 不配对", file, no))
		}
		for _, q := range []string{"\"", "'"} {
			if strings.Count(trimmed, q)%2 != 0 {
				issues = append(issues, fmt.Sprintf("%s:%d: 引号 %s 不配对", file, no, q))
			}
		}
		if strings.HasSuffix(trimmed, "|") || strings.HasSuffix(trimmed, "|-") ||
			strings.HasSuffix(trimmed, "|+") || strings.HasSuffix(trimmed, ">") ||
			strings.HasSuffix(trimmed, ">-") || strings.HasSuffix(trimmed, ">+") {
			inBlock = true
			blockIndent = indent
		}
	}
	return issues
}
