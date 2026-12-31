package main

// 页面的样式、脚本带上内容指纹（styles.css?v=…、js/core.js?v=…），浏览器可以长期缓存；index.html 本身照旧不缓存。
// 以前样式、脚本全是 no-store：每次打开页面都要重新下载 30 来个文件。经 FRP 之类的转发访问时，同时开的连接多了偶尔会被断开
// （2026-10-28 实测用户的外网地址：并发 30 个请求，有 4 个在 5 秒时被断开、没有任何响应），哪个文件没下到，页面就是坏的。
// 指纹是所有页面文件内容的摘要：升级后指纹变了，浏览器自然拿新的（飞牛小窗里也一样立即用上新界面）。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"html"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const guideExampleTitle = "⭐発売記念セール開催中⭐ Foxfire Grace 『22アバター対応』"

var (
	assetOnce  sync.Once
	assetTag   string
	indexBytes []byte
	loginBytes []byte
	assetRef   = regexp.MustCompile(`(href|src)="((?:js/[\w.-]+\.js)|styles\.css)"`)
	loginRef   = regexp.MustCompile(`(href|src|data-image)="(login/[\w.-]+|js/i18n\.js)"`)
)

// 只有飞牛内嵌窗口使用宿主语言。旧版未提供语言时默认中文。
func fnosLanguage() string {
	if deployment != "fnos" && deployment != fnosTestDeployment && os.Getenv("TRIM_PKGVAR") == "" {
		return ""
	}
	lang, _, _ := strings.Cut(strings.ReplaceAll(os.Getenv("TRIM_SYS_LANGUAGE"), "_", "-"), "-")
	switch strings.ToLower(lang) {
	case "", "zh":
		return "zh-CN"
	case "ja":
		return "ja-JP"
	default:
		return "en-US"
	}
}

// loadAssets：算一次指纹，并把 index.html 里的样式、脚本地址换成带指纹的。
func loadAssets(static fs.FS) {
	assetOnce.Do(func() {
		var names []string
		_ = fs.WalkDir(static, ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				names = append(names, p)
			}
			return nil
		})
		sort.Strings(names)
		h := sha256.New()
		for _, n := range names {
			data, _ := fs.ReadFile(static, n)
			h.Write([]byte(n + "\x00"))
			h.Write(data)
		}
		assetTag = hex.EncodeToString(h.Sum(nil))[:12]
		appTitle := "VRC 素材库"
		if deployment == fnosTestDeployment {
			appTitle += "（测试版）"
		}
		page, _ := fs.ReadFile(static, "index.html")
		page = bytes.ReplaceAll(page, []byte("{{fnosLanguage}}"), []byte(fnosLanguage()))
		page = bytes.ReplaceAll(page, []byte("{{appTitle}}"), []byte(appTitle))
		page = bytes.ReplaceAll(page, []byte("{{userCookieName}}"), []byte(instanceCookieName(userCookie)))
		page = bytes.ReplaceAll(page, []byte("{{guideExampleTitle}}"), []byte(html.EscapeString(guideExampleTitle)))
		page = bytes.ReplaceAll(page, []byte("{{guideExampleDisplay}}"), []byte(html.EscapeString(cleanTitle(guideExampleTitle))))
		indexBytes = assetRef.ReplaceAll(page, []byte(`$1="$2?v=`+assetTag+`"`))
		login, _ := fs.ReadFile(static, "login/index.html")
		if deployment == "docker" {
			login = bytes.Replace(login, []byte("<html "), []byte(`<html data-docker="1" `), 1)
		}
		login = bytes.ReplaceAll(login, []byte("{{fnosLanguage}}"), []byte(fnosLanguage()))
		login = bytes.ReplaceAll(login, []byte("{{userCookieName}}"), []byte(instanceCookieName(userCookie)))
		login = bytes.ReplaceAll(login, []byte("{{appTitle}}"), []byte(appTitle))
		loginBytes = loginRef.ReplaceAll(login, []byte(`$1="$2?v=`+assetTag+`"`))
	})
}

// serveIndex：主页面（不缓存）。
func serveIndex(w http.ResponseWriter, static fs.FS) {
	loadAssets(static)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(indexBytes)
}

// staticCacheControl：带着当前指纹的样式、脚本可以缓存一年；其余（不带指纹或指纹过时的）不缓存。
func staticCacheControl(static fs.FS, r *http.Request) string {
	loadAssets(static)
	if v := r.URL.Query().Get("v"); v != "" && v == assetTag {
		return "public, max-age=31536000, immutable"
	}
	return "no-store"
}
