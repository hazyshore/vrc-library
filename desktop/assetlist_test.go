package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 素材来源：只写看得到 links 的素材，优先用 BOOTH 名；旧版素材库和没有插件目录的工程不写。
func TestWriteSources(t *testing.T) {
	project := t.TempDir()
	out := map[string]any{
		"items": []any{map[string]any{"id": "a", "title": "dir", "boothName": "Dress", "booth": "123"}, map[string]any{"id": "b", "title": "Imported Only"}},
		"links": map[string]any{"a": []any{"g1", "g2"}},
	}
	writeSources(project, "http://nas/", out)
	if _, err := os.Stat(sourcesPath(project)); err == nil {
		t.Fatal("工程没有 Library/VrcLibrary 时不该写")
	}
	if err := os.MkdirAll(filepath.Dir(sourcesPath(project)), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSources(project, "http://nas/", map[string]any{"items": out["items"]})
	if _, err := os.Stat(sourcesPath(project)); err == nil {
		t.Fatal("旧版素材库没有 links 时不该写")
	}
	writeSources(project, "http://nas/", out)
	data, err := os.ReadFile(sourcesPath(project))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Server string
		Items  []sourceItem
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Server != "http://nas/" || len(got.Items) != 1 || got.Items[0].Title != "Dress" || len(got.Items[0].GUIDs) != 2 {
		t.Fatalf("内容不对：%s", data)
	}
}

// 工程素材清单：读 Assets、Packages 里的 .meta；不看 Library/PackageCache、我们自己的插件、隐藏文件夹；重复的 GUID 只算一次
func TestUsedGUIDs(t *testing.T) {
	dir := t.TempDir()
	meta := func(rel, guid string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(strings.TrimSuffix(p, ".meta"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("fileFormatVersion: 2\nguid: "+guid+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g := func(c string) string { return strings.Repeat(c, 32) }
	meta("Assets/A/x.prefab.meta", g("a"))
	meta("Assets/A/y.mat.meta", g("b"))
	meta("Assets/A/copy.mat.meta", g("b"))
	meta("Assets/compiled.VRCA.meta", g("f"))
	folder := filepath.Join(dir, "Assets", "A.meta")
	if err := os.WriteFile(folder, []byte("guid: "+g("e")), 0o644); err != nil {
		t.Fatal(err)
	}
	meta("Assets/.hidden/z.meta", g("c"))
	meta("Packages/com.foo.bar/package.json.meta", g("d"))
	meta("Packages/"+pluginName+"/package.json.meta", g("e"))
	meta("Library/PackageCache/com.vrchat.base/x.meta", g("f"))
	assets := usedGUIDs(dir)
	files := assets.files
	var guids []string
	for guid := range assets.paths {
		guids = append(guids, guid)
	}
	sort.Strings(guids)
	if strings.Join(guids, ",") != g("a")+","+g("b")+","+g("d") || files != 4 {
		t.Fatalf("GUID 不对：%v（%d 个文件）", guids, files)
	}
}

// 素材清单凭证：只收窗口里打开的素材库交来的、地址是它自己的；改模信息凭它去素材库比对，失效时提示重新领
func TestMatchTokenFlow(t *testing.T) {
	var gotIDs []string
	nas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer vm_good" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/lib/desktop-dl/thumb" {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("server thumbnail"))
			return
		}
		if r.URL.Path != "/lib/desktop-dl/match" {
			http.NotFound(w, r)
			return
		}
		var body struct{ GUIDs, IDs []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotIDs = body.IDs
		_, _ = w.Write([]byte(`{"items":[{"id":"x","title":"T","hits":` + strconv.Itoa(len(body.GUIDs)) + `}],"building":false}`))
	}))
	defer nas.Close()
	base := nas.URL + "/lib/"
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("连接服务器时不应查询本地素材库")
		http.NotFound(w, r)
	}))
	defer local.Close()
	// 自动打开已保存的服务器不会经过 POST /server，此时 current 还是空的。
	now := time.Now()
	a := &desktopApp{dataDir: t.TempDir(), cfg: config{
		Mode:   "server",
		Server: base,
		MatchTokens: map[string]*matchCred{
			local.URL + "/": {Token: "vm_local", Expires: now.Add(time.Hour).Unix(), Saved: now.Add(time.Minute).Unix()},
		},
	}}
	project := filepath.Join(t.TempDir(), "P")
	_ = os.MkdirAll(filepath.Join(project, "ProjectSettings"), 0o755)
	_ = os.WriteFile(filepath.Join(project, "ProjectSettings", "ProjectVersion.txt"), []byte("m_EditorVersion: 2022.3.22f1\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(project, "Assets"), 0o755)
	_ = os.WriteFile(filepath.Join(project, "Assets", "a.mat"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(project, "Assets", "a.mat.meta"), []byte("fileFormatVersion: 2\nguid: "+strings.Repeat("a", 32)+"\n"), 0o644)
	a.addHistory(project, importRecord{Item: "x", Server: base, Time: 1})
	a.addHistory(project, importRecord{Item: "other-server", Server: "http://elsewhere/", Time: 2})

	call := func(method, path, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if method == "POST" {
			r.Header.Set("X-VRC-Desktop", "1")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	assets := func() map[string]any {
		w := call("GET", "/api/modinfo/assets?path="+url.QueryEscape(project), "", "")
		var out map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("素材清单失败：%d %s", w.Code, w.Body.String())
		}
		return out
	}
	if out := assets(); out["needToken"] != true || out["server"] != base {
		t.Fatalf("服务器没有凭证时应提示去领取：%v", out)
	}
	a.cfg.MatchTokens[base] = &matchCred{Token: "vm_expired", Expires: now.Add(-time.Minute).Unix()}
	if out := assets(); out["needToken"] != true || out["server"] != base {
		t.Fatalf("服务器凭证过期时应提示去领取：%v", out)
	}
	save := func(origin, b, token string) int {
		return call("POST", "/api/mod/match-token", origin, `{"base":"`+b+`","token":"`+token+`","expires":`+strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+`}`).Code
	}
	if code := save("http://evil.example", base, "vm_good"); code != 403 {
		t.Fatalf("别的来源不收：%d", code)
	}
	if code := save(nas.URL, "http://evil.example/lib/", "vm_good"); code != 403 {
		t.Fatalf("地址不是请求来源的不收：%d", code)
	}
	if code := save(nas.URL, base, "not-a-token"); code != 400 {
		t.Fatalf("格式不对不收：%d", code)
	}
	if code := save(nas.URL, base, "vm_good"); code != 200 {
		t.Fatalf("应收下凭证：%d", code)
	}
	if w := call("GET", "/api/mod/match-token?base="+url.QueryEscape(base), nas.URL, ""); !strings.Contains(w.Body.String(), `"has":true`) {
		t.Fatalf("应说已经有凭证：%s", w.Body.String())
	}
	out := assets()
	items, _ := out["items"].([]any)
	if len(items) != 1 || out["server"] != base || out["files"] != float64(1) || strings.Join(gotIDs, ",") != "x" {
		t.Fatalf("比对结果不对：%v（导入记录只带这个素材库的：%v）", out, gotIDs)
	}
	if w := call("GET", "/api/modinfo/assets/thumb?id=x&n=cover.jpg", "", ""); w.Code != 200 || w.Body.String() != "server thumbnail" {
		t.Fatalf("封面应从同一个服务器读取：%d %s", w.Code, w.Body.String())
	}
	if w := call("GET", "/api/modinfo/assets?path="+url.QueryEscape(project), nas.URL, ""); w.Code != 403 {
		t.Fatalf("素材库页面不能直接读素材清单：%d", w.Code)
	}
	_ = save(nas.URL, base, "vm_revoked")
	if out := assets(); out["needToken"] != true || out["expired"] != true {
		t.Fatalf("凭证失效时应提示重新领：%v", out)
	}
}

// AI 改模回复里的 BOOTH 商品号：带凭证问素材库的 desktop-dl/booth；没有凭证、素材库太旧（404）时回空列表
func TestAIBoothItems(t *testing.T) {
	var got string
	nas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lib/desktop-dl/booth" || r.Header.Get("Authorization") != "Bearer vm_good" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got = string(body)
		w.Write([]byte(`{"items":[{"booth":"8131412","id":"a1","title":"Hazy Bloom","cover":"c.png"}]}`))
	}))
	defer nas.Close()
	base := nas.URL + "/lib/"
	a := &desktopApp{dataDir: t.TempDir(), cfg: config{Mode: "server", Server: base}, current: base}
	get := func() string {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", "/api/ai/booth-items?ids=8131412,6126189", nil))
		return w.Body.String()
	}
	if out := get(); !strings.Contains(out, `"items":[]`) {
		t.Fatalf("没有凭证时回空：%s", out)
	}
	a.cfg.MatchTokens = map[string]*matchCred{base: {Token: "vm_good", Expires: time.Now().Add(time.Hour).Unix()}}
	if out := get(); !strings.Contains(out, `"id":"a1"`) || !strings.Contains(out, `"server":"`+base+`"`) || got != `{"ids":["8131412","6126189"]}` {
		t.Fatalf("查商品号：%s（发出去 %s）", out, got)
	}
	a.cfg.MatchTokens[base].Token = "vm_old"
	if out := get(); !strings.Contains(out, `"items":[]`) {
		t.Fatalf("素材库不认（太旧 / 凭证失效）时回空：%s", out)
	}
}
