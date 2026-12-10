package main

import (
	"flag"
	"strings"
	"testing"
)

func TestRunTopLevelRouting(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"no_args", nil, 0, "微软拼音词库管理工具", ""},
		{"short_help", []string{"-h"}, 0, "用法:", ""},
		{"long_help", []string{"--help"}, 0, "核心命令:", ""},
		{"help_cmd", []string{"help"}, 0, "发布流水线命令:", ""},
		{"unknown_cmd", []string{"does-not-exist"}, 2, "用法:", "未知子命令: does-not-exist"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errOut := captureRun(t, tc.args...)
			if code != tc.wantCode {
				t.Errorf("code = %d, want %d (out=%q err=%q)", code, tc.wantCode, out, errOut)
			}
			if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
				t.Errorf("stdout missing %q:\n%s", tc.wantOut, out)
			}
			if tc.wantErr != "" && !strings.Contains(errOut, tc.wantErr) {
				t.Errorf("stderr missing %q:\n%s", tc.wantErr, errOut)
			}
		})
	}
}

func TestParseMixedFlagsTable(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantErr  bool
		wantStr  string
		wantBool bool
		wantPos  []string
	}{
		{
			name:     "positional_before_flag",
			args:     []string{"file.dat", "--out", "res.txt", "-v"},
			wantStr:  "res.txt",
			wantBool: true,
			wantPos:  []string{"file.dat"},
		},
		{
			name:     "equals_syntax_mixed",
			args:     []string{"a.dat", "--out=b.txt", "extra"},
			wantStr:  "b.txt",
			wantPos:  []string{"a.dat", "extra"},
		},
		{
			name:     "bool_flag_then_positional",
			args:     []string{"-v", "only.dat"},
			wantBool: true,
			wantPos:  []string{"only.dat"},
		},
		{
			name:    "double_dash_terminator",
			args:    []string{"--out", "ok.txt", "--", "-v", "--not-a-flag"},
			wantStr: "ok.txt",
			wantPos: []string{"-v", "--not-a-flag"},
		},
		{
			name:    "unknown_flag_errors",
			args:    []string{"file.dat", "--nope"},
			wantErr: true,
		},
		{
			name:    "missing_flag_value_errors",
			args:    []string{"file.dat", "--out"},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			out := fs.String("out", "", "output")
			v := fs.Bool("v", false, "verbose")
			err := parseMixedFlags(fs, tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if *out != tc.wantStr || *v != tc.wantBool {
				t.Errorf("got out=%q v=%v, want out=%q v=%v", *out, *v, tc.wantStr, tc.wantBool)
			}
			pos := fs.Args()
			if len(pos) != len(tc.wantPos) {
				t.Fatalf("pos = %v, want %v", pos, tc.wantPos)
			}
			for i := range tc.wantPos {
				if pos[i] != tc.wantPos[i] {
					t.Errorf("pos[%d] = %q, want %q", i, pos[i], tc.wantPos[i])
				}
			}
		})
	}
}
