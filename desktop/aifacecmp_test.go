package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func testJPEG(t *testing.T, w, h int, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// 对比图：左参考图（按 ref_box 裁）右截图，一样高；有刻度线和眼睛线；解不开时返回空
func TestFaceCompare(t *testing.T) {
	ref := testJPEG(t, 1000, 500, color.RGBA{200, 40, 40, 255})
	shot := testJPEG(t, 768, 768, color.RGBA{40, 40, 200, 255})
	out := faceCompare(ref, shot, []float64{0.25, 0, 0.5, 1}, nil, 0.55)
	img := decodeDataURL(out)
	if img == nil {
		t.Fatal("没拼出来")
	}
	// 参考图裁 x 0.25～0.75 再四边放宽 8% → 580×500，缩到 742×640；截图 640×640；中间 16
	if b := img.Bounds(); b.Dx() != 742+faceCmpGap+640 || b.Dy() != faceCmpHeight {
		t.Fatalf("尺寸不对：%v", b)
	}
	r, _, bl, _ := img.At(100, 100).RGBA()
	if r>>8 < 150 || bl>>8 > 90 {
		t.Fatalf("左边应是参考图（红）：%v", img.At(100, 100))
	}
	r, _, bl, _ = img.At(742+faceCmpGap+100, 100).RGBA()
	if bl>>8 < 150 || r>>8 > 90 {
		t.Fatalf("右边应是截图（蓝）：%v", img.At(742+faceCmpGap+100, 100))
	}
	eye := int(0.55 * faceCmpHeight)
	r, _, _, _ = img.At(742+faceCmpGap+100, eye).RGBA()
	if r>>8 < 120 {
		t.Fatalf("右边应有眼睛高度的红线：%v", img.At(742+faceCmpGap+100, eye))
	}
	// 截图按 faceBox 裁，眼睛线跟着换算：faceBox 下半张，眼睛在 0.75 → 裁后 0.5 附近
	half := decodeDataURL(faceCompare(ref, shot, nil, []float64{0, 0.5, 1, 0.5}, 0.75))
	if half == nil || half.Bounds().Dy() != faceCmpHeight {
		t.Fatal("按 faceBox 裁截图失败")
	}
	if faceCompare("data:image/webp;base64,AAAA", shot, nil, nil, 0) != "" || faceCompare("", shot, nil, nil, 0) != "" {
		t.Fatal("参考图解不开时不拼")
	}
	if faceBoxArg([]any{0.1, 0.1, 0.5, 0.5}) == nil || faceBoxArg([]any{0.8, 0, 0.5, 0.5}) != nil || faceBoxArg("x") != nil {
		t.Fatal("ref_box 检查")
	}
	if faceReference([]aiMsg{{Role: "user", Images: []string{"a"}}, {Role: "user", Images: []string{"b"}, Shot: true}}) != "a" {
		t.Fatal("参考图要取用户自己附的，不取截图")
	}
}
