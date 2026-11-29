package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func (b *botTest) rpc(token, method, params string) (*httptest.ResponseRecorder, map[string]any) {
	b.t.Helper()
	return b.do("POST", mcpPath, token, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, method, params))
}

// callTool：调工具，返回文字内容和是否出错。
func (b *botTest) callTool(token, name, args string) (string, bool) {
	b.t.Helper()
	w, out := b.rpc(token, "tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args))
	result, ok := out["result"].(map[string]any)
	if w.Code != 200 || !ok {
		b.t.Fatalf("%s 调用失败：%d %s", name, w.Code, w.Body.String())
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	return text, result["isError"] == true
}

func TestMCPHandshake(t *testing.T) {
	b := newBotTest(t)
	tok := b.token("kid", "catalog:read")
	_, out := b.rpc(tok, "initialize", `{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}`)
	result := out["result"].(map[string]any)
	if result["protocolVersion"] != "2025-03-26" || result["capabilities"].(map[string]any)["tools"] == nil || result["serverInfo"].(map[string]any)["name"] != "vrc-library" {
		t.Fatalf("握手不对：%v", out)
	}
	if _, out := b.rpc(tok, "initialize", `{"protocolVersion":"1999-01-01"}`); out["result"].(map[string]any)["protocolVersion"] != mcpVersions[0] {
		t.Fatalf("不认识的版本要回最新的：%v", out)
	}
	w, _ := b.do("POST", mcpPath, tok, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if w.Code != 202 || w.Body.Len() != 0 {
		t.Fatalf("通知不用回内容：%d %s", w.Code, w.Body.String())
	}
	if _, out := b.rpc(tok, "ping", `{}`); out["result"] == nil {
		t.Fatalf("ping：%v", out)
	}
	if _, out := b.rpc(tok, "resources/list", `{}`); out["error"].(map[string]any)["code"] != float64(-32601) {
		t.Fatalf("没有的方法：%v", out)
	}
	if w, _ := b.do("POST", mcpPath, tok, `不是 JSON`); w.Code != 400 {
		t.Fatalf("坏 JSON：%d", w.Code)
	}
	if w, _ := b.do("GET", mcpPath, tok, ""); w.Code != 405 {
		t.Fatalf("不开 SSE，GET 要 405：%d", w.Code)
	}
	r := httptest.NewRequest("POST", mcpPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("MCP-Protocol-Version", "1999-01-01")
	w = httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("协议头版本不对要 400：%d", w.Code)
	}
}

// 没有凭据、Cookie、别的网页都进不来；工具按 Token 权限列出来，没有写操作
func TestMCPAccess(t *testing.T) {
	b := newBotTest(t)
	w, _ := b.rpc("", "tools/list", `{}`)
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("没有凭据要 401：%d %v", w.Code, w.Header())
	}
	if w, _ := b.rpc("bad-token", "tools/list", `{}`); w.Code != 401 {
		t.Fatalf("错的 Token：%d", w.Code)
	}
	tok := b.token("kid", "catalog:read")
	r := httptest.NewRequest("POST", mcpPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("别的网页要拒绝：%d", w.Code)
	}
	names := func(token string) string {
		_, out := b.rpc(token, "tools/list", `{}`)
		var list []string
		for _, tool := range out["result"].(map[string]any)["tools"].([]any) {
			item := tool.(map[string]any)
			if item["annotations"].(map[string]any)["readOnlyHint"] != true {
				t.Fatalf("工具都要标只读：%v", item)
			}
			list = append(list, item["name"].(string))
		}
		return strings.Join(list, ",")
	}
	if got := names(tok); got != "search_assets,get_asset,list_categories,list_avatars,list_shops" {
		t.Fatalf("工具列表：%s", got)
	}
	if got := names(b.token("kid", "stats:read")); got != "library_stats" {
		t.Fatalf("只有统计权限：%s", got)
	}
	if got := names(b.token("kid", "share:create", "spell:create")); got != "" {
		t.Fatalf("没有查询权限不该有工具：%s", got)
	}
	if _, out := b.rpc(tok, "tools/call", `{"name":"library_stats","arguments":{}}`); out["error"] == nil {
		t.Fatalf("没权限的工具调不了：%v", out)
	}
	if _, out := b.rpc(tok, "tools/call", `{"name":"delete_asset","arguments":{}}`); out["error"].(map[string]any)["code"] != float64(-32602) {
		t.Fatalf("没有这个工具：%v", out)
	}
}

func TestMCPTools(t *testing.T) {
	b := newBotTest(t)
	b.lib.boothCache["123456"] = &boothInfo{Status: "ok", Shop: "Fish Shop", Name: "Maya Dress"}
	findItem(t, b.lib, "Maya Dress").Booth = "123456"
	tok := b.token("kid", "catalog:read", "stats:read")
	text, failed := b.callTool(tok, "search_assets", `{"query":"maya","limit":5}`)
	var found struct {
		Items []botItemDTO
		Total int
	}
	if err := json.Unmarshal([]byte(text), &found); err != nil || failed || found.Total != 1 || found.Items[0].Title != "Maya Dress" {
		t.Fatalf("搜索：%v %s", err, text)
	}
	detail, failed := b.callTool(tok, "get_asset", fmt.Sprintf(`{"id":%q}`, found.Items[0].ID))
	if failed || !strings.Contains(detail, "Maya_Dress.zip") || !strings.Contains(detail, "booth.pm/ja/items/123456") {
		t.Fatalf("详情：%s", detail)
	}
	if strings.Contains(detail, b.root) || strings.Contains(text, b.root) {
		t.Fatalf("不能带 NAS 路径：%s", detail)
	}
	if got, _ := b.callTool(tok, "list_categories", `{}`); !strings.Contains(got, "Clothes") {
		t.Fatalf("分类：%s", got)
	}
	if got, _ := b.callTool(tok, "list_avatars", `{"query":"may"}`); !strings.Contains(got, "Maya") {
		t.Fatalf("模型：%s", got)
	}
	if got, _ := b.callTool(tok, "list_shops", `{}`); !strings.Contains(got, "Fish Shop") {
		t.Fatalf("店铺：%s", got)
	}
	if got, _ := b.callTool(tok, "library_stats", `{}`); !strings.Contains(got, "itemCount") {
		t.Fatalf("统计：%s", got)
	}
	if got, failed := b.callTool(tok, "search_assets", `{"limit":99}`); !failed || !strings.Contains(got, "参数无效") {
		t.Fatalf("超范围要报给 AI：%v %s", failed, got)
	}
	if got, failed := b.callTool(tok, "get_asset", `{"id":"nope"}`); !failed {
		t.Fatalf("找不到要报错：%s", got)
	}
	if _, out := b.rpc(tok, "tools/call", `{"name":"get_asset","arguments":{}}`); out["error"] == nil {
		t.Fatalf("缺必填参数：%v", out)
	}
	if _, out := b.rpc(tok, "tools/call", `{"name":"search_assets","arguments":{"evil":"x"}}`); out["error"] == nil {
		t.Fatalf("没有的参数：%v", out)
	}
}

// 可见范围和机器人接口一样：访客的屏蔽分类、成人内容默认不出现
func TestMCPVisibility(t *testing.T) {
	b := newBotTest(t)
	guest := b.token("peek", "catalog:read")
	for _, query := range []string{"Hidden", "Hot"} {
		text, _ := b.callTool(guest, "search_assets", fmt.Sprintf(`{"query":%q}`, query))
		if !strings.Contains(text, `"total":0`) {
			t.Fatalf("%s 不该搜到：%s", query, text)
		}
	}
	got, _ := b.callTool(guest, "list_categories", `{}`)
	if strings.Contains(got, "Secret") || strings.Contains(got, "Adult") {
		t.Fatalf("分类也不能露出来：%s", got)
	}
	if text, failed := b.callTool(guest, "get_asset", fmt.Sprintf(`{"id":%q}`, b.itemID("Hidden"))); !failed {
		t.Fatalf("按 id 也看不到：%s", text)
	}
}

// 桌面版的素材清单凭证：能查，范围和账号一样；失效、访客都不行
func TestMCPDesktopCredential(t *testing.T) {
	b := newBotTest(t)
	matchTokens.Lock()
	matchTokens.loaded = true
	saved := matchTokens.list
	add := func(token, user string) {
		matchTokens.list = append(matchTokens.list, &matchToken{Hash: sha256Hex(token), User: user, Pass: passPrint(b.lib.accounts.userByName(user)), Expires: time.Now().Add(time.Hour).Unix()})
	}
	matchTokens.list = nil
	add("vm_kid", "kid")
	add("vm_peek", "peek")
	matchTokens.Unlock()
	t.Cleanup(func() {
		matchTokens.Lock()
		matchTokens.list = saved
		matchTokens.Unlock()
	})
	if text, failed := b.callTool("vm_kid", "search_assets", `{"query":"maya"}`); failed || !strings.Contains(text, "Maya Dress") {
		t.Fatalf("凭证要能查：%s", text)
	}
	if text, _ := b.callTool("vm_kid", "search_assets", `{"query":"Hot"}`); !strings.Contains(text, `"total":0`) {
		t.Fatalf("成人内容不出现：%s", text)
	}
	if _, out := b.rpc("vm_kid", "tools/list", `{}`); len(out["result"].(map[string]any)["tools"].([]any)) != 6 {
		t.Fatalf("工具：%v", out)
	}
	if w, _ := b.rpc("vm_nope", "tools/list", `{}`); w.Code != 401 {
		t.Fatalf("错的凭证：%d", w.Code)
	}
	if w, _ := b.rpc("vm_peek", "tools/list", `{}`); w.Code != 401 {
		t.Fatalf("访客账号的凭证不行：%d", w.Code)
	}
	// 凭证还是开不了别的：下载接口不认它
	if w, _ := b.do("GET", "/api/coopanion/v1/info", "vm_kid", ""); w.Code != 401 {
		t.Fatalf("机器人接口不认这个凭证：%d", w.Code)
	}
}
