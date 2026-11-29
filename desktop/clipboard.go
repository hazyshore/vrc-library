package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procClipboardSequence = user32.NewProc("GetClipboardSequenceNumber")
	procClipboardFormat   = user32.NewProc("IsClipboardFormatAvailable")
	procClipboardOpen     = user32.NewProc("OpenClipboard")
	procClipboardClose    = user32.NewProc("CloseClipboard")
	procClipboardData     = user32.NewProc("GetClipboardData")
	clipboardKernel       = windows.NewLazySystemDLL("kernel32.dll")
	procClipboardSize     = clipboardKernel.NewProc("GlobalSize")
	procClipboardLock     = clipboardKernel.NewProc("GlobalLock")
	procClipboardUnlock   = clipboardKernel.NewProc("GlobalUnlock")
	clipboardPanLink      = regexp.MustCompile(`(?i)(?:https?://)?(?:pan|yun)\.baidu\.com/(?:s/[a-z0-9_-]+(?:\?pwd=[a-z0-9]{4}\b)?|(?:share|wap)/init\?surl=[a-z0-9_-]+(?:&pwd=[a-z0-9]{4}\b)?)`)
	clipboardPanCode      = regexp.MustCompile(`(?i)(?:提取码|密码|pwd)\s*[:=]?\s*([a-z0-9]{4})\b`)
)

type clipboardShare struct {
	URL  string `json:"url"`
	Code string `json:"code,omitempty"`
}

// 只保留百度网盘分享字段，其他剪贴板文字不会传到网页。
func parseClipboardShare(text string) clipboardShare {
	if len(text) > 16<<10 {
		return clipboardShare{}
	}
	text = strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			return r - 0xfee0
		}
		return r
	}, text)
	var link string
	for _, pos := range clipboardPanLink.FindAllStringIndex(text, -1) {
		if pos[0] == 0 || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789./@_-", rune(text[pos[0]-1])) {
			link = text[pos[0]:pos[1]]
			break
		}
	}
	if link == "" {
		return clipboardShare{}
	}
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil {
		return clipboardShare{}
	}
	q := u.Query()
	code := q.Get("pwd")
	if code == "" {
		if m := clipboardPanCode.FindStringSubmatch(text); len(m) > 1 {
			code = m[1]
		}
	}
	q.Del("pwd")
	u.Scheme, u.Host, u.RawQuery = "https", "pan.baidu.com", q.Encode()
	return clipboardShare{URL: u.String(), Code: code}
}

type netdiskClipboard struct {
	mu         sync.Mutex
	sequence   uint32
	offer      clipboardShare
	claimToken string
	claimFor   string
	claimUntil time.Time
	claimShare clipboardShare
}

func clipboardSequence() uint32 {
	v, _, _ := procClipboardSequence.Call()
	return uint32(v)
}

// 返回 false 表示剪贴板暂时被其他程序占用，可以在下一轮重试。
func readClipboardText() (string, bool) {
	const unicodeText = 13
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if available, _, _ := procClipboardFormat.Call(unicodeText); available == 0 {
		return "", true
	}
	if opened, _, _ := procClipboardOpen.Call(0); opened == 0 {
		return "", false
	}
	defer procClipboardClose.Call()
	handle, _, _ := procClipboardData.Call(unicodeText)
	if handle == 0 {
		return "", false
	}
	size, _, _ := procClipboardSize.Call(handle)
	if size < 2 || size > 16<<10 || size%2 != 0 {
		return "", true
	}
	addr, _, _ := procClipboardLock.Call(handle)
	if addr == 0 {
		return "", false
	}
	defer procClipboardUnlock.Call(handle)
	buf := make([]uint16, int(size/2))
	var n uintptr
	if windows.ReadProcessMemory(windows.CurrentProcess(), addr, (*byte)(unsafe.Pointer(&buf[0])), size, &n) != nil || n != size {
		return "", false
	}
	return windows.UTF16ToString(buf), true
}

