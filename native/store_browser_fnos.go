package main

// The fnOS Chrome application owns its window, downloads and login profile.
// This adapter only opens/activates the library's own tabs through loopback CDP;
// it never exposes the debugging endpoint or existing browser tabs to members.
import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type storeBrowserSettings struct {
	sourceWorkerConfig
	Mode    string `json:"mode,omitempty"`
	CDPURL  string `json:"cdpURL,omitempty"`
	ViewURL string `json:"viewURL,omitempty"`
}

func validFnosCDP(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Port() == "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

func validFnosView(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Fragment != "" || u.RawQuery != "" || u.Path != "/app/fygo-browser/browser.html" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback())
}

func validFnosPage(raw string) bool {
	if raw == "about:blank" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, suffix := range []string{"booth.pm", "pixiv.net", "ripper.store", "goofish.com", "taobao.com", "alipay.com", "pay.jp", "stripe.com", "paypal.com", "google.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func fnosDebuggerURL(ctx context.Context, c storeBrowserSettings) (string, error) {
	if !validFnosCDP(c.CDPURL) || !validFnosView(c.ViewURL) {
		return "", errors.New("请填写 NAS 回环 CDP 地址和 Chrome 应用的 HTTPS 入口")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.CDPURL, "/")+"/json/version", nil)
	res, err := storeBrowserHTTP.Do(req)
	if err != nil {
		return "", errors.New("无法连接 NAS Chrome，请确认应用已启动及 CDP 端口")
	}
	defer res.Body.Close()
	var info struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&info) != nil {
		return "", errors.New("NAS Chrome 未返回兼容的 CDP 发现信息")
	}
	u, err := url.Parse(info.WebSocketDebuggerURL)
	base, _ := url.Parse(c.CDPURL)
	if err != nil || u.Scheme != "ws" || u.User != nil || u.Host != base.Host || !strings.HasPrefix(u.Path, "/devtools/browser/") || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("CDP WebSocket 必须与配置的回环地址使用同一端口")
	}
	return u.String(), nil
}

type fnosCDP struct {
	conn *websocket.Conn
	next int
}

func (c *fnosCDP) call(ctx context.Context, method string, params any, session string, out any) error {
	c.next++
	body := map[string]any{"id": c.next, "method": method, "params": params}
	if session != "" {
		body["sessionId"] = session
	}
	data, _ := json.Marshal(body)
	if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
		return err
	}
	for i := 0; i < 1000; i++ {
		_, data, err := c.conn.Read(ctx)
		if err != nil {
			return err
		}
		var reply struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(data, &reply) != nil {
			return errors.New("invalid CDP response")
		}
		if reply.ID != c.next {
			continue
		}
		if len(reply.Error) > 0 {
			return errors.New("CDP command rejected")
		}
		if out != nil {
			return json.Unmarshal(reply.Result, out)
		}
		return nil
	}
	return errors.New("too many CDP events")
}

type fnosBrowserSession struct {
	mu   sync.Mutex
	tabs map[string]bool
	last string
}

type fnosTarget struct {
	ID               string `json:"targetId"`
	Type, URL, Title string
}

var fnosSessions = struct {
	sync.Mutex
	rows map[string]*fnosBrowserSession
}{rows: map[string]*fnosBrowserSession{}}

func (lib *library) fnosBrowserCommand(ctx context.Context, c storeBrowserSettings, body map[string]any) (map[string]any, error) {
	action, _ := body["action"].(string)
	if action != "navigate" && action != "new" && action != "snapshot" {
		return nil, errors.New("请在 NAS Chrome 的完整界面操作前进、后退、登录和下载")
	}
	wanted, _ := body["url"].(string)
	if action != "snapshot" && !validFnosPage(wanted) {
		return nil, errors.New("仅支持 BOOTH、RipperStore、闲鱼及配套登录站点")
	}
	fnosSessions.Lock()
	key := lib.dataDir + "\x00" + c.CDPURL
	s := fnosSessions.rows[key]
	if s == nil {
		s = &fnosBrowserSession{tabs: map[string]bool{}}
		fnosSessions.rows[key] = s
	}
	fnosSessions.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	endpoint, err := fnosDebuggerURL(ctx, c)
	if err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: storeBrowserHTTP})
	if err != nil {
		return nil, errors.New("无法连接 NAS Chrome 的本机控制会话")
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)
	client := fnosCDP{conn: conn}
	var listing struct {
		Targets []fnosTarget `json:"targetInfos"`
	}
	if err = client.call(ctx, "Target.getTargets", map[string]any{}, "", &listing); err != nil {
		return nil, errors.New("读取 Chrome 标签失败，请稍后重试")
	}
	alive := map[string]bool{}
	for _, t := range listing.Targets {
		if t.Type == "page" && s.tabs[t.ID] {
			alive[t.ID] = true
		}
	}
	s.tabs = alive
	if !s.tabs[s.last] {
		s.last = ""
		for id := range s.tabs {
			s.last = id
			break
		}
	}
	if action != "snapshot" {
		if action == "new" || s.last == "" {
			if len(s.tabs) >= 8 {
				return nil, errors.New("素材库已打开八个 Chrome 标签，请先在 Chrome 中关闭不用的标签")
			}
			var created struct {
				ID string `json:"targetId"`
			}
			if err = client.call(ctx, "Target.createTarget", map[string]any{"url": wanted}, "", &created); err != nil || created.ID == "" {
				return nil, errors.New("Chrome 未能打开商品搜索页")
			}
			s.last = created.ID
			s.tabs[s.last] = true
		} else {
			var attached struct {
				ID string `json:"sessionId"`
			}
			if err = client.call(ctx, "Target.attachToTarget", map[string]any{"targetId": s.last, "flatten": true}, "", &attached); err != nil {
				return nil, errors.New("Chrome 标签已关闭，请重试")
			}
			var navigation struct {
				ErrorText string `json:"errorText"`
			}
			if err = client.call(ctx, "Page.navigate", map[string]any{"url": wanted}, attached.ID, &navigation); err != nil || navigation.ErrorText != "" {
				return nil, errors.New("Chrome 导航失败，请检查浏览器代理或在完整窗口查看")
			}
		}
		if err = client.call(ctx, "Target.activateTarget", map[string]any{"targetId": s.last}, "", nil); err != nil {
			return nil, errors.New("Chrome 页面已打开，激活标签失败，请在完整窗口选择")
		}
	} else {
		for _, t := range listing.Targets {
			if t.ID == s.last {
				wanted = t.URL
			}
		}
	}
	return map[string]any{"mode": "fnos", "viewURL": c.ViewURL, "url": wanted, "tab": s.last, "notice": "正在复用 NAS Chrome；登录、验证和下载在完整 Chrome 界面操作。"}, nil
}

func fnosBrowserContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 20*time.Second)
}
