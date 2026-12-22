package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"
)

// 浏览器本地解析保存的网页。只接收用户核对过的公开字段，不接收原网页和登录信息。
func importedPayhipProduct(ref string, card catalogCard, cover []byte) (sourceCandidate, error) {
	if ref == "" || storeProductURL("payhip", card.URL) != ref {
		return sourceCandidate{}, errors.New("请核对 Payhip 店铺和商品链接")
	}
	c, err := normalizeSource(sourceCandidate{URL: ref, Name: sourceGPTClip(card.Name, 450), Shop: sourceGPTClip(card.Shop, 150)})
	if err != nil || c.Name == "" || blockedProductName(c.Name) {
		return sourceCandidate{}, errors.New("请填写商品名称，不能导入验证页或错误页")
	}
	d := &productDetails{BodyVersion: 1, Imported: true, Fetched: time.Now().Unix(), Desc: sourceGPTClip(card.Desc, 24000), Price: sourceGPTClip(card.Price, 80)}
	if u, err := safeSourceURL(card.Thumb); err == nil && (u.Host == "payhip.com" || strings.HasSuffix(u.Host, ".payhip.com")) {
		u.RawQuery, u.Fragment, u.ForceQuery = "", "", false
		c.Thumb = u.String()
		d.Images = []string{c.Thumb}
	}
	if len(cover) > 0 {
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(cover))
		if err != nil || len(cover) > 2<<20 || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels ||
			(kind != "png" && kind != "jpeg" && kind != "webp" && kind != "gif") {
			return sourceCandidate{}, errors.New("封面须为不超过 2 MB 的 PNG、JPEG、WebP 或 GIF 图片")
		}
		c.Preview = fmt.Sprintf("%x", sha256.Sum256(cover))
	}
	c.Details = d
	return c, nil
}
