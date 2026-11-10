package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBulkDownloadYieldsToThumbnailsAndKeepsRange(t *testing.T) {
	var priority downloadPriority
	started, release, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		<-exited
	}()
	h := priority.interactive(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = w.Write([]byte("preview"))
	})
	go func() {
		defer close(exited)
		h(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/thumb", nil))
	}()
	<-started
	data := []byte("1234567890")
	req := httptest.NewRequest(http.MethodGet, "/raw", nil)
	req.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Header().Set("Content-Type", "application/octet-stream")
		priority.serve(w, req, time.Time{}, bytes.NewReader(data))
	}()
	select {
	case <-done:
		t.Fatal("缩略图发送期间应给下载让路")
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("缩略图结束后下载没有继续")
	}
	if w.Code != http.StatusPartialContent || w.Body.String() != "345" || w.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (bulkDownloadReader{ctx, &priority, bytes.NewReader(data)}).Read(make([]byte, 10)); err != context.Canceled {
		t.Fatal(err)
	}
}
