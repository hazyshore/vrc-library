package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// 外网访问（HTTPS）：没有公网 IP、靠 FRP 之类的内网穿透访问时，给素材库另开一个 HTTPS 端口，
// 穿透用 TCP 隧道指向它。加解密只在 NAS 上做，穿透服务器只转发加密后的数据，看不到内容和密码。
//   - 原来的 HTTP 端口不变（飞牛桌面、局域网照常用）；HTTPS 端口默认 18892，可以改；
//   - 证书：默认像 mkcert 一样自己生成「根证书 + 网站证书」。根证书在自己的设备上装一次、设为信任，
//     浏览器就不再提示；以后加地址、续期只换网站证书，不用重装。也可以换成自己申请的正式证书（域名 + Let's Encrypt）；
//   - 代理协议（PROXY protocol v1 / v2）：在 frpc 里打开后，穿透进来的每个连接先带上访客的真实 IP，
//     登录锁定和操作记录才分得清是谁。打开后这个端口只接受带代理协议头的连接。
// 配置在应用数据目录 https.json，证书在 tls/ 下（私钥只有应用自己能读）。

const (
	httpsDefaultPort = 18892
	leafValidity     = 825 * 24 * time.Hour // 苹果设备要求网站证书不超过 825 天
	caValidity       = 10 * 365 * 24 * time.Hour
	leafRenewBefore  = 30 * 24 * time.Hour
)

type httpsConfig struct {
	DesktopHTTP   bool     `json:"desktopHTTP,omitempty"`
	Enabled       bool     `json:"enabled"`
	Port          int      `json:"port"`
	ProxyProtocol bool     `json:"proxyProtocol"`
	Hosts         []string `json:"hosts,omitempty"`  // 外网访问用的地址（穿透服务器 IP、域名），写进自签证书
	Custom        bool     `json:"custom,omitempty"` // 用的是上传的证书
	// 自动申请 Let's Encrypt 证书（acme.go）
	ACME       bool   `json:"acme,omitempty"` // 用的是自动申请的证书
	ACMEDomain string `json:"acmeDomain,omitempty"`
	ACMEEmail  string `json:"acmeEmail,omitempty"`
	CFToken    string `json:"cfToken,omitempty"` // Cloudflare API 令牌：不返回给页面
}

type certInfo struct {
	Subject     string    `json:"subject"`
	Issuer      string    `json:"issuer"`
	Names       []string  `json:"names"`
	NotAfter    time.Time `json:"notAfter"`
	Fingerprint string    `json:"fingerprint"` // SHA-256，和浏览器「证书详情」里的对照
	SelfSigned  bool      `json:"selfSigned"`
}

type httpsManager struct {
	mu          sync.Mutex
	dir         string
	conf        httpsConfig
	cert        *tls.Certificate
	info        *certInfo
	caInfo      *certInfo
	server      *http.Server
	handler     http.Handler
	running     bool
	err         string
	acme        acmeStatus
	desktopHTTP *desktopHTTPListener
}

func newHTTPSManager(dataDir string) *httpsManager {
	m := &httpsManager{dir: dataDir, conf: httpsConfig{Port: httpsDefaultPort}}
	if data, err := os.ReadFile(filepath.Join(dataDir, "https.json")); err == nil {
		_ = json.Unmarshal(data, &m.conf)
	}
	if m.conf.Port <= 0 {
		m.conf.Port = httpsDefaultPort
	}
	return m
}

func (m *httpsManager) path(name string) string { return filepath.Join(m.dir, "tls", name) }

func (m *httpsManager) saveLocked() error {
	return writeJSONAtomic(filepath.Join(m.dir, "https.json"), m.conf)
}

// start：按配置开或关 HTTPS 端口（启动时、改设置后调用）。
func (m *httpsManager) start(handler http.Handler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if handler != nil {
		m.handler = handler
	}
	m.restartLocked()
	if m.desktopHTTP != nil && m.conf.DesktopHTTP {
		if err := m.setDesktopHTTPLocked(true); err != nil {
			log.Print(err)
		}
	}
}

func (m *httpsManager) restartLocked() {
	if m.server != nil {
		_ = m.server.Close()
		m.server, m.running = nil, false
	}
	m.err = ""
	if !m.conf.Enabled || m.handler == nil {
		return
	}
	if err := m.ensureCertLocked(); err != nil {
		m.err = "证书准备失败：" + err.Error()
		log.Print(m.err)
		return
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", m.conf.Port))
	if err != nil {
		m.err = fmt.Sprintf("端口 %d 打不开（可能被占用）：%v", m.conf.Port, err)
		log.Print(m.err)
		return
	}
	if m.conf.ProxyProtocol {
		ln = newProxyListener(ln)
	}
	tlsLn := tls.NewListener(ln, &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.cert, nil
		},
	})
	server := &http.Server{Handler: m.handler, ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(discardWriter{}, "", 0)}
	m.server, m.running = server, true
	go func() {
		if err := server.Serve(tlsLn); err != nil && err != http.ErrServerClosed {
			m.mu.Lock()
			if m.server == server {
				m.err, m.running = "HTTPS 服务停止："+err.Error(), false
			}
			m.mu.Unlock()
		}
	}()
	log.Printf("HTTPS 监听 :%d（代理协议：%v）", m.conf.Port, m.conf.ProxyProtocol)
}

