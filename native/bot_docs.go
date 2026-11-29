package main

import (
	"bytes"
	"html/template"
	"net/http"
	"sync"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var helpDocLayout = template.Must(template.New("help-doc").Parse(`<!doctype html>
<html lang="zh-CN">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · VRC 素材库</title>
<style>
  :root { color-scheme: light dark; font: 16px/1.65 system-ui, "Microsoft YaHei UI", sans-serif; }
  body { margin: 0; background: Canvas; color: CanvasText; }
  nav, main { max-width: 54rem; margin: 0 auto; padding: 1rem 1.25rem; }
  nav { display: flex; flex-wrap: wrap; gap: .6rem 1.25rem; border-bottom: 1px solid color-mix(in srgb, CanvasText 19%, Canvas); font-size: .92rem; }
  main { overflow-wrap: anywhere; padding-bottom: 3rem; }
  h1, h2 { line-height: 1.3; }
  h1 { margin: .45rem 0 1rem; font-size: clamp(1.7rem, 3.2vw, 2.15rem); }
  h2 { margin: 2rem 0 .6rem; font-size: 1.22rem; }
  li + li { margin-top: .35rem; }
  pre, code { background: color-mix(in srgb, CanvasText 8%, Canvas); border-radius: .3rem; }
  code { padding: .12em .24em; font-size: .87em; }
  pre { padding: .85rem; overflow: auto; }
  pre code { padding: 0; background: transparent; }
  table { border-collapse: collapse; width: 100%; font-size: .92rem; }
  th, td { padding: .45rem .55rem; border-bottom: 1px solid color-mix(in srgb, CanvasText 19%, Canvas); text-align: left; vertical-align: top; }
  @media (max-width: 480px) { th, td { padding-inline: .28rem; } nav, main { padding-inline: .8rem; } }
</style>
<nav aria-label="帮助文档">
  <a href="../">素材库</a>
  <a href="robot-integrations.md">机器人接入</a>
  <a href="qq-robot.md">Coopanion / QQ</a>
  <a href="bot-api.md">HTTP API</a>
  <a href="usage-notice.md">使用边界与免责声明</a>
</nav>
<main>{{.Body}}</main>
</html>`))

func helpDocHandler(name, title string) http.HandlerFunc {
	render := sync.OnceValues(func() ([]byte, error) {
		markdown, err := staticFiles.ReadFile("static/docs/" + name)
		if err != nil {
			return nil, err
		}
		var rendered, page bytes.Buffer
		if err := goldmark.New(goldmark.WithExtensions(extension.Table)).Convert(markdown, &rendered); err != nil {
			return nil, err
		}
		// Only application-embedded Markdown is rendered, with raw HTML disabled.
		err = helpDocLayout.Execute(&page, struct {
			Title string
			Body  template.HTML
		}{title, template.HTML(rendered.String())})
		return page.Bytes(), err
	})
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		page, err := render()
		if err != nil {
			http.Error(w, "帮助文档无法打开", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'self'")
		if r.Method == http.MethodGet {
			_, _ = w.Write(page)
		}
	}
}
