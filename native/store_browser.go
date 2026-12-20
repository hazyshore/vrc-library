package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var storeBrowserMu sync.Mutex
var storeBrowserHTTP = &http.Client{Transport: newDirectTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
var storeBrowserID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (lib *library) storeBrowserConfig() storeBrowserSettings {
	storeBrowserMu.Lock()
	defer storeBrowserMu.Unlock()
	var c storeBrowserSettings
	if err := lib.readStoreConfig("store-browser.json", &c); err != nil {
		return storeBrowserSettings{}
	}
	return c
}

// The profile is always derived by the authenticated server, never from client JSON.
// Creation/salt separate a deleted-and-recreated account from its old web logins.
func storeBrowserProfile(a *account) string {
	sum := sha256.Sum256([]byte("store-browser\x00" + a.Name + "\x00" + strconv.FormatInt(a.Created, 10) + "\x00" + a.Salt))
	return hex.EncodeToString(sum[:])
}

func validStoreBrowserConfig(c storeBrowserSettings) error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("请填写浏览器组件的完整服务地址，不带路径或账号")
	}
	loopback := u.Hostname() == "localhost"
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		loopback = ip.IsLoopback()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return errors.New("远程组件必须使用 HTTPS；同一台 NAS 可用 http://127.0.0.1:18894")
	}
	if len(c.Token) < 32 || len(c.Token) > 256 || strings.ContainsAny(c.Token, "\r\n") {
		return errors.New("组件密钥需要 32–256 个字符")
	}
	return nil
}

func storeBrowserRequest(ctx context.Context, c storeBrowserSettings, endpoint string, body any) (*http.Response, error) {
	if err := validStoreBrowserConfig(c); err != nil {
		return nil, errors.New("请先连接完整浏览器组件")
	}
	var data io.Reader
	method := http.MethodGet
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, errors.New("浏览器操作格式错误")
		}
		data, method = bytes.NewReader(b), http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+endpoint, data)
	if err != nil {
		return nil, errors.New("浏览器组件地址错误")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := storeBrowserHTTP.Do(req)
	if err != nil {
		return nil, errors.New("无法连接完整浏览器组件，请检查组件是否启动及地址是否正确")
	}
	return res, nil
}

func (lib *library) handleStoreBrowserConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c := lib.storeBrowserConfig()
	if r.Method == http.MethodPost {
		var body struct {
			URL, Token            string
			Mode, CDPURL, ViewURL string
			Clear                 bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil {
			writeJSON(w, 400, map[string]string{"error": "配置格式错误"})
			return
		}
		if body.Clear {
			c = storeBrowserSettings{}
		} else if body.Mode == "fnos" || (body.Mode == "" && c.Mode == "fnos") {
			c.Mode = "fnos"
			if body.CDPURL != "" {
				c.CDPURL = strings.TrimRight(strings.TrimSpace(body.CDPURL), "/")
			}
			if body.ViewURL != "" {
				c.ViewURL = strings.TrimSpace(body.ViewURL)
			}
			ctx, cancel := fnosBrowserContext(r)
			defer cancel()
			if _, err := fnosDebuggerURL(ctx, c); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		} else {
			if body.Mode != "" && body.Mode != "worker" {
				writeJSON(w, 400, map[string]string{"error": "浏览器模式无效"})
				return
			}
			if !isolatedStore(r) || c.Mode != "fnos" {
				c.Mode = "worker"
			}
			if body.URL != "" && strings.TrimRight(body.URL, "/") != strings.TrimRight(c.URL, "/") && body.Token == "" {
				writeJSON(w, 400, map[string]string{"error": "更换组件地址时请重新填写专用密钥"})
				return
			}
			if body.URL != "" {
				c.URL = strings.TrimSpace(body.URL)
			}
			if body.Token != "" {
				c.Token = strings.TrimSpace(body.Token)
			}
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			defer cancel()
			res, err := storeBrowserRequest(ctx, c, "/health", nil)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			defer res.Body.Close()
			var health struct {
				Service  string
				Protocol int
			}
			if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&health) != nil || health.Service != "vrc-store-browser" || health.Protocol != 1 {
				writeJSON(w, 400, map[string]string{"error": "该地址不是兼容的完整浏览器组件，不能填搜图组件地址"})
				return
			}
		}
		storeBrowserMu.Lock()
		err := lib.writeStoreConfig("store-browser.json", c)
		storeBrowserMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "浏览器配置保存失败"})
			return
		}
		lib.note(r, "settings", "更新完整商店浏览器组件配置")
	} else if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	writeJSON(w, 200, map[string]any{"url": c.URL, "hasToken": c.Token != "", "mode": c.Mode, "cdpURL": c.CDPURL, "viewURL": c.ViewURL})
}