// discardWriter：TLS 握手失败（浏览器还没信任证书、扫描器乱连）很常见，不写进日志。
type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

// ensureCertLocked：读出现有证书；自签的缺了、快过期了、地址变了就重新签网站证书。
func (m *httpsManager) ensureCertLocked() error {
	if err := os.MkdirAll(filepath.Join(m.dir, "tls"), 0o700); err != nil {
		return err
	}
	if m.conf.ACME {
		cert, err := tls.LoadX509KeyPair(m.path("acme.crt"), m.path("acme.key"))
		if err != nil {
			return fmt.Errorf("读不了自动申请的证书：%v", err)
		}
		m.setCertLocked(&cert)
		return nil
	}
	if m.conf.Custom {
		cert, err := tls.LoadX509KeyPair(m.path("custom.crt"), m.path("custom.key"))
		if err != nil {
			return fmt.Errorf("读不了上传的证书：%v", err)
		}
		m.setCertLocked(&cert)
		return nil
	}
	ca, caKey, err := m.loadOrCreateCA()
	if err != nil {
		return err
	}
	m.caInfo = describeCert(ca)
	names := m.certNames()
	if cert, err := tls.LoadX509KeyPair(m.path("site.crt"), m.path("site.key")); err == nil {
		if leaf, err := x509.ParseCertificate(cert.Certificate[0]); err == nil && time.Until(leaf.NotAfter) > leafRenewBefore &&
			sameNames(certNames(leaf), names) && leaf.CheckSignatureFrom(ca) == nil {
			m.setCertLocked(&cert)
			return nil
		}
	}
	cert, err := issueLeaf(ca, caKey, names)
	if err != nil {
		return err
	}
	if err := writePEMFiles(m.path("site.crt"), m.path("site.key"), cert); err != nil {
		return err
	}
	m.setCertLocked(cert)
	log.Printf("HTTPS：重新签发网站证书（%s）", strings.Join(names, "、"))
	return nil
}

func (m *httpsManager) setCertLocked(cert *tls.Certificate) {
	if cert.Leaf == nil && len(cert.Certificate) > 0 {
		cert.Leaf, _ = x509.ParseCertificate(cert.Certificate[0])
	}
	m.cert = cert
	if cert.Leaf != nil {
		m.info = describeCert(cert.Leaf)
	}
}

