package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSupportJournalPersistsOnlyBoundedSafeEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "support-events.json")
	j := openSupportJournal(path)
	for range supportEventLimit {
		j.record("扫描完成")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/upload/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "private-body: permission denied"})
	})
	rr := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/upload/private-file?token=private-key", strings.NewReader("private-input"))
	r.Header.Set("Authorization", "Bearer private-token")
	j.observe(mux, mux).ServeHTTP(rr, r)
	if rr.Code != 403 || !strings.Contains(rr.Body.String(), "private-body") {
		t.Fatal("response changed")
	}
	j.flush()
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "private-") {
		t.Fatal("unexpected journal content", err)
	}
	events, failed := openSupportJournal(path).snapshot()
	if failed || len(events) != supportEventLimit || !strings.Contains(events[len(events)-1].Message, "POST /api/upload/ · HTTP 403") || !strings.Contains(events[len(events)-1].Message, "权限不足") {
		t.Fatal("missing persisted failure")
	}
}
