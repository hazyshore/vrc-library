package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
)

// 自动申请 Let's Encrypt 证书（DNS 验证，域名托管在 Cloudflare）：
//   - 不需要公网 IP、不需要 80 端口：用 Cloudflare API 临时加一条 _acme-challenge TXT 记录，验证完就删；
//   - 证书 90 天有效，剩 30 天时自动续期（renewLoop 每天看一次），失败第二天再试；
//   - Cloudflare API 令牌只存在应用数据 https.json 里（只有应用自己能读），接口不会把它返回给页面；
//     只需要「编辑区域 DNS」权限，范围限定到这一个域名。
// Let's Encrypt 对同一域名有频率限制（每小时验证失败 5 次、每周同样的证书 5 张），失败了先看提示再重试。

var (
	acmeDirectory = acme.LetsEncryptURL
	cfAPI         = "https://api.cloudflare.com/client/v4"
	dohURL        = "https://cloudflare-dns.com/dns-query"
	acmeHTTP      = &http.Client{Timeout: 30 * time.Second}
	// acmeObtain 可在测试里替换
	acmeObtain = obtainACME
)

const acmeRenewBefore = 30 * 24 * time.Hour

type acmeStatus struct {
	Running bool      `json:"running"`
	Step    string    `json:"step,omitempty"`
	Error   string    `json:"error,omitempty"`
	Done    time.Time `json:"done,omitempty"` // 上次成功
}

// startACME：后台申请（或续期）。已经在申请时不重复开始。
func (m *httpsManager) startACME() error {
	m.mu.Lock()
	if m.acme.Running {
		m.mu.Unlock()
		return errors.New("正在申请中，请稍等")
	}
	conf := m.conf
	if conf.ACMEDomain == "" || conf.CFToken == "" {
		m.mu.Unlock()
		return errors.New("先填域名和 Cloudflare API 令牌")
	}
	m.acme = acmeStatus{Running: true, Step: "开始申请", Done: m.acme.Done}
	m.mu.Unlock()
	go func() {
		step := func(s string) {
			m.mu.Lock()
			m.acme.Step = s
			m.mu.Unlock()
			log.Printf("证书申请：%s", s)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		cert, err := acmeObtain(ctx, m, conf, step)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.acme.Running = false
		if err != nil {
			m.acme.Error = err.Error()
			m.acme.Step = ""
			log.Printf("证书申请失败：%v", err)
			return
		}
		if cert.Leaf == nil {
			if cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0]); err != nil {
				m.acme.Error = "证书无法解析：" + err.Error()
				return
			}
		}
		if err := writePEMFiles(m.path("acme.crt"), m.path("acme.key"), cert); err != nil {
			m.acme.Error = "证书保存失败：" + err.Error()
			return
		}
		m.acme.Error, m.acme.Step, m.acme.Done = "", "", time.Now()
		m.conf.ACME, m.conf.Custom = true, false
		_ = m.saveLocked()
		m.restartLocked()
		log.Printf("证书申请成功：%s，到 %s", conf.ACMEDomain, cert.Leaf.NotAfter.Format("2006-01-02"))
	}()
	return nil
}

func obtainACME(ctx context.Context, m *httpsManager, conf httpsConfig, step func(string)) (*tls.Certificate, error) {
	domain := conf.ACMEDomain
	step("连接 Cloudflare")
	cf := &cloudflare{token: conf.CFToken}
	zone, err := cf.zoneFor(ctx, domain)
	if err != nil {
		return nil, err
	}
	accountKey, err := m.acmeAccountKey()
	if err != nil {
		return nil, err
	}
	client := &acme.Client{Key: accountKey, DirectoryURL: acmeDirectory, HTTPClient: acmeHTTP, UserAgent: "vrc-library"}
	step("注册 Let's Encrypt 账号")
	var contact []string
	if conf.ACMEEmail != "" {
		contact = []string{"mailto:" + conf.ACMEEmail}
	}
	if _, err := client.Register(ctx, &acme.Account{Contact: contact}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return nil, fmt.Errorf("Let's Encrypt 注册失败：%v", explainACME(err))
	}
	step("创建证书订单")
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domain))
	if err != nil {
		return nil, fmt.Errorf("创建订单失败：%v", explainACME(err))
	}
	for _, authURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authURL)
		if err != nil {
			return nil, fmt.Errorf("读取验证信息失败：%v", explainACME(err))
		}
		if authz.Status == acme.StatusValid {
			continue
		}
		var chal *acme.Challenge
		for _, c := range authz.Challenges {
			if c.Type == "dns-01" {
				chal = c
			}
		}
		if chal == nil {
			return nil, errors.New("Let's Encrypt 没有提供 DNS 验证方式")
		}
		value, err := client.DNS01ChallengeRecord(chal.Token)
		if err != nil {
			return nil, err
		}
		name := "_acme-challenge." + authz.Identifier.Value
		step("在 Cloudflare 添加验证记录 " + name)
		recordID, err := cf.addTXT(ctx, zone, name, value)
		if err != nil {
			return nil, err
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := cf.deleteRecord(cleanup, zone, recordID); err != nil {
				log.Printf("证书申请：删除验证记录失败（可以到 Cloudflare 里手动删掉 %s）：%v", name, err)
			}
		}()
		step("等验证记录生效")
		waitTXT(ctx, name, value)
		step("Let's Encrypt 正在验证")
		if _, err := client.Accept(ctx, chal); err != nil {
			return nil, fmt.Errorf("提交验证失败：%v", explainACME(err))
		}
		if _, err := client.WaitAuthorization(ctx, authz.URI); err != nil {
			return nil, fmt.Errorf("域名验证没通过：%v", explainACME(err))
		}
	}
	step("签发证书")
	if _, err := client.WaitOrder(ctx, order.URI); err != nil {
		return nil, fmt.Errorf("订单没完成：%v", explainACME(err))
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: domain}, DNSNames: []string{domain}}, key)
	if err != nil {
		return nil, err
	}
	chain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return nil, fmt.Errorf("签发失败：%v", explainACME(err))
	}
	cert := &tls.Certificate{Certificate: chain, PrivateKey: key}
	cert.Leaf, err = x509.ParseCertificate(chain[0])
	if err != nil {
		return nil, err
	}
	return cert, nil
}

