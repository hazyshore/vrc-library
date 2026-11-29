package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 诊断页（/diag）：看飞牛转发给应用的请求里带了哪些信息，用来判断能不能直接认出是哪个 NAS 账号，
// 省得自己做账号密码。只读，不改任何东西。
//
//   - 列出请求头和 Cookie 的名字；值一律打码，只留开头 3 个字和长度（Host、User-Agent 这类不敏感的照原样显示）；
//   - 看起来像 JWT 的值，把中间那段（声明）解开，列出字段名和打码后的值，签名部分不显示；
//   - 记下最近 20 次打开主页（/）的请求，分别从飞牛桌面、外网地址、局域网直连打开时都能对比；只存在内存里，重启就清空。

const diagKeep = 20

var diagPlain = map[string]bool{
	"Host": true, "User-Agent": true, "Accept": true, "Accept-Language": true, "Accept-Encoding": true,
	"Connection": true, "Cache-Control": true, "Pragma": true, "Upgrade-Insecure-Requests": true,
	"Sec-Fetch-Dest": true, "Sec-Fetch-Mode": true, "Sec-Fetch-Site": true, "Sec-Fetch-User": true,
	"Sec-Ch-Ua": true, "Sec-Ch-Ua-Mobile": true, "Sec-Ch-Ua-Platform": true, "X-Forwarded-Proto": true,
	"Dnt": true, "Priority": true, "Origin": true, "Content-Type": true, "Content-Length": true,
}

type diagPair struct {
	Name  string     `json:"name"`
	Value string     `json:"value"`
	JWT   []diagPair `json:"jwt,omitempty"` // 值是 JWT 时解开的声明
}

type diagRequest struct {
	Time    int64      `json:"time"`
	Method  string     `json:"method"`
	Path    string     `json:"path"`
	Query   []diagPair `json:"query,omitempty"`
	Remote  string     `json:"remote"`
	Headers []diagPair `json:"headers"`
	Cookies []diagPair `json:"cookies"`
	Client  *diagPair  `json:"client,omitempty"` // 诊断页在浏览器里看到的（是否在飞牛桌面里等），由页面回报
}

var diagState = struct {
	sync.Mutex
	recent []diagRequest
}{}

// maskValue：留开头 3 个字和长度。
func maskValue(v string) string {
	n := utf8.RuneCountInString(v)
	if n == 0 {
		return ""
	}
	r := []rune(v)
	keep := min(3, n)
	if n <= 3 {
		keep = 1
	}
	return string(r[:keep]) + "…（" + itoa(int64(n)) + " 字）"
}

