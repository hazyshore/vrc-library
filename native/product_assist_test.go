package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProductAssistFourStores(t *testing.T) {
	lib, item := sourceFixture(t)
	a := &account{Name: "test", Role: roleAdmin}
	old := readSourceMeta
	defer func() { readSourceMeta = old }()
	readSourceMeta = func(context.Context, string) (sourceCandidate, string) {
		return sourceCandidate{}, "商店返回 HTTP 403。"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, ctxKey{}, a)
	post := func(action string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/"+action, strings.NewReader(string(b))).WithContext(ctx)
		if action == "product-assist" {
			lib.handleProductAssist(w, r)
		} else {
			lib.handleSourceDirect(w, r)
		}
		return w
	}
	blocked := post("source-direct", map[string]string{"id": item.ID, "action": "link", "url": "https://maker.gumroad.com/l/old"})
	if blocked.Code != 200 || !strings.Contains(blocked.Body.String(), "HTTP 403") || !strings.Contains(blocked.Body.String(), "未检测到此账号") {
		t.Fatal(blocked.Body)
	}
	for _, ref := range []string{"https://payhip.com/b/Duonc", "https://novapies.com/b/63Hfh", "https://maker.gumroad.com/l/Test", "https://maker.itch.io/game", "https://jinxxy.com/Maker/Page"} {
		claimed := make(chan *httptest.ResponseRecorder, 1)
		go func() { claimed <- post("product-assist", map[string]string{"user": a.Name, "action": "claim"}) }()
		for {
			lib.assists.mu.Lock()
			ready := lib.assists.wake != nil
			lib.assists.mu.Unlock()
			if ready {
				break
			}
			if ctx.Err() != nil {
				t.Fatal("扩展没有开始等待")
			}
			time.Sleep(time.Millisecond)
		}
		linked := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			linked <- post("source-direct", map[string]string{"id": item.ID, "action": "link", "url": ref + "?utm_source=test"})
		}()
		w := <-claimed
		var task struct{ URL, Token string }
		if json.Unmarshal(w.Body.Bytes(), &task) != nil || task.URL != ref || task.Token == "" || strings.Contains(w.Body.String(), item.ID) {
			t.Fatal(w.Body)
		}
		if lib.assists.finish("other", task.Token, ref, assistResult{}) || lib.assists.finish(a.Name, task.Token, ref+"x", assistResult{}) {
			t.Fatal("其他账号或商品不能完成任务")
		}
		body := map[string]any{"user": a.Name, "action": "finish", "url": ref, "token": task.Token, "card": catalogCard{Name: "Page not found", Desc: "Not a product"}}
		if post("product-assist", body).Code != 400 {
			t.Fatal("不能把错误页面当成商品")
		}
		body["card"] = catalogCard{Name: "Example", Shop: "Test", Price: "USD 6", BodyHTML: "<h2>Intro</h2><script>BAD</script>"}
		if w = post("product-assist", body); w.Code != 200 {
			t.Fatal(w.Body)
		}
		w = <-linked
		var out struct{ Source sourceCandidate }
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Source.URL != ref || out.Source.Name != "Example" || out.Source.Details == nil || !out.Source.Details.ViaBrowser || out.Source.Details.Body == nil || strings.Contains(w.Body.String(), "BAD") {
			t.Fatal(w.Body)
		}
		if item.Source == nil || item.Source.URL != ref || item.Source.Details == nil || !item.Source.Details.ViaBrowser {
			t.Fatalf("补全后应成为唯一的当前商品：%+v", item.Source)
		}
		if post("product-assist", body).Code != 409 {
			t.Fatal("重复回填")
		}
	}
}

func TestProductAssistAccessAndCancellation(t *testing.T) {
	a := &account{Name: "user", Role: roleMember}
	q := productAssists{online: map[string]time.Time{a.Name: time.Now().Add(time.Minute)}}
	const ref = "https://payhip.com/b/abc"
	for _, tc := range []struct {
		user *account
		url  string
	}{
		{nil, ref}, {&account{Role: roleGuest, Name: "user"}, ref}, {&account{Role: roleMember, Name: "other"}, ref},
		{a, "https://payhip.com/u/b-account"}, {a, ref + "?key=private"}, {a, "https://gumroad.com/d/file"},
		{a, "https://example.org/b/abc"}, {a, "https://booth.pm/ja/items/123456"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, ok := q.request(ctx, tc.user, tc.url)
		if ok || ctx.Err() != nil {
			t.Fatal("非法任务不应进入队列", tc.url)
		}
		cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() { _, ok := q.request(ctx, a, ref); done <- ok }()
	timeout, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	token, url := q.claim(timeout, a)
	cancel()
	if url != ref || token == "" || <-done || q.finish(a.Name, token, ref, assistResult{}) || len(q.jobs) != 0 {
		t.Fatal("取消的任务不能继续回填")
	}
}
