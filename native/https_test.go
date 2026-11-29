package main

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// 代理协议：v1、v2 都把对方地址换成访客的真实 IP，后面的数据原样读到；没有头的连接直接断开。
func TestProxyProtocolListener(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := newProxyListener(inner)
	defer ln.Close()

	v2 := func(ip net.IP, port uint16) []byte {
		var b bytes.Buffer
		b.Write(proxyV2Sig)
		b.Write([]byte{0x21, 0x11}) // v2 PROXY，TCP over IPv4
		body := make([]byte, 12)
		copy(body[0:4], ip.To4())
		copy(body[4:8], net.IPv4(127, 0, 0, 1).To4())
		binary.BigEndian.PutUint16(body[8:10], port)
		binary.BigEndian.PutUint16(body[10:12], 18892)
		binary.Write(&b, binary.BigEndian, uint16(len(body)))
		b.Write(body)
		return b.Bytes()
	}
	cases := []struct {
		head []byte
		want string
	}{
		{[]byte("PROXY TCP4 203.0.113.7 127.0.0.1 51000 18892\r\n"), "203.0.113.7"},
		{v2(net.IPv4(198, 51, 100, 9), 40000), "198.51.100.9"},
		{[]byte("PROXY TCP6 2001:db8::1 ::1 51000 18892\r\n"), "2001:db8::1"},
	}
	for _, c := range cases {
		conn, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		conn.Write(append(append([]byte(nil), c.head...), "hello"...))
		got, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		host, _, _ := net.SplitHostPort(got.RemoteAddr().String())
		buf := make([]byte, 5)
		io.ReadFull(got, buf)
		if host != c.want || string(buf) != "hello" {
			t.Fatalf("应换成 %s 并读到后面的数据：%s %q", c.want, host, buf)
		}
		got.Close()
		conn.Close()
	}
	// 没有代理协议头（例如有人绕过 frpc 直接连，或在数据前伪造）：不交给后面
	conn, _ := net.Dial("tcp", inner.Addr().String())
	conn.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n"))
	done := make(chan net.Conn, 1)
	go func() { c, _ := ln.Accept(); done <- c }()
	select {
	case c := <-done:
		t.Fatalf("没有代理协议头的连接不应交出去：%v", c.RemoteAddr())
	case <-time.After(300 * time.Millisecond):
	}
	buf := make([]byte, 1)
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("应断开没有代理协议头的连接")
	}
	conn.Close()
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// 打开 HTTPS：自己生成根证书和网站证书；信任根证书后能正常访问；改外网地址只换网站证书、根证书不变。
func TestHTTPSSelfSigned(t *testing.T) {
	dir := t.TempDir()
	m := newHTTPSManager(dir)
	m.conf = httpsConfig{Enabled: true, Port: freePort(t), Hosts: []string{"103.40.14.91"}}
	m.start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok:", r.TLS != nil) }))
	defer func() { m.conf.Enabled = false; m.start(nil) }()
	if st := m.state(); st["running"] != true || st["error"] != "" {
		t.Fatalf("应已开启：%v", st)
	}
	caPEM, err := os.ReadFile(m.path("ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	get := func(serverName string) (string, error) {
		client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: serverName}}}
		resp, err := client.Get(fmt.Sprintf("https://127.0.0.1:%d/", m.conf.Port))
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}
	if body, err := get("103.40.14.91"); err != nil || body != "ok:true" {
		t.Fatalf("信任根证书后应能用外网地址访问：%q %v", body, err)
	}
	if _, err := get("example.org"); err == nil {
		t.Fatal("证书里没有的地址应校验失败")
	}
	// 加一个域名：网站证书重签，根证书不变
	ca1 := m.state()["ca"].(*certInfo).Fingerprint
	m.mu.Lock()
	m.conf.Hosts = []string{"103.40.14.91", "vrc.example.org"}
	m.restartLocked()
	m.mu.Unlock()
	if m.state()["ca"].(*certInfo).Fingerprint != ca1 {
		t.Fatal("改地址不应换根证书（设备上不用重装）")
	}
	if body, err := get("vrc.example.org"); err != nil || body != "ok:true" {
		t.Fatalf("新加的域名应能访问：%q %v", body, err)
	}
	if info, err := os.Stat(m.path("site.key")); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Fatal("私钥应只有应用自己能读")
	}
}

// 接口：只有管理员；端口范围、地址格式检查；上传自己的证书、换回自签证书。
func TestHTTPSHandler(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	lib.https = newHTTPSManager(lib.dataDir)
	lib.https.start(lib.routes()) // main 里启动时传入；配置是关着的，这里只记下处理程序
	defer func() { lib.https.conf.Enabled = false; lib.https.start(nil) }()
	call := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		lib.handleHTTPS(w, httptest.NewRequest("POST", "/api/https", strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	if code, _ := call(`{"port":80}`); code != 400 {
		t.Fatal("小于 1024 的端口应拒绝")
	}
	if code, _ := call(`{"hosts":["bad host!"]}`); code != 400 {
		t.Fatal("乱填的地址应拒绝")
	}
	code, out := call(fmt.Sprintf(`{"enabled":true,"port":%d,"hosts":["https://103.40.14.91:18487/login"]}`, freePort(t)))
	if code != 200 || out["running"] != true {
		t.Fatalf("开启失败：%d %v", code, out)
	}
	if hosts := out["hosts"].([]any); len(hosts) != 1 || hosts[0] != "103.40.14.91" {
		t.Fatalf("地址应只留主机部分：%v", hosts)
	}
	// 上传自己的证书：拿另一套自签的当作「正式证书」
	other := newHTTPSManager(t.TempDir())
	ca, key, _ := other.loadOrCreateCA()
	leaf, _ := issueLeaf(ca, key, []string{"vrc.example.org"})
	writePEMFiles(other.path("x.crt"), other.path("x.key"), leaf)
	certPEM, _ := os.ReadFile(other.path("x.crt"))
	keyPEM, _ := os.ReadFile(other.path("x.key"))
	body, _ := json.Marshal(map[string]string{"cert": string(certPEM), "key": "garbage"})
	if code, _ := call(string(body)); code != 400 {
		t.Fatal("私钥不对应拒绝")
	}
	body, _ = json.Marshal(map[string]string{"cert": string(certPEM), "key": string(keyPEM)})
	code, out = call(string(body))
	if code != 200 || out["custom"] != true || out["cert"].(map[string]any)["names"].([]any)[0] != "vrc.example.org" {
		t.Fatalf("上传证书失败：%d %v", code, out)
	}
	code, out = call(`{"useSelfSigned":true}`)
	if code != 200 || out["custom"] != false {
		t.Fatalf("应能换回自签证书：%d %v", code, out)
	}
	if role := requiredRole("GET", "/api/https"); role != roleAdmin {
		t.Fatalf("只有管理员能看：%v", role)
	}
}

// 不再相信 X-Real-Ip：谁都能填，外网有人会用它绕开登录锁定。
func TestClientIPIgnoresHeaders(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.168.1.20:5000"
	r.Header.Set("X-Real-Ip", "1.2.3.4")
	r.Header.Set("X-Forwarded-For", "5.6.7.8")
	if ip := clientIP(r); ip != "192.168.1.20" {
		t.Fatalf("应只看连接本身的地址：%s", ip)
	}
}
