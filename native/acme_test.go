package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Cloudflare：按域名找区域（从长到短）、加 TXT、删记录；令牌不对时给出中文提示。
func TestCloudflareClient(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(403)
			fmt.Fprint(w, `{"success":false,"errors":[{"code":9109,"message":"Invalid access token"}]}`)
			return
		}
		switch {
		case r.URL.Path == "/zones" && r.URL.Query().Get("name") == "hazyshore.com":
			fmt.Fprint(w, `{"success":true,"result":[{"id":"zone1"}]}`)
		case r.URL.Path == "/zones":
			fmt.Fprint(w, `{"success":true,"result":[]}`)
		case r.Method == "POST" && r.URL.Path == "/zones/zone1/dns_records":
			body, _ := io.ReadAll(r.Body)
			var rec map[string]any
			json.Unmarshal(body, &rec)
			if rec["type"] != "TXT" || rec["name"] != "_acme-challenge.vrclab.hazyshore.com" || rec["content"] != "abc" {
				t.Errorf("TXT 记录内容不对：%s", body)
			}
			fmt.Fprint(w, `{"success":true,"result":{"id":"rec9"}}`)
		case r.Method == "DELETE" && r.URL.Path == "/zones/zone1/dns_records/rec9":
			fmt.Fprint(w, `{"success":true,"result":{"id":"rec9"}}`)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{"success":false,"errors":[{"message":"not found"}]}`)
		}
	}))
	defer srv.Close()
	saved := cfAPI
	cfAPI = srv.URL
	defer func() { cfAPI = saved }()

	ctx := context.Background()
	cf := &cloudflare{token: "good"}
	zone, err := cf.zoneFor(ctx, "vrclab.hazyshore.com")
	if err != nil || zone != "zone1" {
		t.Fatalf("应找到 hazyshore.com 的区域：%q %v", zone, err)
	}
	id, err := cf.addTXT(ctx, zone, "_acme-challenge.vrclab.hazyshore.com", "abc")
	if err != nil || id != "rec9" {
		t.Fatalf("加记录：%q %v", id, err)
	}
	if err := cf.deleteRecord(ctx, zone, id); err != nil {
		t.Fatal(err)
	}
	if _, err := cf.zoneFor(ctx, "other.example.org"); err == nil || !strings.Contains(err.Error(), "找不到") {
		t.Fatalf("不在账号里的域名应提示：%v", err)
	}
	if _, err := (&cloudflare{token: "bad"}).zoneFor(ctx, "vrclab.hazyshore.com"); err == nil || !strings.Contains(err.Error(), "令牌无效或权限不够") {
		t.Fatalf("令牌不对应提示：%v", err)
	}
}

// 申请成功：保存证书、切到自动申请的证书、HTTPS 端口用它；令牌不会返回给页面；换回自签证书。
func TestACMEFlowAndHandler(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.https = newHTTPSManager(lib.dataDir)
	lib.https.start(lib.routes())
	defer func() { lib.https.conf.Enabled = false; lib.https.start(nil) }()
	m := lib.https

	// 用另一套自签证书冒充 Let's Encrypt 签发的
	other := newHTTPSManager(t.TempDir())
	ca, key, _ := other.loadOrCreateCA()
	fake, _ := issueLeaf(ca, key, []string{"vrclab.hazyshore.com"})
	saved := acmeObtain
	var got httpsConfig
	acmeObtain = func(ctx context.Context, m *httpsManager, conf httpsConfig, step func(string)) (*tls.Certificate, error) {
		got = conf
		step("测试")
		return fake, nil
	}
	defer func() { acmeObtain = saved }()

	call := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		lib.handleHTTPS(w, httptest.NewRequest("POST", "/api/https", strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := call(`{"acmeStart":true}`); code != 400 {
		t.Fatal("没填域名和令牌时不能开始")
	}
	if code, _ := call(`{"acmeDomain":"*.hazyshore.com"}`); code != 400 {
		t.Fatal("不支持通配符域名")
	}
	if code, _ := call(`{"acmeEmail":"not-an-email"}`); code != 400 {
		t.Fatal("邮箱格式不对应拒绝")
	}
	port := freePort(t)
	code, out := call(fmt.Sprintf(`{"enabled":true,"port":%d,"acmeDomain":"VRCLab.hazyshore.com","acmeEmail":"me@example.org","cfToken":"secret-token","acmeStart":true}`, port))
	if code != 200 {
		t.Fatalf("开始申请失败：%d %v", code, out)
	}
	if strings.Contains(fmt.Sprint(out), "secret-token") || out["hasToken"] != true {
		t.Fatalf("令牌不应返回给页面，只说有没有：%v", out)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !m.state()["acme"].(bool) {
		time.Sleep(20 * time.Millisecond)
	}
	st := m.state()
	if st["acme"] != true || got.ACMEDomain != "vrclab.hazyshore.com" || got.CFToken != "secret-token" {
		t.Fatalf("申请成功后应切到自动申请的证书：%v %+v", st, got)
	}
	if hosts := st["hosts"].([]string); !containsString(hosts, "vrclab.hazyshore.com") {
		t.Fatalf("域名应加进外网地址：%v", hosts)
	}
	if names := st["cert"].(*certInfo).Names; len(names) != 1 || names[0] != "vrclab.hazyshore.com" {
		t.Fatalf("HTTPS 端口应换成申请到的证书：%v", names)
	}
	// 重新读配置（模拟重启）：照样用自动申请的证书
	again := newHTTPSManager(lib.dataDir)
	again.mu.Lock()
	err := again.ensureCertLocked()
	again.mu.Unlock()
	if err != nil || again.info.Names[0] != "vrclab.hazyshore.com" || again.conf.CFToken != "secret-token" {
		t.Fatalf("重启后应照样用自动申请的证书：%v", err)
	}
	// 清除令牌、换回自签证书
	code, out = call(`{"cfToken":"-","useSelfSigned":true}`)
	if code != 200 || out["hasToken"] != false || out["acme"] != false {
		t.Fatalf("清除令牌、换回自签：%d %v", code, out)
	}
}