func (lib *library) handleStoreBrowser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	a := currentUser(r)
	if a == nil || a.Role == roleGuest || !a.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源与 BOOTH 权限"})
		return
	}
	c := lib.storeBrowserConfig()
	isolated := isolatedStore(r)
	if isolated {
		// 购买记录需要按素材库账号隔离的浏览器。共享 NAS Chrome 仍用于原有原站浏览。
		c.Mode = "worker"
	}
	if c.Mode == "fnos" && a.Role != roleAdmin {
		writeJSON(w, 403, map[string]string{"error": "NAS Chrome 使用共享登录资料，仅管理员可用"})
		return
	}
	if r.Method == http.MethodGet {
		id := r.URL.Query().Get("download")
		if id == "" {
			configured := c.URL != "" && c.Token != ""
			if c.Mode == "fnos" {
				configured = validFnosCDP(c.CDPURL) && validFnosView(c.ViewURL)
			}
			writeJSON(w, 200, map[string]any{"configured": configured, "mode": c.Mode, "viewURL": c.ViewURL})
			return
		}
		if c.Mode == "fnos" {
			writeJSON(w, 400, map[string]string{"error": "请在 NAS Chrome 完整窗口管理下载"})
			return
		}
		if !storeBrowserID.MatchString(id) {
			writeJSON(w, 400, map[string]string{"error": "下载编号无效"})
			return
		}
		if !a.can(permDownload) {
			writeJSON(w, 403, map[string]string{"error": "没有下载原文件权限"})
			return
		}
		profile := storeBrowserProfile(a)
		if isolated {
			profile = buyerProfile(r.URL.Query().Get("platform"), a)
		}
		endpoint := "/download?" + url.Values{"profile": {profile}, "id": {id}}.Encode()
		res, err := storeBrowserRequest(r.Context(), c, endpoint, nil)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			writeJSON(w, 404, map[string]string{"error": "浏览器下载文件不存在或尚未完成"})
			return
		}
		if res.ContentLength > 8<<30 {
			writeJSON(w, 413, map[string]string{"error": "文件超过浏览器转存上限，请在 NAS 组件下载目录获取"})
			return
		}
		name := sourceGPTClip(r.URL.Query().Get("name"), 250)
		if name == "" {
			name = "browser-download"
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		if res.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
		}
		_, _ = io.Copy(w, io.LimitReader(res.Body, 8<<30))
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	var body map[string]any
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 20000)).Decode(&body) != nil || body == nil {
		writeJSON(w, 400, map[string]string{"error": "浏览器操作格式错误"})
		return
	}
	action, _ := body["action"].(string)
	if c.Mode == "fnos" {
		ctx, cancel := fnosBrowserContext(r)
		defer cancel()
		out, err := lib.fnosBrowserCommand(ctx, c, body)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, out)
		return
	}
	switch action {
	case "snapshot", "navigate", "new", "select", "close", "back", "forward", "reload", "viewport", "click", "drag", "scroll", "text", "key", "dialog", "selection":
	default:
		writeJSON(w, 400, map[string]string{"error": "不支持的浏览器操作"})
		return
	}
	body["profile"] = storeBrowserProfile(a)
	if isolated {
		body["profile"] = buyerProfile(r.URL.Query().Get("platform"), a)
	}
	body["allowDownloads"] = r.URL.Query().Get("platform") != "gumroad" && a.can(permUpload) && a.can(permDownload)
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	res, err := storeBrowserRequest(ctx, c, "/command", body)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		writeJSON(w, 502, map[string]string{"error": fmt.Sprintf("浏览器操作未完成（组件 HTTP %d），请检查连接、地址或稍后刷新", res.StatusCode)})
		return
	}
	var out json.RawMessage
	if json.NewDecoder(io.LimitReader(res.Body, 6<<20)).Decode(&out) != nil {
		writeJSON(w, 502, map[string]string{"error": "浏览器画面响应无效"})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(out)
}
