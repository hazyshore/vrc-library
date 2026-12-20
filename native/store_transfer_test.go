package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreResumeAfterRestart(t *testing.T) {
	for _, mode := range []string{"resume", "changed", "ignored", "no-validator"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			a := &account{Name: "tester", Created: 42}
			file := storeDownload{ID: "id", Filename: "Dress.zip", Size: 8, Revision: "one"}
			entry := storeEntry{URL: "https://shop.gumroad.com/l/dress"}
			calls := 0
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			open := func(_ context.Context, span storeRange) (*http.Response, error) {
				calls++
				h := http.Header{}
				if mode != "no-validator" {
					h.Set("ETag", `"v1"`)
				}
				status := 200
				data := "abcdefgh"
				if calls == 1 {
					data = "abcd"
					cancel()
				} else if calls == 2 && mode != "no-validator" {
					if span.Offset != 4 || span.Validator != `"v1"` {
						t.Fatalf("未恢复断点：%+v", span)
					}
					if mode != "ignored" {
						status = 206
						h.Set("Content-Range", "bytes 4-7/8")
						data = "efgh"
						if mode == "changed" {
							h.Set("ETag", `"v2"`)
							data = "WRNG"
						}
					}
				} else if span.Offset != 0 {
					t.Fatal("验证信息不足时必须重新获取")
				}
				return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(data)), ContentLength: -1}, nil
			}
			if _, _, err := transferStoreFile(ctx, root, "0", a, entry, file, open); err == nil {
				t.Fatal("中断应保留断点")
			}
			part, digest, err := transferStoreFile(context.Background(), root, "0", a, entry, file, open)
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(part)
			if err != nil || string(got) != "abcdefgh" || digest != uploadTestDigest("abcdefgh") {
				t.Fatal(string(got), err)
			}
		})
	}
}

func TestStoreQueueScopeAndCompletion(t *testing.T) {
	lib := extensionFixture(t)
	a := lib.accounts.userByName("boss")
	job := lib.itchJobFor(a)
	job.status.Changes = []storeChange{{Key: "1/first"}, {Key: "1/second"}}
	keys := []string{"1/first", "1/second"}
	job.beginSelection(func() {}, map[string]bool{"1": true}, keys)
	if err := lib.prepareStoreQueue(a, "itch", "0/A", "", keys, true, job); err != nil {
		t.Fatal(err)
	}
	job.queueState(keys[0], "done")
	resumed, err := lib.resumeSelection(a, "itch")
	if err != nil || !resumed.Auto || len(resumed.Files) != 1 || resumed.Files[0] != keys[1] {
		t.Fatal(resumed, err)
	}
	if _, err := lib.resumeSelection(lib.accounts.userByName(roleMember), "itch"); err == nil {
		t.Fatal("跨账号恢复")
	}
	job.finish(context.Canceled)
	if q := lib.readStoreQueue(a, "itch"); q.Auto || len(q.Files) != 1 {
		t.Fatal("手动停止不应自动重启")
	}
	if err := os.Rename(filepath.Join(lib.roots[0], "A"), filepath.Join(lib.roots[0], "Away")); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.resumeSelection(a, "itch"); err == nil {
		t.Fatal("目标消失应阻止恢复")
	}
}

func TestPayhipPerShopAndFailure(t *testing.T) {
	lib := extensionFixture(t)
	a := lib.accounts.userByName("boss")
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Profile, Action, Shop string
			Page                  int
		}
		if r.URL.Path != "/payhip" || json.NewDecoder(r.Body).Decode(&b) != nil || b.Profile != buyerProfile("payhip", a) || b.Profile == gumroadProfile(a) {
			t.Error("组件作用域错误")
		}
		if b.Shop == "Broken" {
			writeJSON(w, 200, map[string]string{"error": "verify"})
			return
		}
		if b.Action == "detail" {
			writeJSON(w, 200, payhipPage{Cards: []catalogCard{{URL: "https://payhip.com/b/Dress", Name: "Dress", Desc: "local fixture"}}})
			return
		}
		name := b.Action
		if b.Page == 2 {
			name = "other"
		}
		writeJSON(w, 200, payhipPage{More: b.Action == "owned" && b.Page == 1, Cards: []catalogCard{{URL: "https://payhip.com/b/" + name, Name: name}}})
	}))
	defer worker.Close()
	config := storeBrowserSettings{URL: worker.URL, Token: strings.Repeat("V", 40), Mode: "worker"}
	if err := lib.writeStoreConfig("store-browser.json", config); err != nil {
		t.Fatal(err)
	}
	const old = "https://payhip.com/b/old"
	if err := writeJSONAtomic(lib.shelfPath(a.Name), storeShelf{old: {Platform: "payhip", URL: old, Synced: true, Wish: true}}); err != nil {
		t.Fatal(err)
	}
	j := lib.payhipJob(a)
	if err := lib.syncPayhip(context.Background(), a, payhipSettings{Shops: []string{"Shop", "Broken"}}, j); err != nil {
		t.Fatal(err)
	}
	entries, err := lib.readShelf(a.Name)
	if err != nil || j.status.Failed != 2 || !entries[old].Synced || len(entries.list("payhip", "owned", 1).Cards) != 3 || len(entries.list("payhip", "wish", 1).Cards) != 2 {
		t.Fatal(entries, j.status, err)
	}
	var out catalogResult
	lib.payhipFallback(context.Background(), a, "https://payhip.com/b/Dress", "", &out)
	if len(out.Cards) != 1 || out.Cards[0].Desc != "local fixture" {
		t.Fatal(out)
	}
	if err := lib.mergePayhip(a, nil, true, true); err != nil {
		t.Fatal(err)
	}
	entries, _ = lib.readShelf(a.Name)
	if len(entries) != 1 || !entries[old].Wish || entries[old].Synced {
		t.Fatal(entries)
	}
}

func TestEncryptedStoreConfigAndPortableMigration(t *testing.T) {
	t.Setenv("VRC_STORE_KEY_FILE", "")
	src := migrationFixture(t)
	lib := &library{dataDir: src}
	const value = "fixture-private-credential"
	for name, data := range map[string]any{"booth-accounts.json": map[string]boothAccount{"owner": {Cookie: value}}, "store-browser.json": storeBrowserSettings{Token: value}} {
		if err := writeJSONAtomic(lib.dataPath(name), data); err != nil {
			t.Fatal(err)
		}
		lib.migrateStoreConfigs()
		enc, err := os.ReadFile(lib.dataPath(name))
		if err != nil || strings.Contains(string(enc), value) || !strings.Contains(string(enc), "ciphertext") {
			t.Fatal(name, err)
		}
	}
	if lib.storeBrowserConfig().Token != value {
		t.Fatal("组件密钥未恢复")
	}
	dst := t.TempDir()
	out := filepath.Join(t.TempDir(), "export.zip")
	if err := exportOfflineMigration(src, out, "temporary-pass"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := stageMigration(out, dst, "temporary-pass", ""); err != nil {
		t.Fatal(err)
	}
	restored := &library{dataDir: dst}
	restored.migrateStoreConfigs()
	var accounts map[string]boothAccount
	if err := restored.readStoreConfig("booth-accounts.json", &accounts); err != nil || accounts["owner"].Cookie != value {
		t.Fatal("跨主密钥迁移失败", err)
	}
}
