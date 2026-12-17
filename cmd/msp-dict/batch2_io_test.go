package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunWithIOIsolatedFromGlobalStreams(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{name: "help", args: []string{"--help"}, wantCode: 0, wantOut: "用法:"},
		{name: "unknown_command", args: []string{"does-not-exist"}, wantCode: 2,
			wantOut: "用法:", wantErr: "未知子命令: does-not-exist"},
		{name: "parse_bad_flag", args: []string{"parse", "--bad"}, wantCode: 2,
			wantErr: "flag provided but not defined: -bad"},
		{name: "diff_missing_flag_value", args: []string{"diff", "--top"}, wantCode: 1,
			wantErr: "flag needs an argument:"},
		{name: "patch_missing_flag_value", args: []string{"patch", "--output"}, wantCode: 1,
			wantErr: "flag needs an argument:"},
		{name: "merge_bad_flag", args: []string{"merge", "--bad"}, wantCode: 2,
			wantErr: "flag provided but not defined: -bad"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := runWithIO(tc.args, &out, &errOut)
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d (out=%q err=%q)", code, tc.wantCode, out.String(), errOut.String())
			}
			if tc.wantOut != "" && !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("stdout missing %q:\n%s", tc.wantOut, out.String())
			}
			if tc.wantErr != "" && !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr missing %q:\n%s", tc.wantErr, errOut.String())
			}
		})
	}
}

func TestRunWithIOAllAndSourcesPrecedence(t *testing.T) {
	var out, errOut bytes.Buffer
	// --all 优先：--sources 中的无效源不会进入 crawler.Pipeline.Fetch。
	// 使用不存在的目标文件把差异锁定在参数解析阶段，避免任何网络访问。
	code := runWithIO([]string{
		"crawl", "update", "--all", "--sources", "nonexistent_src",
		"--mspinyin", filepath.Join(t.TempDir(), "missing.dat"),
	}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "目标词库不存在") {
		t.Fatalf("code=%d err=%q, want 1 with missing-target error", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "未知数据源") {
		t.Fatalf("--all must ignore --sources: %s", errOut.String())
	}
}
