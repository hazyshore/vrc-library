package main

import (
	"context"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestItchOwnedIncrement(t *testing.T) {
	lib := extensionFixture(t)
	me := lib.accounts.userByName("boss")
	data := "PK-old"
	bad := false
	downloads := 0
	prior, rescan := itchAPIClient, ownedRescan
	defer func() { itchAPIClient = prior; ownedRescan = rescan }()
	ownedRescan = func(*library) {}
	itchAPIClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.itch.io" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Fatal("密钥发送地址错误")
		}
		var body string
		switch r.URL.Path {
		case "/profile/owned-keys":
			body = `{"owned_keys":[]}`
			if r.URL.Query().Get("page") == "1" {
				body = `{"owned_keys":[{"id":11,"game":{"id":21,"title":"Hair","url":"https://creator.itch.io/hair"}}]}`
			}
		case "/games/21/uploads":
			if r.URL.Query().Get("download_key_id") != "11" {
				t.Fatal("未使用已购编号")
			}
			body = fmt.Sprintf(`{"uploads":[{"id":42,"filename":"Hair.zip","size":6,"md5_hash":"%x"},{"id":43,"filename":"Game.zip","size":10,"p_windows":true},{"id":44,"filename":"../bad.zip","size":6}]}`, md5.Sum([]byte(data)))
		case "/uploads/42/download":
			if r.URL.Query().Get("download_key_id") != "11" || len(r.URL.Query().Get("uuid")) != 36 {
				t.Fatal("下载参数错误")
			}
			downloads++
			body = data
			if bad {
				body = "PK-bad"
			}
		default:
			t.Fatalf("不应请求 %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r, Header: http.Header{}}, nil
	})}
	run := func(action string, keys ...string) storeTaskStatus {
		t.Helper()
		job := lib.itchJobFor(me)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if !job.begin(cancel) {
			t.Fatal("重复运行")
		}
		if job.begin(cancel) {
			t.Fatal("应该阻止并发同步")
		}
		err := lib.runItchJob(ctx, me, job, itchRequest{Action: action, Target: "0/A", Token: "local-test", Files: keys})
		job.finish(err)
		if err != nil {
			t.Fatal(err)
		}
		return job.status
	}
	first := run("enable")
	if len(first.Changes) != 1 || first.Changes[0].Kind != "new" || first.Skipped != 2 || downloads != 0 {
		t.Fatal(first)
	}
	if lib.itchToken(me) != "local-test" || lib.itchToken(lib.accounts.userByName(roleMember)) != "" {
		t.Fatal("自动同步授权串号")
	}
	request := func(a *account, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/itch-owned", strings.NewReader(body))
		w := httptest.NewRecorder()
		lib.handleItchOwned(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
		return w
	}
	if w := request(lib.accounts.userByName(roleMember), `{"action":"download","files":["one"],"target":"0/A"}`); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(me, `{"action":"download","files":["one"],"target":"0/../outside"}`); w.Code != 400 {
		t.Fatal(w.Code)
	}
	if st := run("download", first.Changes[0].Key); st.Downloaded != 1 || len(st.Changes) != 0 {
		t.Fatal(st)
	}
	if st := run("download", first.Changes[0].Key); downloads != 1 || len(st.Changes) != 0 {
		t.Fatal("未变化的文件被重新下载", st)
	}
	readSaved := func() string {
		t.Helper()
		saved, err := lib.itchRecords(me)
		if err != nil {
			t.Fatal(err)
		}
		rec := saved["21/42"]
		return filepath.Join(rec.Root, rec.Path)
	}
	original := readSaved()
	data = "PK-new"
	next := run("check")
	if len(next.Changes) != 1 || next.Changes[0].Kind != "updated" || downloads != 1 {
		t.Fatal(next)
	}
	bad = true
	if st := run("download", next.Changes[0].Key); st.Failed != 1 || readSaved() != original {
		t.Fatal(st)
	}
	bad = false
	if st := run("download", next.Changes[0].Key); st.Downloaded != 1 || original == readSaved() {
		t.Fatal(st)
	}
	if raw, err := os.ReadFile(original); err != nil || string(raw) != "PK-old" {
		t.Fatal("旧文件被改写")
	}
	if err := os.WriteFile(readSaved(), []byte("PK-mod"), 0600); err != nil {
		t.Fatal(err)
	}
	if st := run("check"); len(st.Changes) != 1 || st.Changes[0].Kind != "missing" {
		t.Fatal("未识别本地修改", st)
	}
	if w := request(me, `{"action":"disconnect"}`); w.Code != 200 || strings.Contains(w.Body.String(), "local-test") || lib.itchToken(me) != "" {
		t.Fatal("未清除密钥或密钥回显")
	}
}

