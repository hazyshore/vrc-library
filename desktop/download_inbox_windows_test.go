package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testInbox(t *testing.T) *desktopApp {
	t.Helper()
	a := &desktopApp{dataDir: t.TempDir(), current: "http://library.example/catalog/"}
	a.inbox.file = filepath.Join(a.dataDir, "inbox.json")
	a.inbox.state = inboxState{Folders: map[string]*inboxFolder{}, Removed: map[string]bool{}}
	a.inbox.grants = map[string]inboxGrant{}
	a.inbox.history = map[string]bool{}
	return a
}
func TestDownloadInboxWatch(t *testing.T) {
	a := testInbox(t)
	b := &a.inbox
	root := t.TempDir()
	put := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("existing.zip")
	put("paused.zip")
	put("paused.zip.baiduyun.p.downloading")
	b.add(root, false)
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); b.watch(ctx, 20*time.Millisecond) }()
	defer func() { cancel(); <-stopped }()
	wait := func(check func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
			b.Lock()
			ok := check()
			b.Unlock()
			if ok {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("watch state did not converge")
	}
	folder := b.state.Folders[inboxKey(root)]
	wait(func() bool { return folder.Initialized })
	put("discard.txt")
	put("download.zip.crdownload")
	if err := os.Mkdir(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "download.zip.crdownload"), filepath.Join(root, "sub", "download.zip")); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return len(b.rows()) == 1 })
	b.Lock()
	if b.rows()[0].Name != "download.zip" {
		t.Fatal(b.rows())
	}
	b.Unlock()
	if err := os.Remove(filepath.Join(root, "paused.zip.baiduyun.p.downloading")); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return len(b.rows()) == 2 })
	put("ours.7z")
	b.excludeExport(filepath.Join(root, "ours.7z"))
	cancel()
	<-stopped
	data, err := os.ReadFile(b.file)
	if err != nil {
		t.Fatal(err)
	}
	next := testInbox(t)
	if err = json.Unmarshal(data, &next.inbox.state); err != nil {
		t.Fatal(err)
	}
	again := next.inbox.state.Folders[inboxKey(root)]
	next.inbox.scan(context.Background(), again)
	if len(next.inbox.rows()) != 2 || again.Files["ours.7z"].State != "handled" {
		t.Fatal("restart changed pending downloads")
	}
	next.inbox.history[inboxKey(root)] = true
	next.inbox.scan(context.Background(), again)
	if len(next.inbox.rows()) != 3 {
		t.Fatal("history scan should add only existing.zip")
	}
}
func TestDownloadInboxWaitsForWriter(t *testing.T) {
	a := testInbox(t)
	dir := t.TempDir()
	a.inbox.add(dir, false)
	folder := a.inbox.state.Folders[inboxKey(dir)]
	ctx := context.Background()
	a.inbox.scan(ctx, folder)
	file, err := os.Create(filepath.Join(dir, "正在写入.7z"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = file.WriteString("part"); err != nil {
		t.Fatal(err)
	}
	a.inbox.scan(ctx, folder)
	a.inbox.scan(ctx, folder)
	if len(a.inbox.rows()) != 0 {
		t.Fatal("still-open download was offered")
	}
	file.Close()
	// Windows 可在最后一个写句柄关闭时才更新修改时间，再观察一次稳定状态。
	a.inbox.scan(ctx, folder)
	a.inbox.scan(ctx, folder)
	if len(a.inbox.rows()) != 1 {
		t.Fatal("closed download missing")
	}
}

func TestInboxAssessmentNotifications(t *testing.T) {
	a := testInbox(t)
	b := &a.inbox
	dir := t.TempDir()
	b.add(dir, false)
	folder := b.state.Folders[inboxKey(dir)]
	ctx := context.Background()
	calls, notices := 0, 0
	b.notify = func(n int) { notices += n }
	inspect := func(ctx context.Context, p string) inboxAssessment {
		calls++
		return inboxAssessment{Likely: filepath.Base(p) != "tools.zip", Reason: "测试依据"}
	}
	scan := func() { b.scanWith(ctx, folder, inspect) }
	scan()
	for _, name := range []string{"dress.zip", "tools.zip", "legacy.zip"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan()
	legacy := folder.Files["legacy.zip"]
	legacy.State = "pending"
	folder.Files["legacy.zip"] = legacy
	scan()
	scan()
	if calls != 3 || notices != 1 || len(b.rows()) != 3 {
		t.Fatalf("inspected %d, notified %d, rows %v", calls, notices, b.rows())
	}
	for _, row := range b.rows() {
		if row.Reason == "" || row.Likely != (row.Name != "tools.zip") {
			t.Fatal(row)
		}
	}
	if f, _, _ := b.lookup(folder.Files["tools.zip"].ID); f == nil {
		t.Fatal("unconfirmed file cannot be selected")
	}
	if err := os.WriteFile(filepath.Join(dir, "tools.zip"), []byte("changed fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	scan()
	scan()
	if calls != 4 || notices != 1 {
		t.Fatal("changed file not reclassified correctly")
	}
}

func TestDownloadInboxDiscovery(t *testing.T) {
	for _, nested := range []bool{false, true} {
		a := testInbox(t)
		drive := t.TempDir()
		dir := drive
		if nested {
			dir = filepath.Join(dir, "Other", "Downloads")
		}
		want := filepath.Join(dir, "BaiduNetdiskDownload")
		if err := os.MkdirAll(want, 0700); err != nil {
			t.Fatal(err)
		}
		a.inbox.discover(context.Background(), []string{drive})
		if !a.inbox.state.Discovered || a.inbox.state.Folders[inboxKey(want)] == nil {
			t.Fatal("discovery missed", want)
		}
		replacement := t.TempDir()
		if err := a.inbox.selectFolder(replacement, want); err != nil {
			t.Fatal(err)
		}
		a.inbox.discover(context.Background(), []string{drive})
		if a.inbox.state.Folders[inboxKey(want)] != nil || len(a.inbox.state.Folders) != 1 {
			t.Fatal("manual replacement lost")
		}
	}
}
func TestDownloadInboxTransfer(t *testing.T) {
	a := testInbox(t)
	frame := httptest.NewRecorder()
	a.ServeHTTP(frame, httptest.NewRequest("GET", "/inbox", nil))
	if got := frame.Header().Get("Content-Security-Policy"); got != "frame-ancestors http://library.example" {
		t.Fatalf("unexpected inbox frame policy: %q", got)
	}
	b := &a.inbox
	root := t.TempDir()
	if err := b.selectFolder(root, ""); err != nil {
		t.Fatal(err)
	}
	d := b.state.Folders[inboxKey(root)]
	ctx := context.Background()
	b.scan(ctx, d)
	p := filepath.Join(root, "outfit.zip")
	os.WriteFile(p, []byte("outfit"), 0600)
	b.scan(ctx, d)
	b.scan(ctx, d)
	request := func(path, origin string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", path, bytes.NewReader(data))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-VRC-Desktop", "1")
		res := httptest.NewRecorder()
		a.ServeHTTP(res, req)
		return res
	}
	id := d.Files["outfit.zip"].ID
	action := map[string]any{"action": "import", "id": id}
	if r := request("/api/inbox", "http://library.example", action); r.Code != 403 {
		t.Fatal("external grant", r.Code)
	}
	r := request("/api/inbox", "http://wails.localhost", action)
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	var result struct{ URL string }
	json.Unmarshal(r.Body.Bytes(), &result)
	u, _ := url.Parse(result.URL)
	token := strings.TrimPrefix(u.Fragment, "vrc-desktop&inbox=")
	read := map[string]any{"token": token, "action": "read", "offset": 1, "length": 4}
	if r := request("/api/inbox-transfer", "http://other.invalid", read); r.Code != 403 {
		t.Fatal("foreign origin accepted")
	}
	if r := request("/api/inbox-transfer", "http://library.example", read); r.Code != 200 || r.Body.String() != "utfi" {
		t.Fatal(r.Code, r.Body.String())
	}
	os.WriteFile(p, []byte("replacement"), 0600)
	if r := request("/api/inbox-transfer", "http://library.example", read); r.Code != 409 {
		t.Fatal("changed file accepted", r.Code)
	}
}

func TestInboxProductDirectory(t *testing.T) {
	a := testInbox(t)
	b := &a.inbox
	root := t.TempDir()
	b.add(root, false)
	folder := b.state.Folders[inboxKey(root)]
	scan := func() {
		b.scanWith(context.Background(), folder, func(context.Context, string) inboxAssessment { return inboxAssessment{true, "素材包"} })
	}
	scan()
	write := func(rel string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(rel), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{"Hair/Manuka/Outfit.zip", "Hair/Shinra/Outfit.zip", "Hair/Materials.zip", "Hair/Textures/cover.png", "Other.zip"} {
		write(rel)
	}
	scan()
	scan()
	var group inboxRow
	for _, row := range b.rows() {
		if row.Name == "Hair" {
			group = row
		}
	}
	if len(b.rows()) != 2 || len(group.Members) != 4 {
		t.Fatalf("unexpected rows: %+v", b.rows())
	}
	prev := group.ID
	partial := filepath.Join(root, "Hair", "another.zip.crdownload")
	if err := os.WriteFile(partial, []byte("part"), 0600); err != nil {
		t.Fatal(err)
	}
	scan()
	if len(b.rows()) != 1 {
		t.Fatal("unfinished member should defer whole folder")
	}
	if err := os.Remove(partial); err != nil {
		t.Fatal(err)
	}
	scan()
	write("Hair/Airi/Outfit.zip")
	scan()
	scan()
	if d, _ := b.selected(prev); d != nil {
		t.Fatal("outdated group is still selectable")
	}
	for _, row := range b.rows() {
		if row.Name == "Hair" {
			group = row
		}
	}
	for _, rel := range group.parts[:2] {
		f := folder.Files[rel]
		f.State = "handled"
		folder.Files[rel] = f
	}
	for _, row := range b.rows() {
		if row.Name == "Hair" && len(row.Members) == 3 {
			return
		}
	}
	t.Fatal("retry lost remaining group members")
}
