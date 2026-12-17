package pipeline

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBatch1SharedFileDigest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "digest.bin")
	data := []byte("msp-dict batch1 digest fixture")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	sha, size, err := fileDigest(p)
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(data)) {
		t.Fatalf("size = %d, want %d", size, len(data))
	}
	if sha != "4aa89dbe0070bbbff6e5a3ec7de7d726a57e1c6099d34bd1bbfb593a8403e7ab" {
		t.Fatalf("unexpected digest: %s", sha)
	}
}

func TestBatch1Sha256FileMatchesSharedDigest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "digest.bin")
	if err := os.WriteFile(p, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, _, err := fileDigest(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := sha256File(p)
	if err != nil || got != want {
		t.Fatalf("sha256File = %q, %v; want %q", got, err, want)
	}
}
