package main

import (
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/image/draw"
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
	width, _ := strconv.Atoi(query.Get("w"))
	quality, ok := thumbWidths[width]
	if !ok {
		width, quality = 360, thumbWidths[360]
	}
	file, _, ok := lib.resolveFileFor(r, query.Get("id"), query.Get("n"))
	if !ok {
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
	serve := func() {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeFile(w, r, cache)
	}
	if _, err := os.Stat(cache); err == nil {
		serve()
		return
	}
	select {
	case thumbSlots <- struct{}{}:
		defer func() { <-thumbSlots }()
	case <-r.Context().Done():
		return
	}
	if _, err := os.Stat(cache); err == nil {
		serve()
		return
	}
	if err := makeThumb(file, cache, width, quality); err != nil {
		http.Error(w, "缩略图生成失败", http.StatusUnprocessableEntity)
		return
	}
	serve()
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