// explainACME：Let's Encrypt 常见错误给出中文说明。
func explainACME(err error) string {
	msg := err.Error()
	var ae *acme.Error
	if errors.As(err, &ae) {
		msg = ae.Detail
		switch {
		case strings.Contains(ae.ProblemType, "rateLimited"):
			return "Let's Encrypt 频率限制（同一域名每小时验证失败 5 次、每周 5 张同样的证书），过一段时间再试：" + msg
		case strings.Contains(ae.ProblemType, "unauthorized"), strings.Contains(ae.ProblemType, "dns"):
			return "验证记录没查到，可能 Cloudflare 还没生效，过几分钟再试：" + msg
		}
	}
	return msg
}

func (m *httpsManager) acmeAccountKey() (*ecdsa.PrivateKey, error) {
	path := m.path("acme-account.key")
	if data, err := os.ReadFile(path); err == nil {
		if block, _ := pem.Decode(data); block != nil {
			if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
				return key, nil
			}
		}
	}
	if err := os.MkdirAll(m.path(""), 0o700); err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := writeBytesAtomic(path, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})); err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return key, nil
}

// waitTXT：用公共 DNS 查到验证记录（最多 2 分钟），再多等几秒让 Cloudflare 各节点都更新；查不了就等 30 秒。
func waitTXT(ctx context.Context, name, value string) {
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		found, err := lookupTXT(ctx, name, value)
		if err != nil {
			sleepCtx(ctx, 30*time.Second)
			return
		}
		if found {
			sleepCtx(ctx, 5*time.Second)
			return
		}
		sleepCtx(ctx, 5*time.Second)
	}
}

func lookupTXT(ctx context.Context, name, value string) (bool, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", dohURL+"?type=TXT&name="+url.QueryEscape(name), nil)
	req.Header.Set("Accept", "application/dns-json")
	resp, err := acmeHTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var out struct {
		Answer []struct {
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil {
		return false, err
	}
	for _, a := range out.Answer {
		if strings.Trim(a.Data, `"`) == value {
			return true, nil
		}
	}
	return false, nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// ---------- Cloudflare API ----------

type cloudflare struct{ token string }

type cfResponse struct {
	Success bool            `json:"success"`
	Errors  []cfError       `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type cfError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (cf *cloudflare) call(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfAPI+path, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cf.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := acmeHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上 Cloudflare：%v", err)
	}
	defer resp.Body.Close()
	var out cfResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("Cloudflare 返回内容无法解析（%d）", resp.StatusCode)
	}
	if !out.Success {
		badToken := resp.StatusCode == 401 || resp.StatusCode == 403
		for _, e := range out.Errors {
			// 6003 / 6111：令牌格式不对；9109 / 10000：令牌无效或没权限
			badToken = badToken || e.Code == 6003 || e.Code == 6111 || e.Code == 9109 || e.Code == 10000
		}
		if badToken {
			return nil, errors.New("Cloudflare API 令牌无效或权限不够：需要这个域名的「区域 DNS：编辑」权限")
		}
		var msgs []string
		for _, e := range out.Errors {
			msgs = append(msgs, e.Message)
		}
		return nil, fmt.Errorf("Cloudflare：%s", strings.Join(msgs, "；"))
	}
	return out.Result, nil
}

// zoneFor：域名所在的 Cloudflare 区域（vrclab.hazyshore.com → hazyshore.com）。
func (cf *cloudflare) zoneFor(ctx context.Context, domain string) (string, error) {
	parts := strings.Split(domain, ".")
	for i := 0; i < len(parts)-1; i++ {
		name := strings.Join(parts[i:], ".")
		raw, err := cf.call(ctx, "GET", "/zones?name="+url.QueryEscape(name), nil)
		if err != nil {
			return "", err
		}
		var zones []struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &zones)
		if len(zones) > 0 {
			return zones[0].ID, nil
		}
	}
	return "", fmt.Errorf("Cloudflare 账号里找不到 %s 所在的域名（令牌的「区域资源」要包含它）", domain)
}

func (cf *cloudflare) addTXT(ctx context.Context, zone, name, value string) (string, error) {
	raw, err := cf.call(ctx, "POST", "/zones/"+zone+"/dns_records", map[string]any{"type": "TXT", "name": name, "content": value, "ttl": 60})
	if err != nil {
		return "", fmt.Errorf("添加验证记录失败：%v", err)
	}
	var rec struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &rec)
	return rec.ID, nil
}

func (cf *cloudflare) deleteRecord(ctx context.Context, zone, id string) error {
	if id == "" {
		return nil
	}
	_, err := cf.call(ctx, "DELETE", "/zones/"+zone+"/dns_records/"+id, nil)
	return err
}
