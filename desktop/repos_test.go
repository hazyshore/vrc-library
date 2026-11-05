package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 镜像目录：读镜像上的 repositories.json（只认镜像域名下的地址），读不到用内置的；已加的不列，加了原站的标出来
func TestMirrorCatalog(t *testing.T) {
	reset := func() { mirrorCache.Lock(); mirrorCache.list, mirrorCache.at = nil, time.Time{}; mirrorCache.Unlock() }
	old := mirrorCatalogURL
	defer func() { mirrorCatalogURL = old; reset() }()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"repositories":[
			{"name":"nadena","displayName":"Modular Avatar","provider":"bd_","upstream":"https://vpm.nadena.dev/vpm.json","mirror":"https://vpm.hazyshore.com/vpm/nadena/vpm.json","packages":[{},{},{}]},
			{"name":"narazaka","displayName":"Narazaka Tools","provider":"Narazaka","upstream":"https://vpm.narazaka.net/index.json","mirror":"https://vpm.hazyshore.com/vpm/narazaka/vpm.json","packages":83},
			{"name":"evil","displayName":"x","mirror":"https://evil.example/vpm.json"},
			{"name":"poiyomi","mirror":"https://vpm.hazyshore.com/vpm/poiyomi/vpm.json","packages":{"a":{},"b":{}}}]}`))
	}))
	mirrorCatalogURL = server.URL
	reset()
	got := mirrorChoices([]vpmRepo{{URL: "https://vpm.hazyshore.com/vpm/poiyomi/vpm.json/"}, {URL: "https://vpm.narazaka.net/index.json"}})
	if len(got) != 2 || got[0].Name != "nadena" || got[0].Packages != 3 || got[0].HaveUp || got[1].Name != "narazaka" || got[1].Packages != 83 || !got[1].HaveUp {
		t.Fatalf("已加的 poiyomi 不列、别的域名不认、加了原站的标出来：%+v", got)
	}
	server.Close()

	mirrorCatalogURL = "http://127.0.0.1:1/none"
	reset()
	if list := mirrorCatalog(); len(list) != 34 || list[0].Mirror != mirrorBase+"official/vpm.json" {
		t.Fatalf("读不到时用内置的 34 个：%d", len(list))
	}
	for _, core := range mirrorRepos {
		found := false
		for _, e := range mirrorBuiltin {
			found = found || e.Mirror == core
		}
		if !found {
			t.Fatal("内置目录要包含一键添加的那几个", core)
		}
	}
}