// 调用方持有 mu。前台请求只在系统剪贴板换过内容时读取。
func (a *desktopApp) readClipboardOffer() string {
	c := &a.netdiskClipboard
	if seq := clipboardSequence(); seq != 0 && seq != c.sequence {
		text, read := readClipboardText()
		if !read || clipboardSequence() != seq || !ourWindowInFront() {
			return ""
		}
		c.sequence, c.offer = seq, parseClipboardShare(text)
	}
	if c.offer.URL == "" {
		return ""
	}
	return strconv.FormatUint(uint64(c.sequence), 10)
}

func (a *desktopApp) clipboardLibrary() *url.URL {
	a.mu.Lock()
	current := a.current
	if current == "" && a.cfg.Mode == "server" {
		current = a.cfg.Server
	}
	a.mu.Unlock()
	u, err := url.Parse(current)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil
	}
	u.RawQuery, u.Fragment = "", ""
	return u
}

func (c *netdiskClipboard) claim(token, origin string, now time.Time) (clipboardShare, bool) {
	if token == "" || token != c.claimToken || origin != c.claimFor || !now.Before(c.claimUntil) {
		return clipboardShare{}, false
	}
	share := c.claimShare
	c.claimToken, c.claimFor, c.claimShare = "", "", clipboardShare{}
	return share, true
}

func (a *desktopApp) handleNetdiskClipboard(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/netdisk-clipboard" {
		return false
	}
	if a.ctx == nil || !ourWindowInFront() {
		writeJSON(w, 200, map[string]string{})
		return true
	}
	var body struct{ Action, ID, Token string }
	if r.Method != http.MethodGet && (r.Method != http.MethodPost ||
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&body) != nil) {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return true
	}
	c := &a.netdiskClipboard
	c.mu.Lock()
	defer c.mu.Unlock()
	origin := r.Header.Get("Origin")
	now := time.Now()
	if c.claimToken != "" && !now.Before(c.claimUntil) {
		c.claimToken, c.claimFor, c.claimShare = "", "", clipboardShare{}
	}
	if body.Action == "claim" {
		if share, ok := c.claim(body.Token, origin, now); ok {
			writeJSON(w, 200, share)
		} else {
			writeJSON(w, 410, map[string]string{"error": "这条网盘分享提示已过期，请重新复制"})
		}
		return true
	}
	id := a.readClipboardOffer()
	if r.Method == http.MethodGet {
		if origin == "" || origin == strings.TrimSuffix(homeURL, "/") {
			if a.clipboardLibrary() == nil {
				id = ""
			}
		}
		writeJSON(w, 200, map[string]string{"id": id})
		return true
	}
	if body.ID == "" || body.ID != id {
		writeJSON(w, 410, map[string]string{"error": "剪贴板内容已变化，请重新复制"})
		return true
	}
	switch body.Action {
	case "dismiss":
		c.offer = clipboardShare{}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case "open":
		// 只有桌面内置页面可以发起带内容的跳转。素材库页面能轮询提示，点导入时由 WebView 处理粘贴权限。
		if origin != strings.TrimSuffix(homeURL, "/") {
			writeJSON(w, 403, map[string]string{"error": "请在素材库导入表单中粘贴分享"})
			return true
		}
		target := a.clipboardLibrary()
		if target == nil {
			writeJSON(w, 409, map[string]string{"error": "请先打开一个素材库"})
			return true
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			writeJSON(w, 500, map[string]string{"error": "无法打开网盘导入"})
			return true
		}
		c.claimToken = hex.EncodeToString(nonce[:])
		c.claimFor = target.Scheme + "://" + target.Host
		c.claimUntil, c.claimShare = now.Add(5*time.Minute), c.offer
		c.offer = clipboardShare{}
		target.Fragment = "vrc-desktop&netdisk=" + c.claimToken
		writeJSON(w, 200, map[string]string{"url": target.String()})
	default:
		writeJSON(w, 400, map[string]string{"error": "未知的剪贴板操作"})
	}
	return true
}
