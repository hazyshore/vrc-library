package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImportFlowContinuesAfterRequestEnds(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	project := filepath.Join(root, "FixtureProject")
	backupDir := filepath.Join(root, "backups")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.MkdirAll(project, 0o755))
	check(os.MkdirAll(filepath.Dir(vccSettingsPath()), 0o755))
	settings, err := json.Marshal(map[string]any{"userProjects": []string{project}, "projectBackupPath": backupDir})
	check(err)
	check(os.WriteFile(vccSettingsPath(), settings, 0o600))
	pkg := filepath.Join(root, "fixture.unitypackage")
	writePackage(t, pkg, map[string][2]string{gPrefab: {"Assets/Fixture.prefab", "%YAML 1.1\nGameObject:"}})
	allowDownload := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-allowDownload:
			http.ServeFile(w, r, pkg)
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		modMu.Lock()
		if modCurrent != nil && modCurrent.flow != nil {
			modCurrent.stop()
			modCurrent = nil
		}
		modMu.Unlock()
	})
	base := server.URL + "/"
	app := &desktopApp{dataDir: root, cfg: config{Mode: "server", Server: base}}
	call := func(method, route string, body any, want int) map[string]any {
		t.Helper()
		data, err := json.Marshal(body)
		check(err)
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(method, route, bytes.NewReader(data)).WithContext(ctx)
		req.Header.Set("Origin", server.URL)
		req.Header.Set("X-VRC-Desktop", "1")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		cancel() // The WebView page can go away immediately after receiving the response.
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, route, w.Code, want, w.Body.String())
		}
		var response struct{ Flow map[string]any }
		check(json.Unmarshal(w.Body.Bytes(), &response))
		return response.Flow
	}
	start := map[string]any{"action": "start", "base": base, "path": project, "ticket": "vd_fixture_ticket_for_import", "backup": true,
		"title": "Fixture", "packages": []modPackage{{File: "first.unitypackage"}, {File: "second.unitypackage"}}}
	flow := call("POST", importFlowAPI, start, 200)
	id := flow["id"]
	call("POST", importFlowAPI, start, 409)
	if got := call("GET", importFlowAPI+"?base="+url.QueryEscape(base+"another-library/"), nil, 200); got != nil {
		t.Fatal("a different library must not receive the current import", got)
	}
	close(allowDownload)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		flow = call("GET", importFlowAPI+"?base="+url.QueryEscape(base), nil, 200)
		if flow != nil && (flow["phase"] == "manual" || flow["phase"] == "failed") {
			break
		}
	}
	if flow == nil || flow["id"] != id || flow["phase"] != "manual" || flow["path"] != project {
		t.Fatalf("the same workflow should reach manual Unity handoff after page navigation: %+v", flow)
	}
	backup := flow["backup"].(map[string]any)["file"].(string)
	check(func() error { _, err := os.Stat(filepath.Join(backupDir, backup)); return err }())
	paths := flow["result"].(map[string]any)["packagePaths"].([]any)
	if len(paths) != 2 || len(app.readHistory()) != 0 {
		t.Fatal("manual handoff should retain both cached packages without reporting success", flow)
	}
	for _, path := range paths {
		if filepath.Dir(path.(string)) != app.cacheDir() {
			t.Fatal("unexpected import cache location", path)
		}
	}
	call("POST", importFlowAPI, map[string]any{"action": "cancel", "base": base, "id": id}, 200)
	if got := call("POST", importFlowAPI, map[string]any{"action": "dismiss", "base": base, "id": id}, 200); got != nil {
		t.Fatal("dismissed import remains visible", got)
	}
}
