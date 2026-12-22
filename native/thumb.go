package main

import (
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	thumbVersion   = "1"
	maxThumbPixels = 60_000_000
)

// NAS CPU 弱，同时最多解码 2 张原图；生成过的缩略图写入应用私有目录，原文件不改动。
var thumbSlots = make(chan struct{}, 2)

var thumbWidths = map[int]int{360: 82, 720: 84, 1600: 88}

func (lib *library) handleThumb(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if key := query.Get("importCover"); key != "" {
		lib.serveImportCover(w, r, key)
		return
	}
	if key := query.Get("preview"); key != "" {
		lib.servePackagePreview(w, r, key)
		return
	}
	width, _ := strconv.Atoi(query.Get("w"))
	quality, ok := thumbWidths[width]
	if !ok {
		width, quality = 360, thumbWidths[360]
	}
	file, item, ok := lib.resolveFileFor(r, query.Get("id"), query.Get("n"))
	if !ok || item.isDownloadImage(query.Get("n")) {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%d", thumbVersion, file, info.ModTime().UnixNano(), info.Size(), width)))
	cache := filepath.Join(lib.dataDir, "thumbs", fmt.Sprintf("%x", sum[:1]), fmt.Sprintf("%x.jpg", sum))
	if serveCachedThumb(w, r, file, cache, width, quality) || r.Context().Err() != nil {
		return
	}
	// Go 解不开、浏览器却能显示的图（不太规范的 JPEG、AVIF、动态 WebP 等）：不太大就直接给原图，
	// 免得卡片空着。原图要有看原图的权限（和 /raw 一样）。
	if info.Size() <= thumbRawFallback && lib.serveRawImage(w, r, file) {
		return
	}
	http.Error(w, "缩略图生成失败", http.StatusUnprocessableEntity)
}

func serveCachedThumb(w http.ResponseWriter, r *http.Request, file, cache string, width, quality int) bool {
	serve := func() {
		w.Header().Set("Content-Type", "image/jpeg")
		if w.Header().Get("Cache-Control") == "" {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		http.ServeFile(w, r, cache)
	}
	if _, err := os.Stat(cache); err == nil {
		serve()
		return true
	}
	generated := func() bool {
		if _, failed := thumbFailed.Load(cache); failed {
			return false
		}
		select {
		case thumbSlots <- struct{}{}:
			defer func() { <-thumbSlots }()
		case <-r.Context().Done():
			return false
		}
		if _, err := os.Stat(cache); err == nil {
			return true
		}
		if _, failed := thumbFailed.Load(cache); failed {
			return false
		}
		if err := makeThumb(file, cache, width, quality); err != nil {
			thumbFailed.Store(cache, true)
			log.Printf("缩略图生成失败 %s：%v", file, err)
			return false
		}
		return true
	}()
	if r.Context().Err() != nil {
		return false
	}
	if generated {
		serve()
		return true
	}
	return false
}

const thumbRawFallback = 10 << 20

// 生成失败过的缩略图（键是缓存路径，含文件修改时间和大小，文件变了自然换键）
var thumbFailed sync.Map

func (lib *library) serveRawImage(w http.ResponseWriter, r *http.Request, file string) bool {
	if a := currentUser(r); a != nil {
		_, item, ok := lib.resolveFileFor(r, r.URL.Query().Get("id"), r.URL.Query().Get("n"))
		lib.mu.RLock()
		allowed := ok && canDownloadItem(a, item)
		lib.mu.RUnlock()
		if !allowed {
			return false
		}
	}
	handle, err := os.Open(file)
	if err != nil {
		return false
	}
	defer handle.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(handle, head)
	kind := http.DetectContentType(head[:n])
	if strings.ToLower(filepath.Ext(file)) == ".avif" && kind == "application/octet-stream" {
		kind = "image/avif"
	}
	if !strings.HasPrefix(kind, "image/") {
		return false
	}
	if _, err := handle.Seek(0, io.SeekStart); err != nil {
		return false
	}
	info, err := handle.Stat()
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", info.ModTime(), handle)
	return true
}

func makeThumb(source, target string, width, quality int) error {
	handle, err := os.Open(source)
	if err != nil {
		return err
	}
	config, _, err := image.DecodeConfig(handle)
	if err != nil {
		handle.Close()
		return err
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > maxThumbPixels {
		handle.Close()
		return fmt.Errorf("图片尺寸不安全：%dx%d", config.Width, config.Height)
	}
	if _, err = handle.Seek(0, 0); err != nil {
		handle.Close()
		return err
	}
	decoded, _, err := image.Decode(handle)
	handle.Close()
	if err != nil {
		return err
	}
	bounds := decoded.Bounds()
	targetW := min(width, bounds.Dx())
	targetH := max(1, bounds.Dy()*targetW/bounds.Dx())
	// 竖长图限制高度，避免详情页生成超长缩略图。
	if targetH > width*2 {
		targetH = width * 2
		targetW = max(1, bounds.Dx()*targetH/bounds.Dy())
	}
	canvas := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{color.RGBA{246, 248, 250, 255}}, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(canvas, canvas.Bounds(), decoded, bounds, draw.Over, nil)

	if err = os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(target), ".thumb-*.tmp")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if err = jpeg.Encode(temporary, canvas, &jpeg.Options{Quality: quality}); err != nil {
		temporary.Close()
		return err
	}
	if err = temporary.Close(); err != nil {
		return err
	}
	return os.Rename(name, target)
}
