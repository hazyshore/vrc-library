package main

// AI 捏脸的对比图：参考图和刚拍的截图分在两条消息里、大小角度都不一样，看图模型比不出细节。
// 这里把两张拼成一张发给 AI：左边参考图（AI 给过 ref_box 就只取脸那块），右边截图，缩到一样高，
// 两边画同样的横向刻度线（每 10% 一条，中间那条深一点），截图上再画一条眼睛高度的线（vrc_face capture 给了 eyeY 时）。
// 只用标准库：自己做缩放（按面积平均），不引新依赖。

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"
)

const (
	faceCmpHeight = 640 // 拼好后的高度
	faceCmpGap    = 16
)

// decodeDataURL：data:image/...;base64,... → 图片（WebP 标准库解不了，返回 nil）
func decodeDataURL(u string) image.Image {
	i := strings.Index(u, ";base64,")
	if !strings.HasPrefix(u, "data:image/") || i < 0 {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(u[i+8:])
	if err != nil {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	return img
}

// cropBox：按比例 [x, y, w, h]（0～1）裁一块；不合理时整张
func cropBox(img image.Image, box []float64) image.Image {
	b := img.Bounds()
	if len(box) != 4 {
		return img
	}
	x, y, w, h := box[0], box[1], box[2], box[3]
	if !(x >= 0 && y >= 0 && w > 0.05 && h > 0.05 && x+w <= 1.001 && y+h <= 1.001) {
		return img
	}
	r := image.Rect(b.Min.X+int(x*float64(b.Dx())), b.Min.Y+int(y*float64(b.Dy())), b.Min.X+int((x+w)*float64(b.Dx())), b.Min.Y+int((y+h)*float64(b.Dy()))).Intersect(b)
	if r.Dx() < 16 || r.Dy() < 16 {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

// scaleTo：缩放到 w×h，每个目标像素取源图对应区域的平均色（缩小时不糊成锯齿）
func scaleTo(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(rgba, rgba.Bounds(), src, sb.Min, draw.Src)
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, b, n uint32
			for yy := y0; yy < y1 && yy < sh; yy++ {
				row := rgba.Pix[yy*rgba.Stride:]
				for xx := x0; xx < x1 && xx < sw; xx++ {
					p := row[xx*4:]
					r, g, b, n = r+uint32(p[0]), g+uint32(p[1]), b+uint32(p[2]), n+1
				}
			}
			if n == 0 {
				continue
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
	return dst
}

// hline：在 [x0, x1) 画一条半透明横线
func hline(img *image.RGBA, x0, x1, y int, c color.RGBA) {
	if y < 0 || y >= img.Bounds().Dy() {
		return
	}
	a := uint32(c.A)
	for x := x0; x < x1; x++ {
		p := img.Pix[y*img.Stride+x*4:]
		p[0] = uint8((uint32(p[0])*(255-a) + uint32(c.R)*a) / 255)
		p[1] = uint8((uint32(p[1])*(255-a) + uint32(c.G)*a) / 255)
		p[2] = uint8((uint32(p[2])*(255-a) + uint32(c.B)*a) / 255)
	}
}

// faceCompare：拼对比图，返回 JPEG 的 data URL；参考图解不开时返回空（照旧只发截图）。
// box 是参考图里脸的位置（AI 给的 ref_box），faceBox 是截图里脸的位置（Unity 按网格算的），两边都往外放一圈再裁，脸对脸比
func faceCompare(ref, shot string, box, faceBox []float64, eyeY float64) string {
	a, b := decodeDataURL(ref), decodeDataURL(shot)
	if a == nil || b == nil {
		return ""
	}
	a = cropBox(a, padBox(box))
	if fb := padBox(faceBox); fb != nil {
		if eyeY > 0 {
			eyeY = (eyeY - fb[1]) / fb[3]
		}
		b = cropBox(b, fb)
	}
	H := faceCmpHeight
	wa := max(1, a.Bounds().Dx()*H/max(1, a.Bounds().Dy()))
	wb := max(1, b.Bounds().Dx()*H/max(1, b.Bounds().Dy()))
	if wa > H*2 { // 很宽的参考图（全身横图）：限制宽度，不然右边截图太小
		wa = H * 2
	}
	left, right := scaleTo(a, wa, H), scaleTo(b, wb, H)
	out := image.NewRGBA(image.Rect(0, 0, wa+faceCmpGap+wb, H))
	draw.Draw(out, out.Bounds(), image.NewUniform(color.RGBA{255, 255, 255, 255}), image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(0, 0, wa, H), left, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(wa+faceCmpGap, 0, wa+faceCmpGap+wb, H), right, image.Point{}, draw.Src)
	for i := 1; i < 10; i++ { // 刻度线：两边同样高度
		y := H * i / 10
		c := color.RGBA{0, 200, 255, 70}
		if i == 5 {
			c.A = 140
		}
		hline(out, 0, wa, y, c)
		hline(out, wa+faceCmpGap, wa+faceCmpGap+wb, y, c)
	}
	if eyeY > 0.05 && eyeY < 0.95 { // 截图上的眼睛高度
		y := int(eyeY * float64(H))
		for d := -1; d <= 1; d++ {
			hline(out, wa+faceCmpGap, wa+faceCmpGap+wb, y+d, color.RGBA{255, 60, 90, 170})
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85}) != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// padBox：[x, y, w, h] 四边各放宽 8%（不超出整张图）
func padBox(box []float64) []float64 {
	if len(box) != 4 || box[2] <= 0 || box[3] <= 0 {
		return nil
	}
	px, py := box[2]*0.08, box[3]*0.08
	x0, y0 := max(0, box[0]-px), max(0, box[1]-py)
	x1, y1 := min(1, box[0]+box[2]+px), min(1, box[1]+box[3]+py)
	return []float64{x0, y0, x1 - x0, y1 - y0}
}

// faceReference：对话里最近一张用户自己附的图（参考图）
func faceReference(history []aiMsg) string {
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Role == "user" && !m.Shot && len(m.Images) > 0 {
			return m.Images[0]
		}
	}
	return ""
}
