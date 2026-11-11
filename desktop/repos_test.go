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
			{"name":"nadena","displayName":"Modular Avatar","provider":"bd_","upstream":"https://vpm.nadena.dev/vpm.json","mirror":"https://vpm.hazyshore.com/vpm/nadena/vpm.json","packages":[{"name":"nadena.dev.modular-avatar","displayName":"Modular Avatar"},{},{}]},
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
	if pkgs := got[0].PackageNotes; len(pkgs) != 1 || pkgs[0].Summary == "" || pkgs[0].DocumentationURL == "" || got[0].Summary == "" {
		t.Fatalf("镜像的软件包说明：%+v", got[0])
	}
	server.Close()

	mirrorCatalogURL = "http://127.0.0.1:1/none"
	reset()
	if list := mirrorCatalog(); len(list) != len(mirrorBuiltin) {
		t.Fatalf("读不到时使用内置目录：%d", len(list))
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

func TestBuiltinMirrorPackageNotes(t *testing.T) {
	for _, repo := range mirrorBuiltin {
		if repo.Summary == "" || repo.Packages == 0 || repo.Packages != len(repo.PackageNotes) {
			t.Errorf("镜像仓库说明不完整：%s", repo.Name)
		}
		for _, pkg := range repo.PackageNotes {
			if !packageName.MatchString(pkg.Name) || pkg.Summary == "" || packageWebURL(pkg.DocumentationURL) == "" {
				t.Errorf("镜像软件包说明不完整：%s/%s", repo.Name, pkg.Name)
			}
			info := (packageManifestInfo{}).presentation(pkg.Name)
			if info.Summary != pkg.Summary || info.DocumentationURL != pkg.DocumentationURL {
				t.Errorf("工程管理未使用镜像软件包说明：%s", pkg.Name)
			}
		}
	}
}
