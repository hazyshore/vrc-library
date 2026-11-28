package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func prefabPreviewFixture(t *testing.T, shade color.NRGBA, prefab bool) []byte {
	t.Helper()
	var img bytes.Buffer
	fixture := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	fixture.SetNRGBA(0, 0, shade)
	if err := png.Encode(&img, fixture); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	add := func(group, name string, data []byte) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: strings.Repeat(group, 32) + "/" + name, Size: int64(len(data)), Mode: 0o600}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	add("a", "pathname", []byte("Assets/Texture.png"))
	add("a", "preview.png", img.Bytes())
	if prefab {
		add("b", "pathname", []byte("Assets/Corrupt.prefab"))
		add("b", "preview.png", []byte("broken PNG"))
		add("c", "preview.png", img.Bytes())
		add("c", "pathname", []byte("Assets/Outfit.prefab\n"))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestPackagePreviewLifecycle(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	red := color.NRGBA{R: 200, A: 255}
	blue := color.NRGBA{B: 200, A: 255}
	direct := prefabPreviewFixture(t, red, true)
	zipData := desktopArchiveFixture(t,
		archiveFixtureMember{"Materials.unitypackage", prefabPreviewFixture(t, blue, false), zip.Deflate},
		archiveFixtureMember{"Folder/Inner.zip", desktopArchiveFixture(t, archiveFixtureMember{"Outfit.unitypackage", direct, zip.Deflate}), zip.Deflate},
	)
	write := func(name string, b []byte) string {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rawPackage := write("Direct.unitypackage", direct)
	write("Zip.zip", desktopArchiveFixture(t, archiveFixtureMember{"Outfit/Outfit.unitypackage", direct, zip.Deflate}))
	write("Nested.zip", zipData)
	write("TextureOnly.unitypackage", prefabPreviewFixture(t, blue, false))
	newLibrary := func() *library {
		lib := newTestLibrary(t, root)
		lib.dataDir = data
		lib.updatePackagePreviews()
		return lib
	}
	check := func(lib *library, title string, want color.NRGBA) (id, key string) {
		t.Helper()
		item := findItem(t, lib, title)
		key = lib.view(item).PackagePreview
		w := httptest.NewRecorder()
		lib.handleThumb(w, httptest.NewRequest("GET", "/thumb?id="+item.ID+"&preview="+key, nil))
		if key == "" || w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || item.Cover != "" || len(item.Images) != 0 {
			t.Fatalf("%s：预览应独立于封面和文件列表：key=%q，状态=%d，封面=%q", title, key, w.Code, item.Cover)
		}
		img, err := png.Decode(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		if got := color.NRGBAModel.Convert(img.At(0, 0)); got != want {
			t.Fatalf("%s：读错了预览图：%v，预期 %v", title, got, want)
		}
		return item.ID, key
	}
	lib := newLibrary()
	id, oldKey := check(lib, "Direct", red)
	check(lib, "Zip", red)
	check(lib, "Nested", red)
	if key := lib.packagePreviewFor(findItem(t, lib, "TextureOnly")).key; key != "" {
		t.Fatalf("贴图预览不应当成预制件预览：%q", key)
	}
	cache := filepath.Join(data, "package-previews", oldKey+".png")
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(cache, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	lib = newLibrary()
	_, key := check(lib, "Direct", red)
	if stat, err := os.Stat(cache); err != nil || !stat.ModTime().Equal(stamp) || key != oldKey {
		t.Fatalf("重启应复用缓存：%q，%v，%v", key, stat, err)
	}
	req := httptest.NewRequest("GET", "/thumb?id="+id+"&preview="+key, nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, &account{Role: roleGuest, Blocked: []string{"0"}}))
	w := httptest.NewRecorder()
	lib.handleThumb(w, req)
	if w.Code != 404 {
		t.Fatalf("访客不应看到屏蔽分类的缓存预览：%d", w.Code)
	}
	write("Direct.unitypackage", prefabPreviewFixture(t, blue, true))
	if err := os.Chtimes(rawPackage, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	lib.updatePackagePreviews()
	_, key = check(lib, "Direct", blue)
	if key == oldKey {
		t.Fatal("替换素材包后应换缓存键")
	}
	cover, err := os.ReadFile(filepath.Join(data, "package-previews", key+".png"))
	if err != nil {
		t.Fatal(err)
	}
	write("Direct.png", cover)
	lib.install(scanLibrary(lib.roots, nil, nil))
	item := findItem(t, lib, "Direct")
	if item.Cover != "Direct.png" || lib.view(item).PackagePreview != "" {
		t.Fatalf("已有正式封面应当优先：%q", item.Cover)
	}
	w = httptest.NewRecorder()
	lib.handleThumb(w, httptest.NewRequest("GET", "/thumb?id="+id+"&preview="+key, nil))
	if w.Code != 404 {
		t.Fatalf("正式封面出现后应停止提供包内预览：%d", w.Code)
	}
}

func TestArchiveDisplayCover(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	makePNG := func(w, h int, shade color.Color) []byte {
		t.Helper()
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(shade), image.Point{}, draw.Src)
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	red := color.NRGBA{R: 200, A: 255}
	blue := color.NRGBA{B: 200, A: 255}
	product := makePNG(1024, 957, red)
	other := makePNG(512, 512, blue)
	prefab := prefabPreviewFixture(t, blue, true)
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("6374010【Shinano】Dress.zip", desktopArchiveFixture(t,
		archiveFixtureMember{"cover.png", other, zip.Deflate},
		archiveFixtureMember{"Textures/【Shinano】Dress.png", other, zip.Deflate},
		archiveFixtureMember{"【Shinano】Dress.png", product, zip.Deflate},
		archiveFixtureMember{"Dress.unitypackage", prefab, zip.Deflate},
	))
	write("Wrapper.zip", desktopArchiveFixture(t,
		archiveFixtureMember{"Product/Outfit.unitypackage", prefab, zip.Deflate},
		archiveFixtureMember{"Product/preview.png", []byte("corrupt image"), zip.Deflate},
		archiveFixtureMember{"Product/展示图.png", product, zip.Deflate},
	))
	write("Tights.zip", desktopArchiveFixture(t,
		archiveFixtureMember{"Tights.unitypackage", prefab, zip.Deflate},
		archiveFixtureMember{"cover.png", makePNG(128, 128, red), zip.Deflate},
		archiveFixtureMember{"Textures/cover.png", other, zip.Deflate},
		archiveFixtureMember{"../cover.png", other, zip.Deflate},
	))
	newLibrary := func() *library {
		lib := newTestLibrary(t, root)
		lib.dataDir = data
		lib.updatePackagePreviews()
		return lib
	}
	lib := newLibrary()
	check := func(title string, wantW, wantH int, cover bool) string {
		t.Helper()
		item := findItem(t, lib, title)
		view := lib.view(item)
		url := "/thumb?id=" + item.ID + "&preview=" + view.PackagePreview
		w := httptest.NewRecorder()
		lib.handleThumb(w, httptest.NewRequest("GET", url, nil))
		img, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
		if err != nil || w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || img.Width != wantW || img.Height != wantH || view.ArchiveCover != cover || view.PackagePreview == "" {
			t.Fatalf("%s：原图大小、来源或响应不对：%+v, %d, %s, %t, %v", title, img, w.Code, w.Header().Get("Content-Type"), view.ArchiveCover, err)
		}
		if cover && !bytes.Equal(w.Body.Bytes(), product) {
			t.Fatal("展示图应保持原文件字节")
		}
		return url
	}
	url := check("6374010【Shinano】Dress", 1024, 957, true)
	check("Wrapper", 1024, 957, true)
	check("Tights", 2, 2, false)
	w := httptest.NewRecorder()
	lib.handleThumb(w, httptest.NewRequest("GET", url+"&w=360", nil))
	img, _, err := image.DecodeConfig(w.Body)
	if err != nil || img.Width != 360 || img.Height != 336 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("列表应复用缩略图：%+v, %s, %v", img, w.Header().Get("Content-Type"), err)
	}
	lib = newLibrary()
	if check("6374010【Shinano】Dress", 1024, 957, true) != url {
		t.Fatal("重启后应复用展示图和同一 URL")
	}

	write("6374010【Shinano】Dress.png", other)
	lib.install(scanLibrary(lib.roots, nil, nil))
	view := lib.view(findItem(t, lib, "6374010【Shinano】Dress"))
	if view.Cover == "" || view.PackagePreview != "" || view.ArchiveCover {
		t.Fatal("外部正式封面应优先")
	}
}
