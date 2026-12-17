package mschxudp

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBatch3DefaultProbesReturnsCopy(t *testing.T) {
	got := DefaultProbes()
	if len(got) != 2 || got[0].Word == "" {
		t.Fatalf("DefaultProbes() = %v", got)
	}
	got[0].Word = "tampered"
	if again := DefaultProbes(); again[0].Word == "tampered" {
		t.Fatal("DefaultProbes() leaked backing array")
	}
}

func TestBatch3ReasonLabel(t *testing.T) {
	if got := ReasonLabel("empty_word"); got != "空词条" {
		t.Fatalf("ReasonLabel(empty_word) = %q", got)
	}
	if got := ReasonLabel("unknown"); got != "" {
		t.Fatalf("ReasonLabel(unknown) = %q", got)
	}
}

func TestBatch3CommonPinyinEncapsulated(t *testing.T) {
	if got, ok := CommonPinyinOf("〇"); !ok || got != "ling" {
		t.Fatalf("CommonPinyinOf(〇) = %q, %v", got, ok)
	}
	if _, ok := CommonPinyinOf("not-present"); ok {
		t.Fatal("CommonPinyinOf(not-present) = true")
	}
	all := CommonPinyin()
	all["〇"] = "tampered"
	if got, _ := CommonPinyinOf("〇"); got == "tampered" {
		t.Fatal("CommonPinyin() leaked backing map")
	}
}

type batch3FailAfterReader struct {
	data []byte
	done bool
}

func (r *batch3FailAfterReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, errors.New("reader boom")
	}
	r.done = true
	return copy(p, r.data), nil
}

func TestBatch3AddFromTextReaderParityAndError(t *testing.T) {
	content := "\ufeff# comment\n中国\tzhongguo\t100\n\t\t1\n北京\tbeijing\t90\tmoegirl\n"
	path := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := TextFilterOptions{}
	viaFile, err := NewBuilder(0, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := viaFile.AddFromTextFile(path, opts); err != nil {
		t.Fatal(err)
	}
	viaReader, err := NewBuilder(0, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := viaReader.AddFromText(strings.NewReader(content), opts); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(viaFile.Words, viaReader.Words) {
		t.Fatalf("reader/file mismatch: %+v vs %+v", viaReader.Words, viaFile.Words)
	}

	broken, err := NewBuilder(0, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broken.AddFromText(&batch3FailAfterReader{data: []byte("中国\tzhongguo\t100\n")}, opts); err == nil {
		t.Fatal("AddFromText ignored a reader error")
	}
}
