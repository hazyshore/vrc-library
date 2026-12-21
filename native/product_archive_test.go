package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func archiveGIF(t *testing.T, delay int) []byte {
	t.Helper()
	var b bytes.Buffer
	a := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.White, color.Black})
	z := image.NewPaletted(a.Rect, a.Palette)
	z.SetColorIndex(0, 0, 1)
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{a, z}, Delay: []int{delay, delay}}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func testArchiveTarget(t *testing.T) (*library, *Item, archiveTarget) {
	t.Helper()
	lib, it := sourceFixture(t)
	c, err := browserProduct("https://studio.gumroad.com/l/item", catalogCard{
		Name: "Demo", Shop: "Studio", Price: "EUR 9", Images: []string{"https://public-files.gumroad.com/a"},
		BodyHTML: "<h2>Example</h2><p>First <strong>bold</strong></p><img src=\"https://public-files.gumroad.com/a\"><ol><li>One</li><li>Two</li></ol><a href=\"https://example.org/guide\">Guide</a><script>secret</script><div data-url=\"https://youtu.be/abcdefghijk\"></div>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.updateSources(func(_ map[string]sourceReview, s *settings) error { return confirmProduct(s, bindKey(it), c) }); err != nil {
		t.Fatal(err)
	}
	target, ok := lib.archiveTargetLocked(it)
	if !ok {
		t.Fatal("archive target", it)
	}
	return lib, it, target
}

func TestProductOfflineDefault(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		s := settings{NoNoteWrite: disabled}
		if !s.productOffline() {
			t.Fatalf("未设置时应默认开启其他商店离线保存，NoNoteWrite=%v", disabled)
		}
		for _, on := range []bool{false, true} {
			s.StoreOffline = &on
			if s.productOffline() != on {
				t.Fatalf("应保留用户选择，StoreOffline=%v，NoNoteWrite=%v", on, disabled)
			}
		}
	}
}

