package main

import (
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type pausedThumbResponse struct {
	*httptest.ResponseRecorder
	started, release chan struct{}
}

func (w *pausedThumbResponse) Write(b []byte) (int, error) {
	close(w.started)
	<-w.release
	return w.ResponseRecorder.Write(b)
}

func TestThumbReleasesDecoderBeforeSending(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Assets/Image.zip")
	f, err := os.Create(filepath.Join(root, "Assets", "Image.png"))
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 30, 30)))
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	w := &pausedThumbResponse{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	req := httptest.NewRequest("GET", "/thumb?id="+findItem(t, lib, "Image").ID+"&n=Image.png&w=360", nil)
	done := make(chan struct{})
	go func() { defer close(done); lib.handleThumb(w, req) }()
	defer func() { close(w.release); <-done }()
	select {
	case <-w.started:
	case <-time.After(time.Second):
		t.Fatal("缩略图未发送")
	}
	if len(thumbSlots) != 0 {
		t.Fatal("慢客户端占用了缩略图解码名额")
	}
}

// Go 解不开但确实是图片的文件（这里用截断的 PNG），缩略图接口直接给原图；不是图片的照旧报错。
func TestThumbFallsBackToRawImage(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Assets/Broken.zip", "Assets/Fake.zip", "Assets/Fake.png")
	// PNG 文件头 + 半截 IHDR：浏览器认得出是 PNG，Go 解码报错
	broken := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x01"), make([]byte, 64)...)
	if err := os.WriteFile(filepath.Join(root, "Assets", "Broken.png"), broken, 0o644); err != nil {
		t.Fatal(err)
	}
	lib := newTestLibrary(t, root)
	get := func(title string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		lib.handleThumb(w, httptest.NewRequest("GET", "/thumb?id="+findItem(t, lib, title).ID+"&n="+title+".png&w=360", nil))
		return w
	}
	for i := 0; i < 2; i++ { // 第二次走「失败过」的记录，结果一样
		if w := get("Broken"); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.Len() != len(broken) {
			t.Fatalf("第 %d 次：解不开的图片应直接给原图：%d %q %d", i+1, w.Code, w.Header().Get("Content-Type"), w.Body.Len())
		}
	}
	if w := get("Fake"); w.Code != 422 {
		t.Fatalf("不是图片的文件不能当原图给出去：%d %q", w.Code, w.Header().Get("Content-Type"))
	}
}
