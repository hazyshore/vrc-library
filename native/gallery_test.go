package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGalleryNamingAndPairing(t *testing.T) {
	pair := &Item{Kind: "pair", Title: "水中ソックス", Files: []FileEntry{{Name: "水中ソックス.zip"}}}
	if got := galleryStem(pair, "6569241", 0); got != "水中ソックス" {
		t.Fatalf("第一张 = %q", got)
	}
	if got := galleryStem(pair, "6569241", 2); got != "水中ソックス [BOOTH-03]" {
		t.Fatalf("第三张 = %q", got)
	}
	multi := &Item{Kind: "folder", Files: []FileEntry{{Name: "a.zip"}, {Name: "b.zip"}}}
	if got := galleryStem(multi, "123", 4); got != "Booth-123-05" {
		t.Fatalf("多包 = %q", got)
	}
	if got := pairStem("水中ソックス [BOOTH-03].jpg", ".jpg"); got != "水中ソックス" {
		t.Fatalf("pairStem = %q", got)
	}

	root := t.TempDir()
	touch(t, root, "FullSet/水中ソックス.zip", "FullSet/水中ソックス.png", "FullSet/水中ソックス [BOOTH-02].jpg", "FullSet/水中ソックス [BOOTH-03].jpg")
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 1 {
		t.Fatalf("BOOTH 商品图应归到同一个素材：%d 个", len(index.Items))
	}
	item := index.Items[0]
	if item.Cover != "水中ソックス.png" || len(item.Images) != 3 || item.Images[0] != "水中ソックス.png" {
		t.Fatalf("封面与顺序：cover=%q images=%v", item.Cover, item.Images)
	}
}

func bigPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	r := rand.New(rand.NewSource(1))
	for y := 0; y < 1600; y++ {
		for x := 0; x < 2400; x++ {
			img.Set(x, y, color.RGBA{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256)), 255})
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	if buf.Len() <= galleryReencode {
		t.Fatalf("测试图应大于 2 MB：%d", buf.Len())
	}
	return buf.Bytes()
}

func TestDownloadGalleryShrinksAndSkipsNonImages(t *testing.T) {
	imageGap = 0
	defer func() { imageGap = imageInterval }()
	big := bigPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(big)
		case "/video":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("mp4"))
		default:
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write([]byte("\xff\xd8small"))
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	name, err := downloadGalleryImage(server.URL+"/big.png", dir, "Booth-1-02")
	if err != nil || name != "Booth-1-02.jpg" {
		t.Fatalf("name=%q err=%v", name, err)
	}
	info, _ := os.Stat(filepath.Join(dir, name))
	if info.Size() > galleryReencode {
		t.Fatalf("超过 2 MB 的图应缩小，现在 %d 字节", info.Size())
	}
	decoded, _, err := image.DecodeConfig(mustOpen(t, filepath.Join(dir, name)))
	if err != nil || decoded.Width != galleryMaxWidth {
		t.Fatalf("应缩到 %d 宽：%+v %v", galleryMaxWidth, decoded, err)
	}
	if name, err := downloadGalleryImage(server.URL+"/video", dir, "Booth-1-03"); err != nil || name != "" {
		t.Fatalf("视频应跳过：%q %v", name, err)
	}
	if name, _ := downloadGalleryImage(server.URL+"/small.jpg", dir, "Booth-1-04"); name != "Booth-1-04.jpg" {
		t.Fatalf("小图原样保存：%q", name)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, ".vrclib-*")); len(leftovers) != 0 {
		t.Fatal("不应留下临时文件")
	}
}

func mustOpen(t *testing.T, p string) *os.File {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestFillGallerySkipsExistingMainImage(t *testing.T) {
	imageGap = 0
	defer func() { imageGap = imageInterval }()
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("\xff\xd8x"))
	}))
	defer server.Close()
	root := t.TempDir()
	touch(t, root, "FullSet/Socks.zip", "FullSet/Socks.png")
	lib := newTestLibrary(t, root)
	item := lib.index.Items[0]
	item.Booth = "6569241"
	lib.boothCache["6569241"] = &boothInfo{Status: "ok", ImagesVer: 1, Images: []string{server.URL + "/1.jpg", server.URL + "/2.jpg", server.URL + "/3.jpg"}}
	if err := lib.fillGallery(item); err != nil {
		t.Fatal(err)
	}
	if strings.Join(requests, ",") != "/2.jpg,/3.jpg" {
		t.Fatalf("第一张已有，应只下 2、3：%v", requests)
	}
	for _, n := range []string{"Socks [BOOTH-02].jpg", "Socks [BOOTH-03].jpg"} {
		if !fileExists(root, "FullSet/"+n) || !containsString(item.Images, n) {
			t.Fatalf("缺少 %s：%v", n, item.Images)
		}
	}
	if !lib.boothCache["6569241"].GalleryDone[galleryKey(item)] {
		t.Fatal("应记为已补过")
	}
	if lib.galleryPendingCount() != 0 {
		t.Fatal("补完后不应再待补")
	}
}

func TestFolderCoverIgnoresBoothGallerySuffix(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "动画/Touch Test/ToeMotion_v2.rar", "动画/Touch Test/ToeMotion_v2.jpg", "动画/Touch Test/ToeMotion_v2 [BOOTH-02].jpg", "动画/Touch Test/下载说明.txt")
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 1 || index.Items[0].Cover != "ToeMotion_v2.jpg" || index.Items[0].Images[0] != "ToeMotion_v2.jpg" {
		t.Fatalf("封面应是原图：%+v", index.Items[0])
	}
}

// 旧版抓的资料没有图片列表：后台也要补（先读图片列表），进度里算待补。
func TestGalleryNeedsOldCache(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "FullSet/Socks.zip", "FullSet/Socks.png")
	lib := newTestLibrary(t, root)
	item := lib.index.Items[0]
	item.Booth = "6569241"
	lib.boothCache["6569241"] = &boothInfo{Status: "ok"}
	if lib.galleryPendingCount() != 1 || lib.nextGalleryItem() != item {
		t.Fatal("没有图片列表的旧资料应算待补")
	}
	lib.boothCache["6569241"] = &boothInfo{Status: "ok", ImagesVer: 1, Images: []string{"a"}}
	if lib.galleryPendingCount() != 0 || lib.nextGalleryItem() != nil {
		t.Fatal("商品图不比本地多时不用补")
	}
}
