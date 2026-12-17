package mschxudp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchNoOpOutputByteIdentical(t *testing.T) {
	dir := t.TempDir()
	entries := []DictEntry{
		{Text: "中国", Pinyin: "zhongguo", Rank: 1},
		{Text: "北京", Pinyin: "beijing", Rank: 1},
	}
	base := buildTestBaseDAT(t, dir, "base.dat", entries)
	baseline, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	drop := writeRuleFile(t, dir, "drop.txt", "不存在词条\nnope\t不存在\n")
	out := filepath.Join(dir, "out.dat")
	opts := DefaultPatchOptions()
	opts.BasePath = base
	opts.OutputPath = out
	opts.DropFiles = []string{drop}
	if _, err := PatchFile(opts); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, baseline) {
		t.Fatalf("no-op patch changed bytes: got %d bytes, want %d bytes", len(got), len(baseline))
	}
}

func TestWriteAtomicValidatedDATRejectsInvalidWithoutOverwrite(t *testing.T) {
	dir := t.TempDir()
	data, err := serializePatchEntries([]DictEntry{{Text: "中国", Pinyin: "zhongguo", Rank: 1}}, 1700000000)
	if err != nil {
		t.Fatal(err)
	}
	entries := []DictEntry{{Text: "中国", Pinyin: "zhongguo", Rank: 1}}
	out := filepath.Join(dir, "out.dat")
	if err := writeAtomicValidatedDAT(out, data, entries); err != nil {
		t.Fatalf("valid write failed: %v", err)
	}
	baseline, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	bad := append([]byte(nil), data...)
	bad[4] ^= 0xff
	err = writeAtomicValidatedDAT(out, bad, entries)
	if err == nil || !strings.Contains(err.Error(), "输出词库未通过校验") {
		t.Fatalf("invalid write error = %v, want validation failure", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, baseline) {
		t.Fatal("validation failure overwrote output file")
	}
	left, err := filepath.Glob(filepath.Join(dir, ".msp-dict-patch-*.tmp"))
	if err != nil || len(left) != 0 {
		t.Fatalf("temporary files left behind: %v, err=%v", left, err)
	}
}
