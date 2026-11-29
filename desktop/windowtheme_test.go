package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWindowTheme(t *testing.T) {
	app := &desktopApp{}
	call := func(method, path, body string) (bool, int) {
		w := httptest.NewRecorder()
		handled := app.handleWindowTheme(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return handled, w.Code
	}
	if handled, code := call(http.MethodPost, "/api/mod/window-theme", `{"theme":"dark"}`); !handled || code != 200 {
		t.Fatalf("设置窗口主题：%v %d", handled, code)
	}
	for _, body := range []string{`{"theme":"light","material":"glass"}`, `{"theme":"dark","material":"glass"}`, `{"theme":"","material":""}`} {
		if handled, code := call(http.MethodPost, "/api/mod/window-theme", body); !handled || code != 200 {
			t.Fatalf("毛玻璃主题与恢复默认：%s %v %d", body, handled, code)
		}
	}
	if _, code := call(http.MethodPost, "/api/mod/window-theme", `{"theme":"light","material":"unknown"}`); code != 400 {
		t.Fatal("未知材质应拒绝")
	}
	if handled, code := call(http.MethodPost, "/api/mod/window-theme", `不是 JSON`); !handled || code != 400 {
		t.Fatalf("内容不对：%v %d", handled, code)
	}
	if handled, _ := call(http.MethodGet, "/projects", ""); handled {
		t.Fatal("打开桌面版自己的页面时只换主题，页面继续往下处理")
	}
	if handled, _ := call(http.MethodGet, "/flow", ""); handled {
		t.Fatal("改模步骤页不管窗口主题")
	}
}