// certNames：网站证书里写的地址：本机、局域网 IP、主机名，加上填的外网地址。
func (m *httpsManager) certNames() []string {
	set := map[string]bool{"localhost": true, "127.0.0.1": true}
	if host, err := os.Hostname(); err == nil && host != "" {
		set[strings.ToLower(host)] = true
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && !ipnet.IP.IsLinkLocalUnicast() {
				set[ipnet.IP.String()] = true
			}
		}
	}
	for _, h := range m.conf.Hosts {
		set[h] = true
	}
	var out []string
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func certNames(c *x509.Certificate) []string {
	var out []string
	out = append(out, c.DNSNames...)
	for _, ip := range c.IPAddresses {
		out = append(out, ip.String())
	}
	sort.Strings(out)
	return out
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (m *httpsManager) loadOrCreateCA() (*x509.Certificate, *ecdsa.PrivateKey, error) {
	if pair, err := tls.LoadX509KeyPair(m.path("ca.crt"), m.path("ca.key")); err == nil {
		ca, err := x509.ParseCertificate(pair.Certificate[0])
		key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
		if err == nil && ok && time.Until(ca.NotAfter) > leafValidity {
			return ca, key, nil
		}
	}
	if err := os.MkdirAll(filepath.Join(m.dir, "tls"), 0o700); err != nil {
		return nil, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	host, _ := os.Hostname()
	tmpl := &x509.Certificate{
		SerialNumber:          randomSerial(),
		Subject:               pkix.Name{CommonName: "VRC 素材库 本地根证书 " + host, Organization: []string{"VRC 素材库"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	pair := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	if err := writePEMFiles(m.path("ca.crt"), m.path("ca.key"), pair); err != nil {
		return nil, nil, err
	}
	ca, _ := x509.ParseCertificate(der)
	log.Print("HTTPS：生成了新的本地根证书（需要在设备上重新安装信任）")
	return ca, key, nil
}

func issueLeaf(ca *x509.Certificate, caKey *ecdsa.PrivateKey, names []string) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: randomSerial(),
		Subject:      pkix.Name{CommonName: "VRC 素材库", Organization: []string{"VRC 素材库"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(leafValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, n)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der, ca.Raw}, PrivateKey: key}, nil
}

func randomSerial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	return n
}

// writePEMFiles：证书链和私钥分别写成 PEM；私钥文件只有应用自己能读。
func writePEMFiles(certPath, keyPath string, cert *tls.Certificate) error {
	var chain []byte
	for _, der := range cert.Certificate {
		chain = append(chain, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		return err
	}
	if err := writeBytesAtomic(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})); err != nil {
		return err
	}
	_ = os.Chmod(keyPath, 0o600)
	return writeBytesAtomic(certPath, chain)
}

func describeCert(c *x509.Certificate) *certInfo {
	sum := sha256.Sum256(c.Raw)
	hexSum := strings.ToUpper(hex.EncodeToString(sum[:]))
	var pairs []string
	for i := 0; i < len(hexSum); i += 2 {
		pairs = append(pairs, hexSum[i:i+2])
	}
	return &certInfo{Subject: c.Subject.CommonName, Issuer: c.Issuer.CommonName, Names: certNames(c), NotAfter: c.NotAfter,
		Fingerprint: strings.Join(pairs, ":"), SelfSigned: c.Subject.String() == c.Issuer.String()}
}

// cleanHosts：外网地址只要主机名或 IP（去掉 http://、端口、路径），不认识的报错。
func cleanHosts(list []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, raw := range list {
		h := strings.TrimSpace(strings.ToLower(raw))
		h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
		if i := strings.IndexAny(h, "/?#"); i >= 0 {
			h = h[:i]
		}
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		h = strings.Trim(h, "[]")
		if h == "" || seen[h] {
			continue
		}
		if net.ParseIP(h) == nil && !validHostname(h) {
			return nil, fmt.Errorf("「%s」不是有效的 IP 或域名", raw)
		}
		seen[h] = true
		out = append(out, h)
	}
	if len(out) > 20 {
		return nil, errors.New("外网地址最多 20 个")
	}
	return out, nil
}

func validHostname(h string) bool {
	if len(h) > 253 || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '*' && label == "*") {
				return false
			}
		}
	}
	return true
}

func (m *httpsManager) state() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]any{"enabled": m.conf.Enabled, "port": m.conf.Port, "proxyProtocol": m.conf.ProxyProtocol, "hosts": m.conf.Hosts,
		"custom": m.conf.Custom, "running": m.running, "error": m.err, "names": m.certNames(),
		"acme": m.conf.ACME, "acmeDomain": m.conf.ACMEDomain, "acmeEmail": m.conf.ACMEEmail, "hasToken": m.conf.CFToken != "", "acmeStatus": m.acme}
	if out["hosts"] == nil {
		out["hosts"] = []string{}
	}
	if h := m.desktopHTTP; h != nil {
		out["desktopHTTP"] = map[string]any{"enabled": m.conf.DesktopHTTP, "running": h.listener != nil, "port": h.port, "error": h.err}
	}
	if m.info != nil {
		out["cert"] = m.info
	}
	if m.caInfo != nil && !m.conf.Custom && !m.conf.ACME {
		out["ca"] = m.caInfo
	}
	return out
}

