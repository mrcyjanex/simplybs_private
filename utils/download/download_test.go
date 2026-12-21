package download

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnsureDownloadFileSkipsValidFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	content := []byte("hello")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	expectedHash, err := FileSHA256(path)
	if err != nil {
		t.Fatalf("hash file: %v", err)
	}

	if err := EnsureDownloadFile("test", path, "https://example.com/test.txt", expectedHash); err != nil {
		t.Fatalf("expected skip, got error: %v", err)
	}
}

func TestEnsureDownloadFileRejectsInvalidHash(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(path, []byte("hello"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	err := EnsureDownloadFile("test", path, "https://invalid.test/no-such-file", "0000000000000000000000000000000000000000000000000000000000000000")
	if err == nil {
		t.Fatal("expected download error for invalid hash and unreachable URL")
	}

	if _, statErr := os.Stat(path); statErr == nil {
		t.Fatal("expected stale file to be removed before re-download attempt")
	}
}

func TestDownloadFileTimesOutWhenServerStalls(t *testing.T) {
	oldHeader := downloadHeaderTimeout
	oldIdle := downloadIdleTimeout
	oldClient := defaultHTTPClient
	downloadHeaderTimeout = 200 * time.Millisecond
	downloadIdleTimeout = 200 * time.Millisecond
	defaultHTTPClient = newDownloadHTTPClient()
	t.Cleanup(func() {
		downloadHeaderTimeout = oldHeader
		downloadIdleTimeout = oldIdle
		defaultHTTPClient = oldClient
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Errorf("response writer cannot hijack")
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		defer conn.Close()
		// Accept the request and never send a response.
		buf := make([]byte, 1024)
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		_, _ = conn.Read(buf)
		time.Sleep(2 * time.Second)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	path := filepath.Join(dir, "stalled.bin")
	start := time.Now()
	_, err := downloadWithResume(path, srv.URL, "00")
	if err == nil {
		t.Fatal("expected stalled download to fail")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("stalled download took too long: %s (%v)", time.Since(start), err)
	}
	if !strings.Contains(err.Error(), "timeout") && !strings.Contains(err.Error(), "stalled") && !strings.Contains(err.Error(), "deadline") {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, statErr := os.Stat(path); statErr == nil {
		t.Fatal("stalled download should not leave a finished file")
	}
}

func TestDownloadFileReadsBody(t *testing.T) {
	body := []byte("simplybs-download")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("missing User-Agent")
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	path := filepath.Join(dir, "ok.bin")
	sumBytes := sha256.Sum256(body)
	sum := hex.EncodeToString(sumBytes[:])
	if err := DownloadFile("ok", path, srv.URL, sum, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("got %q", got)
	}
}

func TestIdleTimeoutReaderKeepsCompletedRead(t *testing.T) {
	for i := 0; i < 300; i++ {
		r := &idleTimeoutReader{
			r:       strings.NewReader("payload"),
			closer:  io.NopCloser(strings.NewReader("")),
			timeout: time.Nanosecond,
		}
		buf := make([]byte, 16)
		n, err := r.Read(buf)
		if n == 0 && err != nil && strings.Contains(err.Error(), "stalled") {
			t.Fatalf("completed read discarded on attempt %d: %v", i, err)
		}
		if n > 0 && string(buf[:n]) != "payload" {
			t.Fatalf("got %q", buf[:n])
		}
	}
}

func TestShouldResetRetryCount(t *testing.T) {
	dir := t.TempDir()
	partial := filepath.Join(dir, "partial.bin")

	if shouldResetRetryCount(fmt.Errorf("network"), partial, 0, 0) {
		t.Fatal("expected no reset without progress")
	}

	if err := os.WriteFile(partial, make([]byte, 128), 0644); err != nil {
		t.Fatalf("write partial: %v", err)
	}
	if !shouldResetRetryCount(fmt.Errorf("network"), partial, 0, 128) {
		t.Fatal("expected reset when partial file remains")
	}

	if err := os.Remove(partial); err != nil {
		t.Fatalf("remove partial: %v", err)
	}
	if shouldResetRetryCount(fmt.Errorf("%w: expected x, got y", ErrHashMismatch), partial, 0, 128) {
		t.Fatal("hash mismatch must not reset retry count")
	}
}
