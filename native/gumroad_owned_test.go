package main

import (
	"context"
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

func TestGumroadLibraryQueue(t *testing.T) {
	lib := extensionFixture(t)
	me := lib.accounts.userByName("boss")
	purchase := strings.Repeat("a", 64)
	fid := strings.Repeat("b", 64)
	const ref = "https://artist.gumroad.com/l/hair"
	var expired atomic.Bool
	var signed, archived atomic.Int32
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Profile, Action, Purchase, File string
			Archived                        bool
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.Profile != gumroadProfile(me) || r.Header.Get("Cookie") != "" {
			t.Error("购买库账号未隔离")
			http.Error(w, "profile", 400)
			return
		}
		switch b.Action {
		case "library":
			if expired.Load() {
				fmt.Fprint(w, `{"error":"login"}`)
				return
			}
			if b.Archived {
				archived.Add(1)
				fmt.Fprint(w, `{"items":[],"pages":1}`)
				return
			}
			fmt.Fprintf(w, `{"items":[{"id":%q,"name":"Hair","shop":"Artist"}],"pages":1}`, purchase)
		case "content":
			if b.Purchase != purchase {
				t.Error("错误购买编号")
			}
			fmt.Fprintf(w, `{"url":%q,"files":[{"id":%q,"name":"Hair.zip","folders":["Pack"],"size":4},{"id":%q,"name":"bad.zip","folders":[".."],"size":4}]}`, ref, fid, strings.Repeat("c", 64))
		case "resolve":
			if b.File != fid || b.Purchase != purchase {
				t.Error("应只下载选中的文件")
			}
			signed.Add(1)
			fmt.Fprint(w, `{"url":"https://cdn.example.org/download?signature=private-test"}`)
		case "disconnect":
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Error("未知操作")
		}
	}))
	defer worker.Close()
	config := storeBrowserSettings{URL: worker.URL, Token: strings.Repeat("K", 32), Mode: "worker"}
	if err := writeJSONAtomic(lib.dataPath("store-browser.json"), config); err != nil {
		t.Fatal(err)
	}
	oldHTTP, oldRescan := sourceHTTP, ownedRescan
	defer func() { sourceHTTP = oldHTTP; ownedRescan = oldRescan }()
	ownedRescan = func(*library) {}
	sourceHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("文件请求不应携带授权")
		}
		return &http.Response{Request: r, StatusCode: 200, ContentLength: 4, Body: io.NopCloser(strings.NewReader("data")), Header: http.Header{}}, nil
	})}
	run := func(body string) storeTaskStatus {
		t.Helper()
		w := extensionPost(t, lib, "boss", "/api/gumroad-owned", body)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		for range 500 {
			status := lib.gumroadJob(me).snapshot(false)
			if !status.Running {
				return status
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("Gumroad 任务超时")
		return storeTaskStatus{}
	}
	initial := run(`{"action":"enable"}`)
	if len(initial.Changes) != 1 || initial.Skipped != 1 || signed.Load() != 0 || archived.Load() != 1 || !lib.gumroadAuto(me, config) {
		t.Fatal(initial)
	}
	if w := extensionPost(t, lib, roleMember, "/api/gumroad-owned", `{"action":"download"}`); w.Code != 403 {
		t.Fatal(w.Code)
	}
	body := fmt.Sprintf(`{"action":"download","target":"0/A","files":[%q]}`, initial.Changes[0].Key)
	if got := run(body); got.Downloaded != 1 || got.Failed != 0 || len(got.Queue) != 1 || got.Queue[0].State != "done" || got.Queue[0].Received != 4 {
		t.Fatal(got)
	}
	records, err := readStoreRecords(lib.gumroadData(me, "files"))
	if err != nil {
		t.Fatal(err)
	}
	rec := records[purchase+"/"+fid]
	if !strings.HasSuffix(rec.Path, "/Pack/Hair.zip") {
		t.Fatal(rec)
	}
	if raw, err := os.ReadFile(filepath.Join(rec.Root, rec.Path)); err != nil || string(raw) != "data" {
		t.Fatal("文件未落盘")
	}
	if got := run(body); got.Downloaded != 0 || signed.Load() != 1 {
		t.Fatal("重复下载", got)
	}
	expired.Store(true)
	if got := run(`{"action":"check"}`); got.Message != errGumroadLogin.Error() {
		t.Fatal(got)
	}
	entries, _ := lib.readShelf(me.Name)
	if !entries[ref].Synced {
		t.Fatal("登录过期不应覆盖完整清单")
	}
	for _, path := range []string{lib.shelfPath(me.Name), lib.gumroadData(me, "files"), lib.gumroadData(me, "sync")} {
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), "private-test") || strings.Contains(string(raw), config.Token) {
			t.Fatal("敏感地址或凭据不能进入清单")
		}
	}
	run(`{"action":"disconnect"}`)
	entries, _ = lib.readShelf(me.Name)
	if entries[ref].Synced || lib.gumroadAuto(me, config) {
		t.Fatal("断开后仍保留同步状态")
	}
}

func TestGumroadStop(t *testing.T) {
	j := &storeFileJob{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !j.begin(cancel) || j.begin(cancel) {
		t.Fatal("同账号应串行执行")
	}
	j.cancel()
	if err := gumroadPause(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	j.finish(ctx.Err())
	if j.snapshot(false).Running {
		t.Fatal("任务未停止")
	}
}
