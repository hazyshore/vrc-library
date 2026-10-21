package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func extensionPost(t *testing.T, lib *library, user, endpoint, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", endpoint, strings.NewReader(body))
	r.Header.Set(csrfHeader, "1")
	r.Header.Set("User-Agent", "Mozilla/5.0 Chrome/140.0 Safari/537.36")
	token, _, err := lib.accounts.login(user, user+"-password", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, r)
	return w
}

// 每个测试结束后把全局的扩展设置和使用记录恢复原样
func resetExtensionSettings(t *testing.T) {
	t.Helper()
	extensionSettings.set(extensionConfig{})
	extensionUsage = &extensionUsageLog{users: map[string]*extensionUser{}}
	t.Cleanup(func() {
		extensionSettings.set(extensionConfig{})
		extensionUsage = &extensionUsageLog{users: map[string]*extensionUser{}}
	})
}

// 已确认是另一个商品的素材：名字再像也不算「疑似已有」，只在 otherProducts 里计数
func TestExtensionSkipsItemsBoundElsewhere(t *testing.T) {
	resetExtensionSettings(t)
	lib := extensionFixture(t)
	findItem(t, lib, "Cute_Dress_Maya_v1.0").Booth = "1111111"
	out := extensionGet(t, lib, roleMember, url.Values{"url": {"https://booth.pm/ja/items/2222222"}, "name": {"Cute Dress"}})
	if out.Status != "name_match" || out.Total != 1 || out.OtherProducts != 1 || out.Matches[0].Name != "Cute Dress Shinano Ver2.0" {
		t.Fatalf("已绑定别的商品的不应列为疑似：%+v", out)
	}
	// 只按名称查（没有商品链接）时无从判断「别的商品」，照常列出
	if out := extensionGet(t, lib, roleMember, url.Values{"name": {"Cute Dress"}}); out.Total != 2 || out.OtherProducts != 0 {
		t.Fatalf("没有商品链接时照常按名称列出：%+v", out)
	}
}

