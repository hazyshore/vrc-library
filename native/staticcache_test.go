package main

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestFnosLanguage(t *testing.T) {
	old := deployment
	t.Cleanup(func() { deployment = old })
	t.Setenv("TRIM_PKGVAR", "")
	for _, tc := range []struct{ build, language, want string }{
		{"fnos", "", "zh-CN"},
		{"fnos", "zh-Hans", "zh-CN"},
		{fnosTestDeployment, "ja_JP", "ja-JP"},
		{"fnos", "en-GB", "en-US"},
		{"fnos", "de-DE", "en-US"},
		{"docker", "ja-JP", ""},
	} {
		deployment = tc.build
		t.Setenv("TRIM_SYS_LANGUAGE", tc.language)
		if got := fnosLanguage(); got != tc.want {
			t.Errorf("%s %q: got %q, want %q", tc.build, tc.language, got, tc.want)
		}
	}
}

// 页面不缓存；页面里的样式、脚本带内容指纹，带对了指纹的可以长期缓存，不带或指纹过时的不缓存
func TestStaticAssetCaching(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	h := lib.routes()
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	w := get("/")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("主页面应不缓存：%d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	m := regexp.MustCompile(`href="styles\.css\?v=([0-9a-f]{12})"`).FindStringSubmatch(w.Body.String())
	if m == nil || !strings.Contains(w.Body.String(), `src="js/core.js?v=`+m[1]+`"`) || strings.Contains(w.Body.String(), `src="js/main.js"`) {
		t.Fatal("页面里的样式、脚本地址应都带上指纹")
	}
	if c := get("/styles.css?v=" + m[1]).Header().Get("Cache-Control"); !strings.Contains(c, "immutable") {
		t.Fatalf("带指纹的样式应长期缓存：%q", c)
	}
	for _, p := range []string{"/styles.css", "/js/core.js?v=000000000000"} {
		if r := get(p); r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s 不带指纹或指纹过时时不缓存：%d %q", p, r.Code, r.Header().Get("Cache-Control"))
		}
	}
}
