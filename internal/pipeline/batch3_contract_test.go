package pipeline

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestBatch3SourceListsReturnCopies(t *testing.T) {
	base := BaseFiles()
	if len(base) == 0 || base[0].Filename == "" {
		t.Fatalf("BaseFiles() = %v", base)
	}
	base[0].Filename = "tampered"
	if again := BaseFiles(); again[0].Filename == "tampered" {
		t.Fatal("BaseFiles() leaked backing array")
	}

	ext := ExtendedSources()
	if len(ext) == 0 || ext[0].Filename == "" {
		t.Fatalf("ExtendedSources() = %v", ext)
	}
	ext[0].Filename = "tampered"
	if again := ExtendedSources(); again[0].Filename == "tampered" {
		t.Fatal("ExtendedSources() leaked backing array")
	}

	mergeBase := MergeBaseFiles()
	if len(mergeBase) == 0 || mergeBase[0] == "" {
		t.Fatalf("MergeBaseFiles() = %v", mergeBase)
	}
	mergeBase[0] = "tampered"
	if again := MergeBaseFiles(); again[0] == "tampered" {
		t.Fatal("MergeBaseFiles() leaked backing array")
	}

	mergeExt := MergeExtendedFiles()
	if len(mergeExt) == 0 || mergeExt[0].Filename == "" {
		t.Fatalf("MergeExtendedFiles() = %v", mergeExt)
	}
	mergeExt[0].Filename = "tampered"
	if again := MergeExtendedFiles(); again[0].Filename == "tampered" {
		t.Fatal("MergeExtendedFiles() leaked backing array")
	}

	sizes := DefaultScaleSizes()
	if len(sizes) == 0 || sizes[0] == 0 {
		t.Fatalf("DefaultScaleSizes() = %v", sizes)
	}
	sizes[0] = -1
	if again := DefaultScaleSizes(); again[0] == -1 {
		t.Fatal("DefaultScaleSizes() leaked backing array")
	}
}

func TestBatch3MapQueries(t *testing.T) {
	for _, name := range []string{"rime-ice_tencent.txt", "rime-ice_ext.txt", "rime-frost_luna_pinyin.txt"} {
		if !IsConstantFreqSource(name) {
			t.Errorf("IsConstantFreqSource(%q) = false", name)
		}
	}
	if IsConstantFreqSource("rime-ice_base.txt") {
		t.Error("IsConstantFreqSource(rime-ice_base.txt) = true")
	}
	if !IsOptionalMergeFile("rime-frost_composite.txt") {
		t.Error("IsOptionalMergeFile(composite) = false")
	}
	if IsOptionalMergeFile("rime-ice_base.txt") {
		t.Error("IsOptionalMergeFile(base) = true")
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

func TestBatch3ParsersStreamParityAndBoundaries(t *testing.T) {
	rime := "\ufeff中国\tzhong guo\t100\n北京\tbei jing\n上海\t80\n"
	fromString, err := ParseRimeContent(rime)
	if err != nil {
		t.Fatal(err)
	}
	fromReader, err := ParseRimeFromReader(strings.NewReader(rime))
	if err != nil {
		t.Fatal(err)
	}
	if len(fromString) == 0 || len(fromString) != len(fromReader) {
		t.Fatalf("Rime parity length: %d vs %d", len(fromString), len(fromReader))
	}
	for i := range fromString {
		if fromString[i] != fromReader[i] {
			t.Fatalf("Rime parity at %d: %+v vs %+v", i, fromString[i], fromReader[i])
		}
	}

	ext := "\ufeff---\nname: x\n...\n明日方舟\tming ri fang zhou\n"
	extString, err := ParseExtendedDict(ext)
	if err != nil {
		t.Fatal(err)
	}
	extReader, err := ParseExtendedDictFromReader(strings.NewReader(ext))
	if err != nil {
		t.Fatal(err)
	}
	if len(extString) != 1 || len(extReader) != 1 || extString[0] != extReader[0] {
		t.Fatalf("extended parity: %+v vs %+v", extString, extReader)
	}

	longLine := strings.Repeat("x", 4*1024*1024+1) + "\tpy\t1\n"
	if _, err := ParseRimeFromReader(strings.NewReader(longLine)); err == nil {
		t.Fatal("ParseRimeFromReader accepted a >4MiB line")
	}
	if _, err := ParseExtendedDictFromReader(io.MultiReader(strings.NewReader("---\n...\n"), strings.NewReader(longLine))); err == nil {
		t.Fatal("ParseExtendedDictFromReader accepted a >4MiB line")
	}
	if _, err := ParseRimeFromReader(&batch3FailAfterReader{data: []byte("中国\tzhong guo\t100\n")}); err == nil {
		t.Fatal("ParseRimeFromReader ignored a reader error")
	}
}
