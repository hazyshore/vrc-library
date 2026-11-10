package main

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

// 大文件按小块发送。当前有缩略图或列表要回传时，先让这些小请求通过。
// 只锁调度状态，文件读写和网络传输不持有锁。
type downloadPriority struct {
	mu         sync.Mutex
	active     int
	ready      chan struct{}
	quietUntil time.Time
}

func (p *downloadPriority) interactive(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		if p.active == 0 {
			p.ready = make(chan struct{})
		}
		p.active++
		p.mu.Unlock()
		defer func() {
			p.mu.Lock()
			p.active--
			if p.active == 0 {
				p.quietUntil = time.Now().Add(120 * time.Millisecond)
				close(p.ready)
			}
			p.mu.Unlock()
		}()
		handler(w, r)
	}
}

func (p *downloadPriority) wait(ctx context.Context) error {
	limit := time.Now().Add(350 * time.Millisecond)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		p.mu.Lock()
		active, ready, wait := p.active, p.ready, time.Until(p.quietUntil)
		p.mu.Unlock()
		remaining := time.Until(limit)
		if remaining <= 0 || (active == 0 && wait <= 0) {
			return nil
		}
		if active != 0 {
			wait = remaining
		} else {
			ready = nil
		}
		wait = min(wait, remaining)
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ready:
			t.Stop()
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		}
	}
}

type bulkDownloadReader struct {
	ctx      context.Context
	priority *downloadPriority
	io.Reader
}

func (r bulkDownloadReader) Read(b []byte) (int, error) {
	if err := r.priority.wait(r.ctx); err != nil {
		return 0, err
	}
	return r.Reader.Read(b[:min(len(b), 16<<10)])
}

type bulkDownloadSeeker struct {
	bulkDownloadReader
	io.Seeker
}

func (p *downloadPriority) serve(w http.ResponseWriter, r *http.Request, modified time.Time, src io.ReadSeeker) {
	w.Header().Set("X-Accel-Buffering", "no")
	http.ServeContent(w, r, "", modified, bulkDownloadSeeker{bulkDownloadReader{r.Context(), p, src}, src})
}
