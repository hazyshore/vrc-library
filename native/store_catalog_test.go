package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestCatalogValidationAndPermissions(t *testing.T) {
	lib := extensionFixture(t)
	for _, u := range []string{roleMember, roleGuest} {
		w := extensionCall(t, lib, u, "/api/store-catalog?platform=ripper&q=Hair")
		if w.Code != 403 {
			t.Fatal(u, w.Code, w.Body.String())
		}
	}
	for _, q := range []string{"platform=else", "platform=booth&page=0", "platform=xianyu&page=2", "platform=booth&url=https://127.0.0.1/items/12345", "platform=ripper&url=https://forum.ripper.store.evil/topic/123/x", "platform=xianyu&url=https://www.goofish.com/item?id=x"} {
		if w := extensionCall(t, lib, "boss", "/api/store-catalog?"+q); w.Code != 400 {
			t.Fatal(q, w.Code)
		}
	}
	for _, raw := range []string{"http://booth.pximg.net/x", "https://booth.pximg.net.evil/x", "https://u:p@img.alicdn.com/x", "https://127.0.0.1/x", "data:text/html,xx"} {
		if catalogImage(raw) != "" {
			t.Fatal(raw)
		}
	}
	if catalogURL("xianyu", "https://www.goofish.com/item?id=123&token=private") != "https://www.goofish.com/item?id=123" {
		t.Fatal("必须移除查询中的跟踪/私有字段")
	}
	if catalogURL("ripper", "https://forum.ripper.store/topic/123/hair?token=private") != "https://forum.ripper.store/topic/123/hair" {
		t.Fatal("帖子链接应移除查询参数")
	}
}

func TestCatalogBoothPublicCacheAndLocalLookup(t *testing.T) {
	lib := extensionFixture(t)
	lib.mu.Lock()
	lib.index.Items[0].Booth = "1234567"
	lib.mu.Unlock()
	old := boothClient
	defer func() { boothClient = old }()
	calls := 0
	boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "adult=t" {
			t.Error("不能转发素材库登录凭据")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`<li class="item-card" data-product-id="1234567" data-product-price="100"><a class="item-card__title-anchor">Cute Dress</a><span class="item-card__shop-name">Shop</span><img data-original="https://booth.pximg.net/test.jpg"></li><a rel="next">next</a>`))}, nil
	})}
	catalogPublicCache.Lock()
	clear(catalogPublicCache.rows)
	catalogPublicCache.Unlock()
	for _, user := range []string{"boss", roleMember} {
		w := extensionCall(t, lib, user, "/api/store-catalog?platform=booth&q=NativeFixture")
		var out catalogResult
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Cards) != 1 || !out.More || out.Cards[0].Library == nil || out.Cards[0].Library.Status != "confirmed_match" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatal("公共商品搜索应复用缓存", calls)
	}
	lib.mu.Lock()
	lib.index.Items[0].Booth = ""
	lib.mu.Unlock()
	w := extensionCall(t, lib, "boss", "/api/store-catalog?platform=booth&q=NativeFixture")
	if strings.Contains(w.Body.String(), `"status":"confirmed_match"`) {
		t.Fatal("库内对应不能跟随商品页缓存", w.Body.String())
	}
	catalogPublicCache.Lock()
	clear(catalogPublicCache.rows)
	catalogPublicCache.Unlock()
}

func TestCatalogChromeFixedDOMReadAndCleanup(t *testing.T) {
	var server *httptest.Server
	closed := make(chan bool, 4)
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("不能向 Chrome 发送素材库凭据")
		}
		if r.URL.Path == "/json/version" {
			writeJSON(w, 200, map[string]string{"webSocketDebuggerUrl": strings.Replace(server.URL, "http:", "ws:", 1) + "/devtools/browser/test"})
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var input struct {
				ID        int
				Method    string
				Params    map[string]any
				SessionID string
			}
			json.Unmarshal(data, &input)
			var result any = map[string]any{}
			switch input.Method {
			case "Target.createTarget":
				if input.Params["background"] != true || input.Params["url"] != "about:blank" {
					t.Error("应该只创建后台空白标签")
				}
				result = map[string]string{"targetId": "owned-reader"}
			case "Target.attachToTarget":
				if input.Params["targetId"] != "owned-reader" {
					t.Error("不能读取别的标签")
				}
				result = map[string]string{"sessionId": "session"}
			case "Page.navigate":
				if input.SessionID != "session" {
					t.Error("缺少会话")
				}
			case "Runtime.evaluate":
				expr, _ := input.Params["expression"].(string)
				if !strings.Contains(expr, catalogExtractor) || input.Params["returnByValue"] != true {
					t.Error("只能执行固定 DOM 读取脚本")
				}
				result = map[string]any{"result": map[string]any{"value": catalogResult{Status: "login_required", Notice: "请登录", Cards: []catalogCard{}}}}
			case "Target.closeTarget":
				if input.Params["targetId"] != "owned-reader" {
					t.Error("不能关闭其他标签")
				}
				closed <- true
			default:
				t.Error("不应访问任意 CDP 命令", input.Method)
			}
			reply, _ := json.Marshal(map[string]any{"id": input.ID, "result": result})
			if conn.Write(r.Context(), websocket.MessageText, reply) != nil {
				return
			}
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := storeBrowserSettings{Mode: "fnos", CDPURL: server.URL, ViewURL: "https://nas.example/app/fygo-browser/browser.html"}
	result, err := catalogChrome(ctx, c, "ripper", catalogSearchURL("ripper", "Hair", 1), false, 1)
	if err != nil || result.Status != "login_required" || result.URL == "" || result.Page != 1 {
		t.Fatal(result, err)
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("临时标签未关闭")
	}
}
