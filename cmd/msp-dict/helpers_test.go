package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/arbaleast/msp-dict/internal/mschxudp"
	"github.com/arbaleast/msp-dict/internal/pipeline"
)

// captureRun invokes run(args) in-process while capturing stdout and stderr.
// Do not call t.Parallel() in tests that use captureRun.
func captureRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldOut := os.Stdout
	oldErr := os.Stderr

	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		_ = rOut.Close()
		_ = wOut.Close()
		t.Fatal(err)
	}

	os.Stdout = wOut
	os.Stderr = wErr
	t.Cleanup(func() {
		os.Stdout = oldOut
		os.Stderr = oldErr
	})

	outCh := make(chan string, 1)
	errCh := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, rOut)
		_ = rOut.Close()
		outCh <- buf.String()
	}()
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, rErr)
		_ = rErr.Close()
		errCh <- buf.String()
	}()

	code := run(args)
	_ = wOut.Close()
	_ = wErr.Close()
	os.Stdout = oldOut
	os.Stderr = oldErr

	return code, <-outCh, <-errCh
}

func writeSyntheticDAT(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	b, err := mschxudp.NewBuilder(1700000000, mschxudp.RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AddWord("中国", "zhongguo", 500, "base")
	b.AddWord("北京", "beijing", 400, "base")
	b.AddWord("人工智能", "rengongzhineng", 300, "base")
	b.AddWord("的", "de", 999, "base")
	if err := b.Save(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeSyntheticCache(t *testing.T, cacheDir string) {
	t.Helper()
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range pipeline.MergeBaseFiles() {
		if pipeline.IsOptionalMergeFile(name) {
			continue
		}
		content := "中国\tzhong guo\t100\n"
		if name == "rime-ice_base.txt" {
			content = "中国\tzhong guo\t500\n北京\tbei jing\t400\n上海\tshang hai\t300\n的\tde\t999\n"
		}
		if err := os.WriteFile(filepath.Join(cacheDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ext := "---\nname: moegirl\n...\n明日方舟\tming ri fang zhou\n"
	if err := os.WriteFile(filepath.Join(cacheDir, "ext-moegirl.dict.yaml"), []byte(ext), 0o644); err != nil {
		t.Fatal(err)
	}
}