// jwtClaims：形如 xxx.yyy.zzz 的值，解开中间那段 JSON，字段值打码。
func jwtClaims(v string) []diagPair {
	parts := strings.Split(v, ".")
	if len(parts) != 3 || len(parts[1]) < 4 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return nil
	}
	var out []diagPair
	for k, val := range claims {
		s, _ := json.Marshal(val)
		out = append(out, diagPair{Name: k, Value: maskValue(strings.Trim(string(s), `"`))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func diagSnapshot(r *http.Request) diagRequest {
	d := diagRequest{Time: time.Now().Unix(), Method: r.Method, Path: r.URL.Path, Remote: maskValue(r.RemoteAddr), Headers: []diagPair{}, Cookies: []diagPair{}}
	for k, vs := range r.Header {
		if k == "Cookie" {
			continue
		}
		v := strings.Join(vs, ", ")
		p := diagPair{Name: k, Value: maskValue(v)}
		if diagPlain[k] {
			p.Value = v
		}
		p.JWT = jwtClaims(strings.TrimPrefix(v, "Bearer "))
		d.Headers = append(d.Headers, p)
	}
	sort.Slice(d.Headers, func(i, j int) bool { return d.Headers[i].Name < d.Headers[j].Name })
	for _, c := range r.Cookies() {
		d.Cookies = append(d.Cookies, diagPair{Name: c.Name, Value: maskValue(c.Value), JWT: jwtClaims(c.Value)})
	}
	for k, vs := range r.URL.Query() {
		d.Query = append(d.Query, diagPair{Name: k, Value: maskValue(strings.Join(vs, ", "))})
	}
	return d
}

// diagRecord：记下打开主页的请求（在 routes 里对 / 调用）。
func diagRecord(r *http.Request) {
	d := diagSnapshot(r)
	diagState.Lock()
	diagState.recent = append([]diagRequest{d}, diagState.recent...)
	if len(diagState.recent) > diagKeep {
		diagState.recent = diagState.recent[:diagKeep]
	}
	diagState.Unlock()
}

// handleDiag：GET /api/diag 当前这次请求 + 最近打开主页的记录；
// POST /api/diag {href, referrer, inFrame, ancestor} 诊断页回报浏览器里看到的，记在最近记录最前面。
func handleDiag(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var body struct {
			Href     string `json:"href"`
			Referrer string `json:"referrer"`
			InFrame  bool   `json:"inFrame"`
			Ancestor string `json:"ancestor"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		d := diagSnapshot(r)
		where := "单独打开"
		if body.InFrame {
			where = "嵌在其他页面里（飞牛桌面）"
		}
		d.Client = &diagPair{Name: where, Value: "地址 " + maskValue(body.Href) + "；来源 " + maskValue(body.Referrer) + "；外层 " + body.Ancestor}
		diagState.Lock()
		diagState.recent = append([]diagRequest{d}, diagState.recent...)
		if len(diagState.recent) > diagKeep {
			diagState.recent = diagState.recent[:diagKeep]
		}
		diagState.Unlock()
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	diagState.Lock()
	recent := append([]diagRequest{}, diagState.recent...)
	diagState.Unlock()
	writeJSON(w, 200, map[string]any{"current": diagSnapshot(r), "recent": recent})
}

const diagPage = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>诊断信息 · VRC 素材库</title>
<style>
:root { color-scheme: light dark; --bg: #f6f7f9; --ink: #1d232a; --muted: #5d6874; --line: #dde2e8; --card: #fff; --accent: #2f7de1; }
@media (prefers-color-scheme: dark) { :root { --bg: #111418; --ink: #e8ecf0; --muted: #9aa5b1; --line: #2a3139; --card: #181d23; --accent: #5aa0ff; } }
body { margin: 0; padding: 16px; background: var(--bg); color: var(--ink); font: 14px/1.6 system-ui, -apple-system, "PingFang SC", "Microsoft YaHei", sans-serif; }
main { max-width: 900px; margin: 0 auto; }
h1 { font-size: 20px; margin: 4px 0 6px; }
h2 { font-size: 15px; margin: 22px 0 8px; }
p { color: var(--muted); margin: 6px 0; }
section { background: var(--card); border: 1px solid var(--line); border-radius: 10px; padding: 10px 14px; margin: 10px 0; overflow-x: auto; }
table { border-collapse: collapse; width: 100%; font-size: 13px; }
td { padding: 4px 8px 4px 0; vertical-align: top; border-top: 1px solid var(--line); overflow-wrap: anywhere; }
td:first-child { white-space: nowrap; font-family: ui-monospace, Consolas, monospace; color: var(--muted); width: 1%; }
.jwt td:first-child { padding-left: 16px; }
.meta { font-size: 12.5px; color: var(--muted); }
a { color: var(--accent); }
</style>
</head>
<body>
<main>
<h1>诊断信息</h1>
<p>这里列出飞牛转发给素材库的请求里带了哪些信息，用来判断能不能直接认出是哪个 NAS 账号。只读，不改任何东西；值一律打码，只留开头几个字和长度。请分别从飞牛桌面、外网地址、局域网直连各打开一次这个页面，下面「最近打开」会分别记下来（只存在内存里，重启应用就清空）。</p>
<p><a href="./">← 回到素材库</a></p>
<h2>这次请求</h2>
<div id="current">读取中…</div>
<h2>最近打开（素材库主页和这个诊断页）</h2>
<div id="recent"></div>
</main>
<script>
const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
const rows = (list) => (list || []).map((p) => '<tr><td>' + esc(p.name) + '</td><td>' + esc(p.value) + '</td></tr>'
  + (p.jwt || []).map((c) => '<tr class="jwt"><td>└ ' + esc(c.name) + '</td><td>' + esc(c.value) + '</td></tr>').join('')).join('');
const block = (d) => '<section><div class="meta">' + new Date(d.time * 1000).toLocaleString() + ' · ' + esc(d.method) + ' ' + esc(d.path) + ' · 来自 ' + esc(d.remote) + '</div>'
  + (d.client ? '<table><tr><td>浏览器里</td><td>' + esc(d.client.name) + '：' + esc(d.client.value) + '</td></tr></table>' : '')
  + '<table>' + rows(d.headers) + '</table>'
  + (d.cookies && d.cookies.length ? '<h2>Cookie</h2><table>' + rows(d.cookies) + '</table>' : '<p>没有 Cookie</p>')
  + (d.query && d.query.length ? '<h2>地址参数</h2><table>' + rows(d.query) + '</table>' : '')
  + '</section>';
async function load() {
  const data = await fetch('api/diag').then((r) => r.json());
  document.getElementById('current').innerHTML = block(data.current);
  document.getElementById('recent').innerHTML = data.recent.length ? data.recent.map(block).join('') : '<p>还没有记录</p>';
}
let inFrame = false;
try { inFrame = window.top !== window.self; } catch { inFrame = true; }
const ancestor = location.ancestorOrigins && location.ancestorOrigins.length ? Array.from(location.ancestorOrigins).join(' / ') : '';
fetch('api/diag', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' }, body: JSON.stringify({ href: location.href, referrer: document.referrer, inFrame, ancestor }) })
  .finally(load);
</script>
</body>
</html>`

func handleDiagPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(diagPage))
}
