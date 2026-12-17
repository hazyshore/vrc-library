package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportCacheUsage(t *testing.T) {
	const origin = "https://library.example"
	app := &desktopApp{dataDir: t.TempDir(), current: origin + "/"}
	usage := func(wantFiles, wantBytes int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/mod/cache-usage", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		var sums map[string]int
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sums) != nil || sums["files"] != wantFiles || sums["bytes"] != wantBytes {
			t.Fatalf("unexpected import cache totals: %d %s", w.Code, w.Body.String())
		}
	}
	usage(0, 0)
	if err := os.MkdirAll(app.cacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"test.unitypackage", ".part-123"} {
		if err := os.WriteFile(filepath.Join(app.cacheDir(), name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	usage(2, 8)
}

func TestImportSDKReferencesAreAdvisory(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var table map[string]struct{ GUIDs []string }
	if err := json.Unmarshal(vpmGUIDTable, &table); err != nil {
		t.Fatal(err)
	}
	// A machine-local Worlds cache can map an external animation reference to Worlds.
	cache := filepath.Join(os.Getenv("LOCALAPPDATA"), "VRChatCreatorCompanion", "Repos", "com.vrchat.worlds")
	if err := os.MkdirAll(cache, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(cache, "vrc-get-com.vrchat.worlds-test.zip"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	meta, err := z.Create("Runtime/Example.cs.meta")
	if err != nil {
		t.Fatal(err)
	}
	const external = "704174e3f5fd50044a762a02753e8bee"
	if _, err := meta.Write([]byte("fileFormatVersion: 2\nguid: " + external + "\n")); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	scan := &packageScan{Refs: map[string][]string{external: {"Assets/Kikyo/Animation/Animator/Kikyo_Locomotion.controller"}}}
	for _, id := range []string{"com.vrchat.avatars", "com.vrchat.base"} {
		if len(table[id].GUIDs) == 0 {
			t.Fatalf("missing fixture package %s", id)
		}
		scan.Refs[table[id].GUIDs[0]] = []string{"Assets/Kikyo/Animation/Animator/Kikyo_Locomotion.controller"}
	}
	result := inspect(t.TempDir(), scan)
	if len(result.Missing) != 0 || len(result.SDKHints) != 3 {
		t.Fatalf("SDK references must stay out of installs: %+v", result)
	}
}

func TestConflictingPackageOwnersStayAmbiguous(t *testing.T) {
	owners := map[string]knownPackage{}
	for _, id := range []string{"com.vrchat.avatars", "com.vrchat.avatars"} {
		recordGUID(owners, gPrefab, knownPackage{ID: id})
	}
	if owners[gPrefab].ID != "com.vrchat.avatars" {
		t.Fatal("versions of the same package should still match")
	}
	for _, id := range []string{"com.vrchat.worlds", "com.vrchat.avatars"} {
		recordGUID(owners, gPrefab, knownPackage{ID: id})
	}
	if owners[gPrefab].ID != "" {
		t.Fatal("conflicting GUID should not pick either package")
	}
}

func TestFetchSelectedPackageBatch(t *testing.T) {
	dir := t.TempDir()
	material, model := filepath.Join(dir, "material.unitypackage"), filepath.Join(dir, "model.unitypackage")
	writePackage(t, material, map[string][2]string{gMat: {"Assets/Hair.mat", "%YAML 1.1\nMaterial:"}})
	writePackage(t, model, map[string][2]string{gPrefab: {"Assets/Eku.prefab", "%YAML 1.1\nGameObject:\n  m_Material: {guid: " + gMat + "}"}})
	requests := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/desktop-dl/file" || r.URL.Query().Get("n") != "Fullset.zip" || r.URL.Query().Get("entry") != "Hair.unitypackage" {
			http.Error(w, "wrong request", 400)
			return
		}
		name := r.URL.Query().Get("archive")
		requests <- name
		switch name {
		case "共享材质.zip":
			http.ServeFile(w, r, material)
		case "Eku.zip":
			http.ServeFile(w, r, model)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	app := &desktopApp{dataDir: dir}
	job := &modJob{Records: []importRecord{
		{Server: server.URL, Item: "hair", File: "Fullset.zip", Archives: []string{"共享材质.zip"}, Entry: "Hair.unitypackage"},
		{Server: server.URL, Item: "hair", File: "Fullset.zip", Archives: []string{"Eku.zip"}, Entry: "Hair.unitypackage"},
	}}
	app.fetchPackages(context.Background(), job, server.URL+"/", "test", make([]modPackage, 2))
	if job.Phase != "ready" || len(job.Files) != 2 || job.Files[0] == job.Files[1] || len(requests) != 2 {
		t.Fatalf("两次定向下载应缓存为不同的文件：%+v", job)
	}
	if first, second := <-requests, <-requests; first != "共享材质.zip" || second != "Eku.zip" {
		t.Fatal(first, second)
	}
	if len(job.Scan.Assets) != 2 || len(job.Scan.Refs) != 0 {
		t.Fatalf("材质包的 GUID 可满足模型包引用：%+v", job.Scan)
	}
}

const (
	gMat     = "11111111111111111111111111111111"
	gPrefab  = "22222222222222222222222222222222"
	gBase    = "33333333333333333333333333333333" // 素体的资源：工程里有
	gMissing = "44444444444444444444444444444444" // 谁也不认识
)

// writePackage：照 unitypackage 的格式（tar.gz，GUID/asset、asset.meta、pathname）写一个测试包。
func writePackage(t *testing.T, file string, assets map[string][2]string) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	add := func(name, body string) {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	for guid, a := range assets {
		add(guid+"/asset", a[1])
		add(guid+"/asset.meta", "fileFormatVersion: 2\nguid: "+guid+"\n")
		add(guid+"/pathname", a[0]+"\n00")
	}
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
}

// 读包：认出包外的引用；内置资源（0 开头）、包里自己的资源不算；二进制资源不读
func TestScanAndInspect(t *testing.T) {
	var lil string
	var table map[string]struct{ GUIDs []string }
	if err := json.Unmarshal(vpmGUIDTable, &table); err != nil || len(table["jp.lilxyzw.liltoon"].GUIDs) == 0 {
		t.Fatalf("内置的 GUID 表里应有 lilToon：%v", err)
	}
	lil = table["jp.lilxyzw.liltoon"].GUIDs[0]
	dir := t.TempDir()
	pkg := filepath.Join(dir, "outfit.unitypackage")
	writePackage(t, pkg, map[string][2]string{
		gMat:                               {"Assets/Outfit/Outfit.mat", "%YAML 1.1\nMaterial:\n  m_Shader: {fileID: 4800000, guid: " + lil + ", type: 3}\n  tex: {fileID: 2800000, guid: 0000000000000000f000000000000000, type: 0}\n"},
		gPrefab:                            {"Assets/Outfit/Outfit.prefab", "%YAML 1.1\n  m_Materials:\n  - {fileID: 2100000, guid: " + gMat + ", type: 2}\n  m_Avatar: {fileID: 9000000, guid: " + gBase + ", type: 3}\n  m_Script: {fileID: 11500000, guid: " + gMissing + ", type: 3}\n"},
		"55555555555555555555555555555555": {"Assets/Outfit/tex.png", "\x89PNG guid: " + gMissing},
	})
	scan, err := scanUnityPackage(pkg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Assets) != 3 || scan.Assets[gMat] != "Assets/Outfit/Outfit.mat" {
		t.Fatalf("资源路径不对：%v", scan.Assets)
	}
	if len(scan.Refs) != 3 || scan.Refs[gMat] != nil || scan.Refs["0000000000000000f000000000000000"] != nil {
		t.Fatalf("只该记包外、非内置的引用：%v", scan.Refs)
	}
	if got := scan.Refs[gMissing]; len(got) != 1 || got[0] != "Assets/Outfit/Outfit.prefab" {
		t.Fatalf("二进制资源里的文字不算引用：%v", got)
	}

	project := filepath.Join(dir, "Proj")
	_ = os.MkdirAll(filepath.Join(project, "Assets", "Base"), 0o755)
	_ = os.WriteFile(filepath.Join(project, "Assets", "Base", "Base.fbx.meta"), []byte("fileFormatVersion: 2\nguid: "+gBase+"\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(project, "Assets", "Outfit"), 0o755)
	_ = os.WriteFile(filepath.Join(project, "Assets", "Outfit", "Outfit.mat"), []byte("old"), 0o644)
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "no-vcc")) // 不扫真实的包缓存
	r := inspect(project, scan)
	if len(r.Missing) != 1 || r.Missing[0].ID != "jp.lilxyzw.liltoon" || r.Missing[0].Repo == "" || r.Missing[0].From[0] != "Assets/Outfit/Outfit.mat" {
		t.Fatalf("应认出缺 lilToon（带仓库地址）：%+v", r.Missing)
	}
	if r.Unknown != 1 || r.UnknownFrom[0] != "Assets/Outfit/Outfit.prefab" || r.Existing != 1 || r.Assets != 3 {
		t.Fatalf("工程里有的素体资源不算缺；认不出的单独数：%+v", r)
	}
	// 装上 lilToon 之后（Packages 下有它的 .meta）：不再缺，记在「用到」里
	_ = os.MkdirAll(filepath.Join(project, "Packages", "jp.lilxyzw.liltoon", "Shader"), 0o755)
	_ = os.WriteFile(filepath.Join(project, "Packages", "jp.lilxyzw.liltoon", "Shader", "lts.shader.meta"), []byte("fileFormatVersion: 2\nguid: "+lil+"\n"), 0o644)
	if r = inspect(project, scan); len(r.Missing) != 0 || len(r.Uses) != 1 {
		t.Fatalf("装上以后不该再缺：%+v", r)
	}

	// 不是 unitypackage
	bad := filepath.Join(dir, "bad.unitypackage")
	_ = os.WriteFile(bad, []byte("not gzip"), 0o644)
	if _, err := scanUnityPackage(bad, nil); err == nil || !strings.Contains(err.Error(), "gzip") {
		t.Fatalf("不是 gzip 时应报错：%v", err)
	}
}

// 只从窗口里打开的那个素材库下载（页面给的地址换了主机就不认）
func TestCheckBase(t *testing.T) {
	a := &desktopApp{cfg: config{Mode: "server", Server: "http://192.168.1.10:18891/"}}
	if got, err := a.checkBase("http://192.168.1.10:18891/vrc/?x=1#y"); err != nil || got != "http://192.168.1.10:18891/vrc/" {
		t.Fatalf("同一个素材库应认：%q %v", got, err)
	}
	for _, bad := range []string{"http://evil.example/", "https://192.168.1.10:18891/", "http://192.168.1.10:18892/", "file:///C:/", ""} {
		if _, err := a.checkBase(bad); err == nil {
			t.Fatalf("别的地址不该认：%s", bad)
		}
	}
	a.cfg.Mode = "local" // 换成本地素材库：服务器地址不再认
	if _, err := a.checkBase("http://192.168.1.10:18891/"); err == nil {
		t.Fatal("不在用的服务器地址不该认")
	}
}

// 导入记录：同一个包再导入只留最新的一条，按工程（不分大小写）分开
func TestImportHistory(t *testing.T) {
	a := &desktopApp{dataDir: t.TempDir()}
	a.addHistory(`C:\P\Avatar`, importRecord{Item: "1", File: "a.zip", Entry: "x.unitypackage", Time: 1})
	a.addHistory(`C:\P\Avatar`, importRecord{Item: "2", File: "b.unitypackage", Time: 2})
	a.addHistory(`c:\p\avatar`, importRecord{Item: "1", File: "a.zip", Entry: "x.unitypackage", Time: 3})
	a.addHistory(`C:\P\Other`, importRecord{Item: "9", File: "z.unitypackage", Time: 4})
	h := a.readHistory()[strings.ToLower(`C:\P\Avatar`)]
	if len(h) != 2 || h[0].Time != 3 || h[1].Item != "2" {
		t.Fatalf("导入记录不对：%+v", h)
	}
}