func TestItchDownloadRedirect(t *testing.T) {
	oldAPI, oldSource := itchAPIClient, sourceHTTP
	defer func() { itchAPIClient = oldAPI; sourceHTTP = oldSource }()
	itchAPIClient = &http.Client{CheckRedirect: oldAPI.CheckRedirect, Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		h := http.Header{}
		h.Set("Location", "https://cdn.example.org/package.zip?private=1")
		return &http.Response{StatusCode: 302, Header: h, Body: http.NoBody, Request: r}, nil
	})}
	sourceHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.Host != "cdn.example.org" {
			t.Fatal("跳转泄露密钥")
		}
		return &http.Response{StatusCode: 200, ContentLength: 4, Body: io.NopCloser(strings.NewReader("test")), Request: r}, nil
	})}
	body, err := itchStream(context.Background(), "private-key", storeEntry{KeyID: 3}, itchFile{ID: 45, Size: 4}, storeRange{})
	if err != nil {
		t.Fatal(err)
	}
	body.Body.Close()
}

func TestOwnedFilesVersionAndReceipt(t *testing.T) {
	previous := boothOwnedSaved{Synced: 1, Items: []boothOwned{{ID: "1", Files: []boothOwnedFile{{ID: "11", Name: "Dress.zip"}, {ID: "12", Name: "base.zip"}}}}}
	next := []boothOwned{{ID: "1", Files: []boothOwnedFile{{ID: "13", Name: "Dress.zip"}, {ID: "12", Name: "base.zip"}, {ID: "14", Name: "extra.zip"}}}}
	compareBoothFiles(previous, next)
	files := next[0].Files
	if files[0].Change != "updated" || files[1].Change != "" || files[2].Change != "new" {
		t.Fatal(files)
	}
	lib := newTestLibrary(t, t.TempDir())
	resetOwnedState()
	defer resetOwnedState()
	if err := os.MkdirAll(lib.dataPath("booth-owned"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(lib.ownedPath("boss"), boothOwnedSaved{Synced: 2, Items: next}); err != nil {
		t.Fatal(err)
	}
	if err := lib.recordOwnedDownload(&boothDownload{User: "boss", Booth: "1", Name: "Dress.zip", File: "13"}, "Dress (2).zip"); err != nil {
		t.Fatal(err)
	}
	persisted, err := os.ReadFile(lib.ownedPath("boss"))
	var saved boothOwnedSaved
	if err != nil || json.Unmarshal(persisted, &saved) != nil {
		t.Fatal(err)
	}
	compareBoothFiles(saved, next)
	if files[0].Change != "" || files[0].SavedName != "Dress (2).zip" || files[2].Change != "new" {
		t.Fatal(files)
	}
}

func TestItchAutoSyncAndCancel(t *testing.T) {
	lib := extensionFixture(t)
	me := lib.accounts.userByName("boss")
	previous := itchAPIClient
	defer func() { itchAPIClient = previous }()
	var calls atomic.Int32
	entered := make(chan struct{})
	itchAPIClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		switch calls.Add(1) {
		case 1:
			close(entered)
			<-r.Context().Done()
			return nil, r.Context().Err()
		default:
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"owned_keys":[]}`)), Request: r}, nil
		}
	})}
	lib.scheduleItchSync(me)
	if calls.Load() != 0 {
		t.Fatal("需要明确启用自动同步")
	}
	if err := writeJSONAtomic(lib.itchData(me, "account"), map[string]string{"token": "demo"}); err != nil {
		t.Fatal(err)
	}
	j := lib.itchJobFor(me)
	wait := func() {
		t.Helper()
		for range 200 {
			j.mu.Lock()
			running := j.status.Running
			j.mu.Unlock()
			if !running {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("任务没有结束")
	}
	lib.scheduleItchSync(me)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("未开始自动同步")
	}
	lib.scheduleItchSync(me)
	req := httptest.NewRequest("POST", "/api/itch-owned", strings.NewReader(`{"action":"stop"}`))
	lib.handleItchOwned(httptest.NewRecorder(), req.WithContext(context.WithValue(req.Context(), ctxKey{}, me)))
	wait()
	if !strings.Contains(j.status.Message, "已停止") {
		t.Fatal(j.status)
	}
	lib.scheduleItchSync(me)
	if calls.Load() != 1 {
		t.Fatal("间隔内重复同步")
	}
	j.status.Checked = time.Now().Add(-7 * time.Hour).Unix()
	lib.scheduleItchSync(me)
	wait()
	if calls.Load() != 2 || j.status.Message != "同步完成" {
		t.Fatal(calls.Load(), j.status)
	}
}
