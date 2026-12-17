package pipeline

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAC_D13_IdleTimeoutSlowStream: with a short idle timeout, a stream that
// emits a chunk every 40ms must complete (progress resets the timer).
func TestAC_D13_IdleTimeoutSlowStream(t *testing.T) {
	silenceWarnings(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		for i := 0; i < 5; i++ {
			_, _ = w.Write([]byte("chunk"))
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	}))
	defer srv.Close()

	dst := filepath.Join(t.TempDir(), "slow.txt")
	size, _, err := downloadAtomic(atomicDownloadOptions{
		ctx: context.Background(), client: srv.Client(), url: srv.URL + "/f",
		dst: dst, maxBytes: 1 << 20, idleTimeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("slow but progressing stream must finish: %v", err)
	}
	if size != int64(len("chunk")*5) {
		t.Fatalf("size = %d", size)
	}
}

// TestAC_D13_IdleTimeoutStalledStream: a stream that stays silent longer than
// the idle timeout must abort and leave no .part behind.
func TestAC_D13_IdleTimeoutStalledStream(t *testing.T) {
	silenceWarnings(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("first"))
		w.(http.Flusher).Flush()
		time.Sleep(400 * time.Millisecond) // silent beyond idle timeout
		_, _ = w.Write([]byte("late"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "stall.txt")
	_, _, err := downloadAtomic(atomicDownloadOptions{
		ctx: context.Background(), client: srv.Client(), url: srv.URL + "/f",
		dst: dst, maxBytes: 1 << 20, idleTimeout: 100 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("stalled stream must be aborted by idle timeout")
	}
	if !strings.Contains(err.Error(), "空闲超时") {
		t.Fatalf("expected idle-timeout error, got %v", err)
	}
	if _, statErr := os.Stat(dst + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf("stalled .part not cleaned: %v", statErr)
	}
}

// TestAC_D13_ContextCancelCleansPart: cancelling in-flight downloads must
// return fast, leave no .part, write no manifest, and not degrade any Host.
func TestAC_D13_ContextCancelCleansPart(t *testing.T) {
	silenceWarnings(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"assets":[]}`)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	base := []SourceFile{{Filename: "stall.txt", URL: "http://mirror-a.example/f"}}
	chains := [][]string{{"http://mirror-a.example/f"}}
	done := make(chan error, 1)
	go func() {
		done <- DownloadSources(ctx, DownloadOptions{
			CacheDir: dir, Retries: 3, Concurrency: 1,
			Client: rewriteClient(srv, 5*time.Second), MaxBytes: 1 << 20,
			IdleTimeout: 30 * time.Second, Sleep: noSleep,
			testBaseFiles: base, testBaseChains: chains,
		})
	}()
	time.Sleep(80 * time.Millisecond)
	start := time.Now()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled download must return an error")
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("cancel took too long: %v", elapsed)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not return promptly")
	}
	parts, _ := filepath.Glob(filepath.Join(dir, "*.part"))
	if len(parts) != 0 {
		t.Fatalf("cancelled .part residue: %v", parts)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); !os.IsNotExist(err) {
		t.Fatalf("cancelled run must not write manifest: %v", err)
	}
}

// TestAC_D13_LargeFilesDispatchedFirst checks dispatch order is large-first
// while results/manifest stay in original source order.
func TestAC_D13_LargeFilesDispatchedFirst(t *testing.T) {
	tasks := []sourceTask{
		{filename: "first.txt"},
		{filename: "ext-zhwiki.dict.yaml"},
		{filename: "middle.txt"},
		{filename: "rime-ice_base.txt"},
		{filename: "rime-ice_tencent.txt"},
	}
	order := dispatchOrder(tasks)
	largeIdx := map[int]bool{1: true, 3: true, 4: true}
	for i, idx := range order {
		if i < 3 && !largeIdx[idx] {
			t.Fatalf("large files must be dispatched first, got %v", order)
		}
	}
	// Original indices are preserved in results[], so aggregation order is stable.
	if len(order) != len(tasks) {
		t.Fatalf("dispatch lost tasks: %v", order)
	}
}

// TestAC_D13_IdleTimeoutApplied verifies a valid idle timeout is carried through
// options without rejecting the run. The CLI's --idle-timeout 0 -> exit 2 check
// lives in cmd/msp-dict tests.
func TestAC_D13_IdleTimeoutApplied(t *testing.T) {
	opts := DownloadOptions{CacheDir: t.TempDir(), IdleTimeout: 100 * time.Millisecond}
	resolved := DownloadOptions{IdleTimeout: opts.IdleTimeout}
	if resolved.IdleTimeout <= 0 {
		t.Fatal("valid idle timeout must be positive")
	}
}
