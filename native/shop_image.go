package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
)

// 客户端裁剪后再上传，服务端再次限制尺寸并重新编码，避免保存原图或任意上传内容。
func (lib *library) handleShopImage(w http.ResponseWriter, r *http.Request) {
	if lib.contribs == nil {
		w.WriteHeader(503)
		return
	}
	dir := filepath.Join(filepath.Dir(lib.contribs.path), "shop-images")
	icon := r.URL.Query().Get("kind") == "icon"
	ext, mime, limit := ".jpg", "image/jpeg", 640
	if icon {
		ext, mime, limit = ".png", "image/png", 128
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		id := r.URL.Query().Get("id")
		if !validShopID(id, 32) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeFile(w, r, filepath.Join(dir, id+ext))
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if !isAdmin(r) {
		writeJSON(w, 403, map[string]string{"error": "只有管理员可以上传商品图片"})
		return
	}
	fail := func(msg string) { writeJSON(w, 400, map[string]string{"error": msg}) }
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		fail("裁剪后的图片不能超过 2 MB")
		return
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2048 || cfg.Height > 2048 {
		fail("请上传裁剪后的 JPG 或 PNG 图片，尺寸不超过 2048×2048")
		return
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		fail("图片无法读取，请重新选择")
		return
	}
	// 防御性居中裁剪为正方形，不放大小图；透明背景合成白色。
	bounds := src.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	rect := image.Rect(bounds.Min.X+(bounds.Dx()-side)/2, bounds.Min.Y+(bounds.Dy()-side)/2, 0, 0)
	rect.Max = rect.Min.Add(image.Pt(side, side))
	size := min(side, limit)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	if !icon {
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	}
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, rect, draw.Over, nil)
	var out bytes.Buffer
	if icon {
		err = png.Encode(&out, dst)
	} else {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 78})
	}
	if err != nil {
		fail("图片压缩失败")
		return
	}
	hash := sha256.Sum256(out.Bytes())
	id := hex.EncodeToString(hash[:])
	if err = os.MkdirAll(dir, 0700); err == nil {
		err = writeBytesAtomic(filepath.Join(dir, id+ext), out.Bytes())
	}
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "图片保存失败，请重试"})
		return
	}
	writeJSON(w, 200, map[string]any{"image": id, "width": size, "height": size, "bytes": out.Len()})
}