func TestExtensionBatchLookup(t *testing.T) {
	resetExtensionSettings(t)
	lib := extensionFixture(t)
	findItem(t, lib, "Hair").Booth = "1234567"
	w := extensionPost(t, lib, roleGuest, "/api/extension/lookup-batch",
		`{"queries":[{"url":"https://booth.pm/en/items/1234567"},{"name":"Cute Dress"},{"url":"http://bad"},{"name":"Secret Dress"}],"limit":1}`)
	if w.Code != 200 {
		t.Fatalf("访客可以批量查询：%d %s", w.Code, w.Body.String())
	}
	var out struct {
		Results []struct {
			Status  string           `json:"status"`
			Total   int              `json:"total"`
			Matches []extensionMatch `json:"matches"`
			Error   string           `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || len(out.Results) != 4 {
		t.Fatalf("结果数应和查询数一样：%s", w.Body.String())
	}
	r := out.Results
	if r[0].Status != "confirmed_match" || r[1].Status != "name_match" || r[1].Total != 2 || len(r[1].Matches) != 1 {
		t.Fatalf("批量结果不对（limit 只限每个查询返回几条，不改总数）：%+v", r)
	}
	if r[2].Error == "" || r[2].Status != "" {
		t.Fatalf("单个查询不对只在自己的结果里报错：%+v", r[2])
	}
	if r[3].Status != "no_visible_match" {
		t.Fatalf("访客的隐藏分类在批量里也要过滤：%+v", r[3])
	}
	for _, bad := range []string{`{"queries":[]}`, `{"queries":[{"name":"x"}],"limit":21}`, `not json`,
		`{"queries":[` + strings.Repeat(`{"name":"Hair"},`, extensionMaxBatch) + `{"name":"Hair"}]}`} {
		if w := extensionPost(t, lib, roleMember, "/api/extension/lookup-batch", bad); w.Code != 400 {
			t.Fatalf("应拒绝：%s → %d", bad, w.Code)
		}
	}
	if w := extensionCall(t, lib, roleMember, "/api/extension/lookup-batch"); w.Code != 405 || w.Header().Get("Allow") != "POST" {
		t.Fatalf("批量只收 POST：%d", w.Code)
	}
	if u := extensionUsage.list(); len(u) == 0 || u[0].Queries == 0 {
		t.Fatalf("应记下使用情况：%+v", u)
	}
}

func TestExtensionSettings(t *testing.T) {
	resetExtensionSettings(t)
	lib := extensionFixture(t)
	// 只有管理员能看、能改
	if w := extensionCall(t, lib, roleMember, "/api/extension-settings"); w.Code != 403 {
		t.Fatalf("成员不能看扩展设置：%d", w.Code)
	}
	save := func(body string) {
		t.Helper()
		if w := extensionPost(t, lib, "boss", "/api/extension-settings", body); w.Code != 200 {
			t.Fatalf("保存 %s：%d %s", body, w.Code, w.Body.String())
		}
	}
	if w := extensionPost(t, lib, "boss", "/api/extension-settings", `{"nameMatch":"loose"}`); w.Code != 400 {
		t.Fatal("名称匹配只认三种")
	}

	// 名称匹配：严格时拼错的不算；关掉后完全不按名称找
	if out := extensionGet(t, lib, roleMember, url.Values{"name": {"Cute Dres Shinano Ver"}}); out.Total == 0 {
		t.Fatal("测试前提：正常灵敏度能容忍少量拼写差异")
	}
	save(`{"nameMatch":"strict"}`)
	if out := extensionGet(t, lib, roleMember, url.Values{"name": {"Cute Dres Shinano Ver"}}); out.Total != 0 {
		t.Fatalf("严格模式不容忍拼写差异：%+v", out)
	}
	if out := extensionGet(t, lib, roleMember, url.Values{"name": {"Cute Dress"}}); out.Total != 2 {
		t.Fatalf("严格模式仍认整段包含：%+v", out)
	}
	save(`{"nameMatch":"off"}`)
	if out := extensionGet(t, lib, roleMember, url.Values{"name": {"Cute Dress"}}); out.Status != "no_visible_match" {
		t.Fatalf("关掉名称匹配后不按名称找：%+v", out)
	}

	// 不给访客用
	save(`{"noGuests":true}`)
	if w := extensionCall(t, lib, roleGuest, "/api/extension/lookup?name=Hair"); w.Code != 403 || !strings.Contains(w.Body.String(), `"disabled":true`) {
		t.Fatalf("访客应被拒：%d %s", w.Code, w.Body.String())
	}
	if w := extensionCall(t, lib, roleMember, "/api/extension/lookup?name=Hair"); w.Code != 200 {
		t.Fatal("成员不受影响")
	}

	// 整体关掉：查询和连接检查都拒绝，并说明是被关掉的（扩展可以和「没登录」「出错」分开显示）
	save(`{"disabled":true}`)
	for _, p := range []string{"/api/extension/info", "/api/extension/lookup?name=Hair"} {
		if w := extensionCall(t, lib, roleMember, p); w.Code != 403 || !strings.Contains(w.Body.String(), `"disabled":true`) {
			t.Fatalf("关掉后应拒绝 %s：%d %s", p, w.Code, w.Body.String())
		}
	}

	// 设置页能看到配置、接入信息和最近使用
	save(`{}`)
	extensionCall(t, lib, roleMember, "/api/extension/lookup?name=Hair")
	w := extensionCall(t, lib, "boss", "/api/extension-settings")
	var got struct {
		Disabled  bool            `json:"disabled"`
		NameMatch string          `json:"nameMatch"`
		Protocol  int             `json:"protocolVersion"`
		Usage     []extensionUser `json:"usage"`
	}
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Disabled || got.NameMatch != "normal" || got.Protocol != extensionProtocol {
		t.Fatalf("设置内容不对：%s", w.Body.String())
	}
	found := false
	for _, u := range got.Usage {
		found = found || u.Name == roleMember && u.Queries > 0 && u.Today > 0
	}
	if !found {
		t.Fatalf("最近使用应列出成员：%+v", got.Usage)
	}
}
