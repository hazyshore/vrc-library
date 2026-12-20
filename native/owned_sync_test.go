package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoothScheduledIncrement(t *testing.T) {
	lib, d := ownedTransferFixture(t)
	lib.accounts = loadAccounts(t.TempDir())
	if _, err := lib.accounts.bootstrap("boss", "private-test-password", nil); err != nil {
		t.Fatal(err)
	}
	me := lib.accounts.userByName("boss")
	old := ownedAccountsBase
	defer func() { ownedAccountsBase = old }()
	var listCalls, files atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library":
			if r.URL.Query().Get("page") == "1" {
				listCalls.Add(1)
				fmt.Fprint(w, ownedPageHTML("", 1, ownedCard(d.Booth, d.Title, "Shop", [2]string{d.Name, "8002"})))
			}
		case "/downloadables/8002":
			files.Add(1)
			w.Header().Set("Content-Type", "application/zip")
			fmt.Fprint(w, "PK-new")
		}
	}))
	defer srv.Close()
	ownedAccountsBase, ownedDownloadBase = srv.URL, srv.URL
	if err := lib.addOwnedItem(me.Name, boothOwned{ID: d.Booth, Title: d.Title, Files: []boothOwnedFile{{ID: d.File, Name: d.Name}}}); err != nil {
		t.Fatal(err)
	}
	boothOwnedState.Lock()
	ownedState(me.Name).saved.Synced = 1
	boothOwnedState.Unlock()
	dir := filepath.Join(lib.roots[0], "Incoming", ownedFolderName(d.Title, d.Booth))
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(dir, d.Name)
	if err := os.WriteFile(original, []byte("PK-old"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func() {
		lib.syncDuePurchases()
		waitOwnedSync(t, me.Name)
	}
	check()
	if listCalls.Load() != 0 {
		t.Fatal("未开启自动同步时发起了请求")
	}
	if err := lib.setBoothAccount(me.Name, func(a *boothAccount) {
		a.AutoSync = true
		a.AutoOwner = me.Created
		a.Checked = time.Now().Add(-7 * time.Hour).Unix()
	}); err != nil {
		t.Fatal(err)
	}
	check()
	check()
	if listCalls.Load() != 1 || files.Load() != 0 {
		t.Fatal("定时检查不应重复读取或下载文件")
	}
	item := lib.boothOwnedItems(me.Name).Items[0]
	if item.Files[0].Change != "updated" {
		t.Fatal(item)
	}
	if n, err := lib.queueBoothDownloads(me.Name, []string{"8002"}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	waitOwnedDownloads(t)
	saved := lib.boothOwnedItems(me.Name).Items[0].Files[0]
	if saved.Change != "" || saved.SavedName == d.Name || saved.SavedName == "" {
		t.Fatal(saved)
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != "PK-old" {
		t.Fatal("同名旧文件应保留")
	}
	if data, err := os.ReadFile(filepath.Join(dir, saved.SavedName)); err != nil || string(data) != "PK-new" {
		t.Fatal("应下载同名同大小的新版")
	}
}
