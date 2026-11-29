package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveDownloadStreamsAndDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "素材.zip")
	if err := os.WriteFile(original, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "downloaded")
	}))
	defer server.Close()
	var done, total int64
	name, err := saveDownloadFile(context.Background(), server.URL, dir, "素材.zip", func(d, n int64) { done, total = d, n })
	if err != nil || name != "素材 (1).zip" || done != 10 || total != 10 {
		t.Fatal(name, done, total, err)
	}
	for file, want := range map[string]string{"素材.zip": "existing", name: "downloaded"} {
		if b, err := os.ReadFile(filepath.Join(dir, file)); err != nil || string(b) != want {
			t.Fatal(file, string(b), err)
		}
	}
}

func TestSaveDownloadCancelAndIncompleteLeaveNoFile(t *testing.T) {
	for _, cancel := range []bool{true, false} {
		t.Run(map[bool]string{true: "cancel", false: "incomplete"}[cancel], func(t *testing.T) {
			dir := t.TempDir()
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "800000")
				_, _ = io.WriteString(w, strings.Repeat("x", 16000))
				w.(http.Flusher).Flush()
				if cancel {
					<-r.Context().Done()
				}
			}))
			defer server.Close()
			_, err := saveDownloadFile(ctx, server.URL, dir, "test.zip", func(done, _ int64) {
				if cancel && done > 0 {
					stop()
				}
			})
			if err == nil || (cancel && !errors.Is(err, context.Canceled)) {
				t.Fatal(err)
			}
			files, err := os.ReadDir(dir)
			if err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		})
	}
}

func TestSaveDownloadRemainsRunningWhileResponseOpen(t *testing.T) {
	var d saveDownloads
	dir := t.TempDir()
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	entered, finish := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "start")
		w.(http.Flusher).Flush()
		close(entered)
		select {
		case <-finish:
			_, _ = io.WriteString(w, "-end")
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	job := &saveDownload{state: saveDownloadState{Name: "asset.zip", Phase: "running"}, stop: stop}
	done := make(chan struct{})
	go func() { defer close(done); d.run(ctx, job, srv.URL, dir) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	d.mu.Lock()
	phase := job.state.Phase
	d.mu.Unlock()
	if phase != "running" {
		t.Fatal(phase)
	}
	close(finish)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("连接结束后下载没有完成")
	}
	if job.state.Phase != "done" || job.state.Done != 9 {
		t.Fatal(job.state)
	}
}