// handleHTTPS：GET 看状态；POST {enabled, port, proxyProtocol, hosts} 改设置；
// POST {cert, key} 换成自己的证书；POST {useSelfSigned:true} 换回自签证书。只有管理员。
func (lib *library) handleHTTPS(w http.ResponseWriter, r *http.Request) {
	m := lib.https
	if r.Method == http.MethodGet {
		writeJSON(w, 200, m.state())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		DesktopHTTP   *bool     `json:"desktopHTTP"`
		Enabled       *bool     `json:"enabled"`
		Port          *int      `json:"port"`
		ProxyProtocol *bool     `json:"proxyProtocol"`
		Hosts         *[]string `json:"hosts"`
		Cert          string    `json:"cert"`
		Key           string    `json:"key"`
		UseSelfSigned bool      `json:"useSelfSigned"`
		ACMEDomain    *string   `json:"acmeDomain"`
		ACMEEmail     *string   `json:"acmeEmail"`
		CFToken       *string   `json:"cfToken"` // 空字符串：不改；"-"：清除
		ACMEStart     bool      `json:"acmeStart"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	m.mu.Lock()
	if body.DesktopHTTP != nil {
		err := m.setDesktopHTTPLocked(*body.DesktopHTTP)
		m.mu.Unlock()
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		lib.note(r, "settings", fmt.Sprintf("桌面本地库 HTTP 共享：%s", map[bool]string{true: "开启", false: "关闭"}[*body.DesktopHTTP]))
		writeJSON(w, 200, m.state())
		return
	}
	conf := m.conf
	if body.Enabled != nil {
		conf.Enabled = *body.Enabled
	}
	if body.Port != nil {
		if *body.Port < 1024 || *body.Port > 65535 {
			m.mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "端口要在 1024–65535 之间"})
			return
		}
		conf.Port = *body.Port
	}
	if h := m.desktopHTTP; h != nil && m.conf.DesktopHTTP && conf.Enabled && conf.Port == h.port {
		m.mu.Unlock()
		writeJSON(w, 400, map[string]string{"error": "HTTP 共享已配置使用该端口，请为 HTTPS 选择其他端口"})
		return
	}
	if body.ProxyProtocol != nil {
		conf.ProxyProtocol = *body.ProxyProtocol
	}
	if body.Hosts != nil {
		hosts, err := cleanHosts(*body.Hosts)
		if err != nil {
			m.mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		conf.Hosts = hosts
	}
	if body.Cert != "" || body.Key != "" {
		pair, err := tls.X509KeyPair([]byte(body.Cert), []byte(body.Key))
		if err != nil {
			m.mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "证书和私钥对不上或格式不对（要 PEM 格式：证书含完整证书链，私钥未加密）：" + err.Error()})
			return
		}
		if leaf, err := x509.ParseCertificate(pair.Certificate[0]); err == nil && time.Now().After(leaf.NotAfter) {
			m.mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "这个证书已经过期了"})
			return
		}
		_ = os.MkdirAll(filepath.Join(m.dir, "tls"), 0o700)
		if err := writePEMFiles(m.path("custom.crt"), m.path("custom.key"), &pair); err != nil {
			m.mu.Unlock()
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		conf.Custom, conf.ACME = true, false
	}
	if body.UseSelfSigned {
		conf.Custom, conf.ACME = false, false
	}
	if body.ACMEDomain != nil {
		d := strings.TrimSpace(strings.ToLower(*body.ACMEDomain))
		if d != "" && (!validHostname(d) || strings.Contains(d, "*") || !strings.Contains(d, ".")) {
			m.mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "域名不对：填完整的域名，如 vrclab.example.com"})
			return
		}
		conf.ACMEDomain = d
		if d != "" && !containsString(conf.Hosts, d) {
			conf.Hosts = append(conf.Hosts, d) // 自签证书里也带上（换回自签时照样能用这个域名）
		}
	}
	if body.ACMEEmail != nil {
		e := strings.TrimSpace(*body.ACMEEmail)
		if e != "" && (!strings.Contains(e, "@") || strings.ContainsAny(e, " \t<>")) {
			m.mu.Unlock()
			writeJSON(w, 400, map[string]string{"error": "邮箱格式不对"})
			return
		}
		conf.ACMEEmail = e
	}
	if body.CFToken != nil {
		switch t := strings.TrimSpace(*body.CFToken); t {
		case "":
		case "-":
			conf.CFToken = ""
		default:
			conf.CFToken = t
		}
	}
	m.conf = conf
	if err := m.saveLocked(); err != nil {
		m.mu.Unlock()
		writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
		return
	}
	m.restartLocked()
	m.mu.Unlock()
	if body.ACMEStart {
		if err := m.startACME(); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
	}
	lib.note(r, "settings", fmt.Sprintf("外网访问（HTTPS）：%s，端口 %d", map[bool]string{true: "开启", false: "关闭"}[conf.Enabled], conf.Port))
	writeJSON(w, 200, m.state())
}

// handleHTTPSCA：下载本地根证书（装到自己的设备上信任）。证书是公开信息，私钥不会给出。
func (lib *library) handleHTTPSCA(w http.ResponseWriter, r *http.Request) {
	data, err := os.ReadFile(lib.https.path("ca.crt"))
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "还没有生成根证书：先打开 HTTPS"})
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="vrc-library-root-ca.crt"`)
	_, _ = w.Write(data)
}

// renewLoop：每天看一次证书要不要续期：自签网站证书换新的（浏览器不用重装根证书），自动申请的证书重新申请。
func (m *httpsManager) renewLoop() {
	for range time.Tick(24 * time.Hour) {
		m.mu.Lock()
		left := time.Duration(1 << 62)
		if m.cert != nil && m.cert.Leaf != nil {
			left = time.Until(m.cert.Leaf.NotAfter)
		}
		acmeDue := m.conf.Enabled && m.conf.ACME && left < acmeRenewBefore
		if m.conf.Enabled && !m.conf.Custom && !m.conf.ACME && left < leafRenewBefore {
			if err := m.ensureCertLocked(); err != nil {
				m.err = "证书续期失败：" + err.Error()
			}
		}
		m.mu.Unlock()
		if acmeDue {
			_ = m.startACME() // 自动申请的证书剩 30 天时续期；失败第二天再试
		}
	}
}
