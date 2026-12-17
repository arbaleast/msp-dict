package crawler

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBatch1ScelDownloadRejectsOversizedBody(t *testing.T) {
	dl := NewScelDownloader("")
	dl.Client = &http.Client{Transport: mockScelRT(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(bytes.NewReader(bytes.Repeat([]byte{'x'}, int(maxSCELBytes)+2))),
		}, nil
	})}
	dir := t.TempDir()
	if _, err := dl.DownloadByID("123", "oversized", dir); err == nil {
		t.Fatal("expected error for body larger than maxSCELBytes")
	} else if !strings.Contains(err.Error(), "超过") && !strings.Contains(err.Error(), "过大") {
		t.Fatalf("error should state the size limit: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("oversized response must not be written: %v", entries)
	}
}

func TestBatch1SaveScheduleStateAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state.json")
	st := ScheduleState{LastRun: "2026-01-02T03:04:05Z", FetchedCount: 7, ImportedCount: 3}
	if err := SaveScheduleState(path, st); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"last_run\": \"2026-01-02T03:04:05Z\",\n  \"fetched_count\": 7,\n  \"imported_count\": 3\n}"
	if string(b) != want {
		t.Fatalf("state bytes mismatch:\n got %q\nwant %q", b, want)
	}
	parts, err := filepath.Glob(filepath.Join(dir, "nested", "*.part"))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 0 {
		t.Fatalf(".part residue: %v", parts)
	}
}