func TestProductOfflineArchive(t *testing.T) {
	lib, it, target := testArchiveTarget(t)
	if !strings.HasPrefix(target.folder, "@") || !skipName(target.folder) {
		t.Fatal(target.folder)
	}
	note := filepath.Join(target.dir(), archiveNote)
	existing := filepath.Join(filepath.Dir(target.dir()), "下载说明.txt")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	raw := archiveGIF(t, 5)
	calls := 0
	old := sourceImageHTTP
	defer func() { sourceImageHTTP = old }()
	blocked := false
	sourceImageHTTP = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		status := 200
		if blocked {
			status = 403
		}
		return &http.Response{StatusCode: status, ContentLength: int64(len(raw)), Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
	})}
	ctx := context.Background()
	if err := lib.archiveProduct(ctx, target, false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("相同 URL 不应重复下载", calls)
	}
	if err := lib.archiveProduct(ctx, target, false); err != nil || calls != 1 {
		t.Fatal("补齐应复用本地图", err, calls)
	}
	md, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"# Demo", "Studio", "EUR 9", "## Example", "**bold**", "1. One", "2. Two", "[Guide](<https://example.org/guide>)", "youtube.com/watch?v=abcdefghijk", "## 商品图集", "(images/", ".gif)"} {
		if !strings.Contains(string(md), term) {
			t.Errorf("missing %s in %s", term, md)
		}
	}
	if bytes.Contains(md, []byte("secret")) {
		t.Fatal("脚本进入 Markdown")
	}
	m, err := readProductManifest(target.dir())
	if err != nil {
		t.Fatal(err)
	}
	before := archiveImage(target.dir(), m.Files[target.source.Thumb])
	if _, err = os.Stat(before); err != nil {
		t.Fatal(err)
	}
	raw = archiveGIF(t, 12)
	if err = lib.archiveProduct(ctx, target, true); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(before); !os.IsNotExist(err) {
		t.Fatal("同地址刷新后旧文件未清理")
	}
	blocked = true
	if err = lib.archiveProduct(ctx, target, true); err == nil {
		t.Fatal("离线时需要报告刷新失败")
	}
	for _, query := range []string{"inline=0", "image=0", ""} {
		w := httptest.NewRecorder()
		lib.handleSourceImage(w, httptest.NewRequest("GET", "/api/source-image?id="+it.ID+"&candidate="+target.source.ID+"&"+query, nil))
		if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), raw) {
			t.Fatal("断网后未读取本地动图", query, w.Code)
		}
	}
	if calls != 3 {
		t.Fatal("断网浏览不应请求图床", calls)
	}
	if it.Kind == "pair" && archiveCompanion(target.root, it) == "" {
		t.Fatal("资料没有随包关联")
	}
	if err = os.WriteFile(note, []byte("user text"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = lib.archiveProduct(ctx, target, true); err == nil {
		t.Fatal("不应覆盖手写文件")
	}
	for name, want := range map[string]string{note: "user text", existing: "keep"} {
		if v, err := os.ReadFile(name); err != nil || string(v) != want {
			t.Fatal(name, err)
		}
	}
}

func TestProductCacheCleanup(t *testing.T) {
	lib, _, target := testArchiveTarget(t)
	dir := lib.dataPath("source-previews")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	active := lib.productCacheFile(target.source.Thumb)
	orphan := lib.productCacheFile("removed")
	untouched := filepath.Join(dir, "my-image.png")
	for _, p := range []string{active, orphan, untouched} {
		if err := os.WriteFile(p, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lib.cleanProductCache(false)
	if !exists(active) || exists(orphan) || !exists(untouched) {
		t.Fatal("孤立缓存清理错误")
	}
	past := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(active, past, past); err != nil {
		t.Fatal(err)
	}
	lib.cleanProductCache(false)
	if exists(active) {
		t.Fatal("过期未清理")
	}
	if err := os.WriteFile(active, []byte("cache"), 0600); err != nil {
		t.Fatal(err)
	}
	lib.settings.StoreCacheMiB = 1
	if err := os.Truncate(active, 2<<20); err != nil {
		t.Fatal(err)
	}
	lib.cleanProductCache(false)
	if exists(active) || !exists(untouched) {
		t.Fatal("容量清理失败")
	}
}

func TestProductArchiveRefusesStaleTarget(t *testing.T) {
	lib, it, target := testArchiveTarget(t)
	if err := lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		rev := rows[target.key]
		rev.Confirmed = ""
		rows[target.key] = rev
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := lib.publishProduct(target, t.TempDir(), productManifest{}); err == nil || exists(target.dir()) {
		t.Fatal("旧请求写入新位置")
	}
	for _, test := range []struct{ kind, want string }{{"folder", "@商品资料"}, {"pair", "@Example-商品资料"}} {
		it.Kind = test.kind
		it.Base = "sub"
		it.Files = []FileEntry{{Name: "Example.zip"}}
		if v := archiveFolder(it); v != test.want {
			t.Fatal(fmt.Sprint("unexpected ", v))
		}
	}
}

func TestProductArchiveBackfillAndMove(t *testing.T) {
	lib, it, target := testArchiveTarget(t)
	q := &lib.products
	q.wake = make(chan struct{}, 1)
	enabled := false
	lib.settings.StoreOffline = &enabled
	if err := lib.fillProductArchives(); err == nil {
		t.Fatal("自动保存关闭时不应批量写入")
	}
	enabled = true
	raw := archiveGIF(t, 10)
	if err := os.MkdirAll(lib.dataPath("source-previews"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lib.productCacheFile(target.source.Thumb), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := lib.fillProductArchives(); err != nil {
		t.Fatal(err)
	}
	lib.nextProductJob(context.Background())
	if q.saved != 1 || q.failed != 0 {
		t.Fatal(q.lastError)
	}
	if exists(lib.productCacheFile(target.source.Thumb)) {
		t.Fatal("离线保存后不应留两份")
	}
	if err := os.Mkdir(filepath.Join(target.root, "Sorted"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.moveItemsWith([]string{it.ID}, "0/Sorted", false, false); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(target.root, "Sorted", target.folder, archiveNote)) {
		t.Fatal("资料没有随包移动")
	}
}

func TestArchiveUnmanagedAndSymlink(t *testing.T) {
	_, _, target := testArchiveTarget(t)
	if err := os.Mkdir(target.dir(), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := target.previous(); err == nil {
		t.Fatal("不应接管用户已有的目录")
	}
	if err := os.Remove(target.dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), target.dir()); err != nil {
		t.Skip(err)
	}
	if _, err := target.previous(); err == nil {
		t.Fatal("不应跟随资料夹链接")
	}
}
