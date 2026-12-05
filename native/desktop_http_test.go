package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDesktopHTTPSharing(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.https = newHTTPSManager(lib.dataDir)
	change := func(body string) int {
		w := httptest.NewRecorder()
		lib.handleHTTPS(w, httptest.NewRequest("POST", "/api/https", strings.NewReader(body)))
		return w.Code
	}
	if _, ok := lib.https.state()["desktopHTTP"]; ok || change(`{"desktopHTTP":true}`) != 400 {
		t.Fatal("unexpected sharing control on standalone server")
	}
	busy, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	lib.https.desktopHTTP = &desktopHTTPListener{port: port}
	lib.https.start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/https" {
			lib.handleHTTPS(w, r)
			return
		}
		fmt.Fprint(w, "desktop")
	}))
	if change(`{"desktopHTTP":true}`) != 400 || newHTTPSManager(lib.dataDir).conf.DesktopHTTP {
		t.Fatal("occupied port must not enable sharing")
	}
	busy.Close()
	if change(`{"desktopHTTP":true}`) != 200 || !newHTTPSManager(lib.dataDir).conf.DesktopHTTP {
		t.Fatal("sharing not enabled or saved")
	}
	t.Cleanup(func() { change(`{"desktopHTTP":false}`) })
	if change(fmt.Sprintf(`{"enabled":true,"port":%d}`, port)) != 400 {
		t.Fatal("accepted conflicting HTTPS port")
	}
	address := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(b) != "desktop" {
		t.Fatal("wrong shared handler", err)
	}
	resp, err = client.Post(address+"/api/https", "application/json", strings.NewReader(`{"desktopHTTP":false}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || !strings.Contains(string(b), `"running":false`) || newHTTPSManager(lib.dataDir).conf.DesktopHTTP {
		t.Fatal("disable request failed to complete on shared listener")
	}
	if resp, err = client.Get(address); err == nil {
		resp.Body.Close()
		t.Fatal("listener remained accessible")
	}
}
