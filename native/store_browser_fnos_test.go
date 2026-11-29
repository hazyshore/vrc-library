package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestFnosBrowserBoundaries(t *testing.T) {
	for _, s := range []string{"https://127.0.0.1:16002", "http://localhost:16002", "http://192.168.1.2:16002", "http://127.0.0.1:16002/other", "http://u:p@127.0.0.1:16002", "http://127.0.0.1:16002?token=secret"} {
		if validFnosCDP(s) {
			t.Fatal("不能使用非回环或带凭据地址", s)
		}
	}
	if !validFnosCDP("http://127.0.0.1:16002") {
		t.Fatal("应允许 NAS 本机接口")
	}
	for _, s := range []string{"https://booth.pm.evil.test/", "https://booth.pm@127.0.0.1/", "http://booth.pm/", "https://127.0.0.1/", "file:///etc/passwd", "https://booth.pm:8443/",
		"https://forum.ripper.store/search?term=1234567", "https://www.goofish.com/search?q=Hair", "https://login.taobao.com/"} { // RipperStore、闲鱼 0.94.0 起不再放行
		if validFnosPage(s) {
			t.Fatal("拒绝任意代理地址", s)
		}
	}
	for _, s := range []string{"https://booth.pm/ja/items/1234567", "https://booth.pm/ja/search/Hair", "https://accounts.pixiv.net/login"} {
		if !validFnosPage(s) {
			t.Fatal("应允许商店搜索", s)
		}
	}
	if !validFnosView("https://nas.example/app/fygo-browser/browser.html") || validFnosView("https://nas.example/app/fygo-browser/browser.html?key=secret") || validFnosView("https://nas.example/elsewhere") {
		t.Fatal("完整界面必须是固定应用路径，不能放凭据")
	}
}

func TestFnosBrowserRealCDPWireAndAdminIsolation(t *testing.T) {
	lib := extensionFixture(t)
	var mu sync.Mutex
	var calls []map[string]any
	owned, currentURL := "", ""
	var worker *httptest.Server
	worker = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("不能把素材库凭据发给 CDP")
		}
		if r.URL.Path == "/json/version" {
			writeJSON(w, 200, map[string]string{"webSocketDebuggerUrl": strings.Replace(worker.URL, "http:", "ws:", 1) + "/devtools/browser/local-test"})
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var input map[string]any
			if json.Unmarshal(data, &input) != nil {
				return
			}
			mu.Lock()
			calls = append(calls, input)
			method, _ := input["method"].(string)
			params, _ := input["params"].(map[string]any)
			var result any = map[string]any{}
			switch method {
			case "Target.getTargets":
				rows := []map[string]string{{"targetId": "private-existing-tab", "type": "page", "url": "https://accounts.pixiv.net/private", "title": "private browser tab"}}
				if owned != "" {
					rows = append(rows, map[string]string{"targetId": owned, "type": "page", "url": currentURL, "title": "shop"})
				}
				result = map[string]any{"targetInfos": rows}
			case "Target.createTarget":
				owned = "library-owned-tab"
				currentURL, _ = params["url"].(string)
				result = map[string]string{"targetId": owned}
			case "Target.attachToTarget":
				if params["targetId"] != owned || params["flatten"] != true {
					t.Error("只能控制素材库自己打开的标签")
				}
				result = map[string]string{"sessionId": "library-session"}
			case "Page.navigate":
				if input["sessionId"] != "library-session" {
					t.Error("导航必须附着到本程序标签")
				}
				currentURL, _ = params["url"].(string)
			case "Target.activateTarget":
				if params["targetId"] != owned {
					t.Error("不能激活原有私人标签")
				}
			default:
				t.Error("不应暴露任意 CDP 方法", method)
			}
			mu.Unlock()
			// Unrelated CDP events must not be mistaken for the command result.
			event, _ := json.Marshal(map[string]any{"method": "Target.targetInfoChanged", "params": map[string]any{}})
			c.Write(ctx, websocket.MessageText, event)
			reply, _ := json.Marshal(map[string]any{"id": input["id"], "result": result})
			if c.Write(ctx, websocket.MessageText, reply) != nil {
				return
			}
		}
	}))
	defer worker.Close()
	body := `{"mode":"fnos","cdpURL":"` + worker.URL + `","viewURL":"https://nas.example/app/fygo-browser/browser.html"}`
	w := extensionPost(t, lib, "boss", "/api/store-browser-config", body)
	if w.Code != 200 || lib.storeBrowserConfig().Mode != "fnos" {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, user := range []string{roleMember, roleGuest} {
		if w = extensionCall(t, lib, user, "/api/store-browser"); w.Code != 403 {
			t.Fatal("共享 Chrome 必须仅管理员可用", user, w.Code)
		}
		if w = extensionPost(t, lib, user, "/api/store-browser", `{"action":"navigate","url":"https://booth.pm/ja"}`); w.Code != 403 {
			t.Fatal("成员不能打开管理员浏览器", w.Code)
		}
	}
	for _, url := range []string{"https://booth.pm/ja/search/1234567", "https://booth.pm/ja/search/Hair"} {
		payload, _ := json.Marshal(map[string]string{"action": "navigate", "url": url, "tab": "private-existing-tab", "method": "Network.getAllCookies"})
		w = extensionPost(t, lib, "boss", "/api/store-browser", string(payload))
		if w.Code != 200 || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	mu.Lock()
	count := len(calls)
	mu.Unlock()
	for _, body := range []string{`{"action":"navigate","url":"http://127.0.0.1/"}`, `{"action":"Runtime.evaluate","expression":"secret"}`} {
		if w = extensionPost(t, lib, "boss", "/api/store-browser", body); w.Code != 400 {
			t.Fatal("不应开放任意调试接口", w.Code)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if count != len(calls) {
		t.Fatal("拒绝的命令不能触发 CDP")
	}
	if currentURL != "https://booth.pm/ja/search/Hair" || len(calls) < 6 {
		t.Fatal("没有完成创建与复用标签导航", currentURL, len(calls))
	}
}

func TestFnosBrowserRefusesDiscoveredExternalSocket(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"webSocketDebuggerUrl": "ws://192.168.1.2:16002/devtools/browser/test"})
	}))
	defer server.Close()
	_, err := fnosDebuggerURL(context.Background(), storeBrowserSettings{CDPURL: server.URL, ViewURL: "https://nas.example/app/fygo-browser/browser.html"})
	if err == nil {
		t.Fatal("发现结果不能把调试连接引向其他主机")
	}
}
