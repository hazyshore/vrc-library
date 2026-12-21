package main

import (
	"crypto/sha256"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const maxProductMedia = 64 << 20

var productMediaSlots = make(chan struct{}, 3)
var boothPreviewSlots = make(chan struct{}, 6)

// 正文动图可能有数十 MB。按原字节流转发并缓存，避免解码整段动画或转换成静态缩略图。
func (lib *library) serveProductMedia(w http.ResponseWriter, r *http.Request, src string, persist bool) {
	dir := lib.dataPath("source-previews")
	name := fmt.Sprintf("%x", sha256.Sum256([]byte("product-image\x00"+src)))
	path := filepath.Join(dir, name)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	serveCached := func() bool {
		file, err := os.Open(path)
		if err != nil {
			return false
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxProductMedia {
			return false
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeContent(w, r, name, stat.ModTime(), file)
		return true
	}
	if serveCached() {
		return
	}
	// BOOTH 列表缩略图不与其他商店的大动图争用传输位置。
	booth := catalogImage(src) != ""
	slots := productMediaSlots
	if booth && !persist {
		slots = boothPreviewSlots
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-r.Context().Done():
		return
	}
	if serveCached() {
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", src, nil)
	if err != nil || !proxiedImageURL(src) {
		http.NotFound(w, r)
		return
	}
	req.Header.Set("User-Agent", boothUserAgent)
	if booth {
		req.Header.Set("Referer", "https://booth.pm/")
	}
	client := *sourceImageHTTP
	client.Timeout = 2 * time.Minute
	res, err := client.Do(req)
	if err != nil {
		http.Error(w, "商品图片暂时无法读取", 502)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > maxProductMedia {
		http.Error(w, "商品图片不可用或超过大小限制", 502)
		return
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		http.Error(w, "图片缓存目录不可用", 500)
		return
	}
	temp, err := os.CreateTemp(dir, ".product-*.part")
	if err != nil {
		http.Error(w, "无法创建图片缓存", 500)
		return
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	reader := &io.LimitedReader{R: res.Body, N: maxProductMedia + 1}
	cfg, kind, err := image.DecodeConfig(io.TeeReader(reader, temp))
	mime := map[string]string{"jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp"}[kind]
	if err != nil || mime == "" || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		http.Error(w, "商品图片格式无效", 502)
		return
	}
	if _, err = temp.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "图片缓存不可用", 500)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if res.ContentLength > 0 {
		w.Header().Set("Content-Length", fmt.Sprint(res.ContentLength))
	}
	header, err := io.Copy(w, temp)
	if err != nil {
		return
	}
	if !persist {
		_, _ = io.Copy(w, reader)
		return
	}
	rest, err := io.Copy(io.MultiWriter(temp, w), reader)
	if err != nil || reader.N == 0 || (res.ContentLength >= 0 && header+rest != res.ContentLength) {
		return
	}
	if temp.Close() == nil {
		_ = os.Rename(temp.Name(), path)
		lib.products.scheduleClean()
	}
}
