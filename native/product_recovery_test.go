package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecoverProductArchiveVersions(t *testing.T) {
	lib, it, target := testArchiveTarget(t)
	if err := os.MkdirAll(lib.dataPath("source-previews"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib.productCacheFile(target.source.Thumb), archiveGIF(t, 5), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lib.archiveProduct(context.Background(), target, false); err != nil {
		t.Fatal(err)
	}
	m, err := readProductManifest(target.dir())
	if err != nil || m.Product == nil {
		t.Fatal(err)
	}
	for _, legacy := range []bool{false, true} {
		if legacy {
			m.Product = nil
			if err := writeJSONAtomic(filepath.Join(target.dir(), archiveMarker), m); err != nil {
				t.Fatal(err)
			}
		}
		fresh := newTestLibrary(t, target.root)
		if n := fresh.importProductNotes(); n != 1 {
			t.Fatalf("legacy=%v restored=%d", legacy, n)
		}
		revived := fresh.item(it.ID)
		c := revived.Source
		if c == nil || c.URL != target.source.URL || c.Name != "Demo" || c.Shop != "Studio" || c.Details == nil || c.Details.Price != "EUR 9" || c.Details.Body == nil || len(c.Details.Body.Images) != 1 || len(c.Details.Images) != 1 || !strings.Contains(c.Details.Desc, "Example") {
			t.Fatalf("legacy=%v recovered=%+v", legacy, c)
		}
		if fresh.importProductNotes() != 0 {
			t.Fatal("重复导入")
		}
		if legacy {
			if err := fresh.updateSources(func(rows map[string]sourceReview, s *settings) error {
				rev := rows[target.key]
				rev.Confirmed = ""
				rows[target.key] = rev
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			fresh.detachProductArchive(it.ID, c.ID)
			if fresh.importProductNotes() != 0 || newTestLibrary(t, target.root).importProductNotes() != 0 {
				t.Fatal("不应恢复已解除的来源")
			}
		}
	}
}

func TestRecoverUnambiguousStoreLinks(t *testing.T) {
	for _, raw := range []string{"https://creator.gumroad.com/l/Hair", "https://payhip.com/b/Hair", "https://creator.itch.io/hair", "https://jinxxy.com/Shop/Hair"} {
		if got := noteProduct("商品链接：" + raw + "?utm_source=demo"); got != raw {
			t.Fatal(got)
		}
	}
	for _, raw := range []string{"https://creator.gumroad.com/d/private", "https://jinxxy.com/my/owned", "https://payhip.com/Shop/b-account", "https://payhip.com/b/a\nhttps://creator.itch.io/b", "https://127.0.0.1/local", "https://booth.pm/ja/items/12345"} {
		if got := noteProduct(raw); got != "" {
			t.Fatal(got)
		}
	}
	lib, it := sourceFixture(t)
	dir := displayPath(lib.rootPaths()[it.Root], it.Base)
	it.Notes = []string{"Unknown-下载说明.txt"}
	if err := os.WriteFile(filepath.Join(dir, it.Notes[0]), []byte("商品页 https://payhip.com/b/hair"), 0600); err != nil {
		t.Fatal(err)
	}
	lib.settings.NoSource = map[string]string{bindKey(it): "private"}
	if lib.importProductNotes() != 0 {
		t.Fatal("不能覆盖手动标记")
	}
	lib.settings.NoSource = nil
	if lib.importProductNotes() != 1 || it.Source == nil || it.Source.Platform != "payhip" {
		t.Fatal(it.Source)
	}
}

func TestProductRefreshChangesGoneAndRetry(t *testing.T) {
	lib, it, target := testArchiveTarget(t)
	old := storeHTTP
	defer func() { storeHTTP = old }()
	code := 200
	storeHTTP = &http.Client{Transport: sourceRoundTrip(func(req *http.Request) (*http.Response, error) {
		data := "<meta property='og:title' content='Updated'><meta property='og:description' content='New'><meta property='og:image' content='https://public-files.gumroad.com/b'><meta property='product:price:amount' content='21'>"
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(data)), Request: req}, nil
	})}
	check := func() error {
		target, _ = lib.archiveTargetLocked(it)
		return lib.checkExternalProduct(context.Background(), target)
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	u := lib.updates[it.ID]
	if u == nil || !strings.Contains(u.Note, "图片") || !strings.Contains(u.Note, "价格") {
		t.Fatalf("missing update %+v", u)
	}
	lib.settings.IgnoredUpdates = map[string]string{productUpdateKey(it): u.Sig}
	if lib.itemUpdate(it) != nil {
		t.Fatal("忽略更新未生效")
	}
	code = 403
	if err := check(); err == nil || lib.isGone(it) {
		t.Fatal("验证页不能算作下架")
	}
	code = 404
	if err := check(); err != nil || !lib.gone[it.ID] || it.Source.Details.Desc == "" {
		t.Fatal(err, it.Source)
	}
	code = 200
	if err := check(); err != nil || lib.gone[it.ID] || lib.updates[it.ID] == nil {
		t.Fatal("重新上架", err)
	}
	lib.settings.BoothEnabled = true
	lib.settings.NoCoverFill = true
	it.Source.Details.Fetched = time.Now().Add(-recheckAge - time.Hour).Unix()
	lib.settings.NoRecheck = true
	lib.nextProductMaintenance(time.Now())
	if len(lib.products.jobs) != 0 {
		t.Fatal("已关闭定期检查")
	}
	lib.settings.NoRecheck = false
	lib.nextProductMaintenance(time.Now())
	if len(lib.products.jobs) != 1 {
		t.Fatal("未派发定期检查")
	}
	code = 429
	lib.nextProductJob(context.Background())
	if len(lib.products.retries) != 1 || lib.isGone(it) {
		t.Fatal("应稍后重试")
	}
	lib.nextProductMaintenance(time.Now())
	if len(lib.products.jobs) > 0 {
		t.Fatal("不能立即再次请求")
	}
	lib.nextProductMaintenance(time.Now().Add(11 * time.Minute))
	if len(lib.products.jobs) != 1 {
		t.Fatal("应自动重试")
	}
}

func TestProductCoverOnly(t *testing.T) {
	lib, it, target := testArchiveTarget(t)
	lib.settings.BoothEnabled = true
	off := false
	lib.settings.StoreOffline = &off
	if lib.coverNeededLocked(it) {
		t.Fatal("应保留已有封面")
	}
	it.Cover = ""
	it.Images = nil
	lib.settings.NoCoverFill = true
	if lib.coverNeededLocked(it) {
		t.Fatal("没有开启补图")
	}
	lib.settings.NoCoverFill = false
	if !lib.coverNeededLocked(it) {
		t.Fatal("没有自动选取首图")
	}
	if err := os.MkdirAll(lib.dataPath("source-previews"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib.productCacheFile(target.source.Thumb), archiveGIF(t, 5), 0600); err != nil {
		t.Fatal(err)
	}
	lib.nextProductMaintenance(time.Now())
	lib.nextProductJob(context.Background())
	m, err := readProductManifest(target.dir())
	if err != nil || len(m.Files) != 1 || m.NoteHash != "" || exists(filepath.Join(target.dir(), archiveNote)) {
		t.Fatal("只补封面", err, lib.products.lastError)
	}
}
