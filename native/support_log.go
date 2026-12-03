package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const supportEventLimit = 200

type supportEvent struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

type supportJournal struct {
	mu          sync.Mutex
	path        string
	events      []supportEvent
	timer       *time.Timer
	writeFailed bool
}

func openSupportJournal(path string) *supportJournal {
	j := &supportJournal{path: path}
	if info, err := os.Stat(path); err == nil && info.Size() < 256<<10 {
		if data, err := os.ReadFile(path); err == nil {
			var events []supportEvent
			if json.Unmarshal(data, &events) == nil {
				j.events = events[max(0, len(events)-supportEventLimit):]
			}
		}
	}
	return j
}

// Only pass fixed labels, registered route patterns and numeric measurements.
func (j *supportJournal) record(message string) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.events) == supportEventLimit {
		copy(j.events, j.events[1:])
		j.events = j.events[:supportEventLimit-1]
	}
	j.events = append(j.events, supportEvent{time.Now().UTC(), message})
	if j.timer == nil {
		j.timer = time.AfterFunc(2*time.Second, j.flush)
	}
}

func (j *supportJournal) flush() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.timer == nil {
		return
	}
	j.timer.Stop()
	j.timer = nil
	j.writeFailed = writeJSONAtomic(j.path, j.events) != nil
}

func (j *supportJournal) snapshot() ([]supportEvent, bool) {
	if j == nil {
		return nil, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]supportEvent(nil), j.events...), j.writeFailed
}

type supportResponse struct {
	http.ResponseWriter
	status int
	reason string
}

// Keep the reason category only. Handlers often include a path or an upstream
// error in the message they show to the person who made the request.
func classifySupportResponse(w http.ResponseWriter, value any) {
	for {
		if observed, ok := w.(*supportResponse); ok {
			var detail string
			switch message := value.(type) {
			case map[string]string:
				detail = message["error"]
			case map[string]any:
				detail, _ = message["error"].(string)
			}
			if detail != "" {
				observed.reason = supportIssue("请求", detail)
			}
			return
		}
		wrapped, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return
		}
		w = wrapped.Unwrap()
	}
}

func (w *supportResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *supportResponse) WriteHeader(code int) {
	if w.status == 0 && code >= 200 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *supportResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(data)
}

func (j *supportJournal) observe(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if j == nil || !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		response := &supportResponse{ResponseWriter: w}
		next.ServeHTTP(response, r)
		elapsed := time.Since(start)
		if response.status < 400 && elapsed < 5*time.Second {
			return
		}
		_, route := mux.Handler(r)
		if !strings.HasPrefix(route, "/api/") {
			route = "/api/(未注册)"
		}
		status := response.status
		if status == 0 {
			status = http.StatusOK
		}
		method := r.Method
		switch method {
		case "GET", "POST", "HEAD", "PUT", "PATCH", "DELETE", "OPTIONS":
		default:
			method = "其他"
		}
		message := fmt.Sprintf("%s %s · HTTP %d · %d ms", method, route, status, elapsed.Milliseconds())
		if response.reason != "" && response.reason != "请求失败" {
			message += " · " + response.reason
		}
		j.record(message)
	})
}
