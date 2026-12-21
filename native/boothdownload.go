package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const ownedDownloadAttempts = 4

var (
	ownedDownloadIdle = 45 * time.Second
	ownedRetryDelay   = 2 * time.Second
	ownedSlowWarmup   = 10 * time.Second
	ownedSlowWindow   = 30 * time.Second
	ownedSlowRate     = int64(64 << 10) // 字节/秒；只对可安全续传且有另一条线路的文件生效
	errOwnedIdle      = errors.New("下载连接长时间没有收到数据")
	errOwnedSlow      = errors.New("下载持续低速，尝试切换文件线路")
	ownedRangePattern = regexp.MustCompile(`^bytes ([0-9]+)-([0-9]+)/([0-9]+)$`)
)

type ownedTemporaryError struct{ error }

func (e *ownedTemporaryError) Unwrap() error { return e.error }

type ownedPartialMeta struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Validator string `json:"validator"`
}

type ownedTransfer struct {
	name, part string
	size       int64
	skipped    bool
}

// 隔离账号、商品、文件、档位和目的分类；不保存 Cookie 或会过期的签名 URL。
// 与网页上传分开，避免上传清理任务误删正在下载的文件。
func ownedPartialDir(root string, d *boothDownload) string {
	key := strings.Join([]string{d.User, d.Booth, d.File, d.Variant, d.Target, d.Name}, "\x00")
	if d.Existing {
		key += "\x00existing"
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(root, ".vrc-BOOTH下载中", hex.EncodeToString(sum[:]))
}

func ownedStageDir(dir string) error {
	for _, p := range []string{filepath.Dir(dir), dir} {
		if err := os.Mkdir(p, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return errors.New("BOOTH 临时下载目录不是普通文件夹")
		}
	}
	return nil
}

// RFC 9110：不拿弱 ETag 拼接文件；日期校验器需满足至少早于响应 Date 60 秒。
func ownedValidator(h http.Header) string {
	if tag := h.Get("ETag"); tag != "" {
		if strings.HasPrefix(tag, `"`) && strings.HasSuffix(tag, `"`) {
			return tag
		}
		return ""
	}
	lm, e1 := http.ParseTime(h.Get("Last-Modified"))
	date, e2 := http.ParseTime(h.Get("Date"))
	if e1 == nil && e2 == nil && date.Sub(lm) >= time.Minute {
		return h.Get("Last-Modified")
	}
	return ""
}

func ownedRange(raw string) (start, end, total int64, ok bool) {
	p := ownedRangePattern.FindStringSubmatch(raw)
	if p == nil {
		return
	}
	a, ea := strconv.ParseInt(p[1], 10, 64)
	b, eb := strconv.ParseInt(p[2], 10, 64)
	n, en := strconv.ParseInt(p[3], 10, 64)
	return a, b, n, ea == nil && eb == nil && en == nil && a >= 0 && b >= a && n > b
}

type ownedFileTransport struct {
	base      http.RoundTripper
	origin    string
	fileRoute string
	trace     *ownedRouteTrace
}

type ownedRouteTrace struct {
	route     string
	reason    string
	canSwitch bool
	slow      bool
}

// 仅限 BOOTH 下载客户端跟随的公开 HTTPS 文件跳转。签名 CDN 可能不在 booth.pm 下，
// 不把整个 CDN 域加入其他客户端的代理范围。跨站前由 ownedClient 清除登录信息。
func (t ownedFileTransport) network(r *http.Request) *proxyFallback {
	if boothNet.managedOn.Load() && t.origin == "https://booth.pm" && r.Response != nil && r.Method == http.MethodGet {
		if _, err := safeSourceURL(r.URL.String()); err == nil {
			return boothNet.managed
		}
	}
	return boothNet.forRequest(r)
}

func (t ownedFileTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.base == boothNet {
		isFile := r.URL.Scheme+"://"+r.URL.Host != t.origin
		network := t.network(r)
		via, _ := network.transport()
		t.trace.canSwitch = isFile && via != nil
		if isFile && t.fileRoute == "direct" {
			t.trace.route, t.trace.reason = "direct", "retry"
			return network.direct.RoundTrip(r)
		}
		if isFile && t.fileRoute == "proxy" && via != nil {
			t.trace.route, t.trace.reason = "proxy", "retry"
			return via.RoundTrip(r)
		}
		return network.roundTrip(r, func(route, reason string) {
			if reason == "no-proxy" && network == boothNet.managed {
				reason = "not-ready"
			}
			t.trace.route, t.trace.reason = route, reason
		})
	}
	return t.base.RoundTrip(r)
}

func ownedClient(fileRoute string, trace *ownedRouteTrace) *http.Client {
	c := *boothDownloadClient
	base := c.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	u, _ := url.Parse(ownedDownloadBase)
	origin := u.Scheme + "://" + u.Host
	c.Transport = ownedFileTransport{base, origin, fileRoute, trace}
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("文件下载跳转次数过多")
		}
		if r.URL.Scheme+"://"+r.URL.Host != origin {
			r.Header.Del("Cookie")
			r.Header.Del("Authorization")
		}
		return nil
	}
	return &c
}

// 全程无数据才取消，不对持续传输的大文件设总时长上限。
type ownedIdleReader struct {
	r     io.Reader
	timer *time.Timer
}

// 启动预热后按完整时间窗判断低速；不把小文件、未知大小或不能可靠续传的文件中断。
type ownedSpeedReader struct {
	r                io.Reader
	start            time.Time
	bytes, remaining int64
}

func (r *ownedSpeedReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.remaining -= int64(n)
	now := time.Now()
	if now.Before(r.start) {
		return n, err
	}
	r.bytes += int64(n)
	if elapsed := now.Sub(r.start); elapsed >= ownedSlowWindow {
		slow := float64(r.bytes)/elapsed.Seconds() < float64(ownedSlowRate)
		r.start, r.bytes = now, 0
		if err == nil && slow && r.remaining > 1<<20 {
			return n, errOwnedSlow
		}
	}
	return n, err
}

func (r ownedIdleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(ownedDownloadIdle)
	}
	return n, err
}

func (lib *library) fetchOwnedFile(ctx context.Context, d *boothDownload, root, dest string) (ownedTransfer, error) {
	dir := ownedPartialDir(root, d)
	if err := ownedStageDir(dir); err != nil {
		return ownedTransfer{}, err
	}
	var last error
	fileRoute := ""
	switchedSlow := false
	for attempt := 1; attempt <= ownedDownloadAttempts; attempt++ {
		if ctx.Err() != nil {
			return ownedTransfer{}, ctx.Err()
		}
		boothDL.Lock()
		if attempt > 1 {
			d.Message = fmt.Sprintf("连接中断，正在重试 %d/%d（保留已下载进度）", attempt, ownedDownloadAttempts)
			if errors.Is(last, errOwnedSlow) {
				d.Message = "持续低速，正在切换文件线路（保留已下载进度）"
			}
		}
		d.Route, d.RouteReason = "", ""
		boothDL.speed = 0
		boothDL.Unlock()
		if attempt > 1 {
			timer := time.NewTimer(ownedRetryDelay * time.Duration(1<<uint(attempt-2)))
			select {
			case <-ctx.Done():
				timer.Stop()
				return ownedTransfer{}, ctx.Err()
			case <-timer.C:
			}
		}
		trace := &ownedRouteTrace{slow: errors.Is(last, errOwnedSlow)}
		result, err := lib.ownedTransferAttempt(ctx, d, root, dest, dir, fileRoute, trace, !switchedSlow && attempt < ownedDownloadAttempts)
		if err == nil {
			return result, nil
		}
		last = err
		if errors.Is(err, errOwnedSlow) {
			switchedSlow = true // 一份文件最多因低速换线一次，避免两边都慢时反复中断。
		}
		var temporary *ownedTemporaryError
		if !errors.As(err, &temporary) {
			return ownedTransfer{}, err
		}
		fileRoute = ""
		if trace.canSwitch && trace.route == "proxy" {
			fileRoute = "direct"
		} else if trace.canSwitch && trace.route == "direct" {
			fileRoute = "proxy"
		}
	}
	return ownedTransfer{}, fmt.Errorf("下载连接中断，已尝试 %d 次；临时进度已保留，点“重试”继续（%v）", ownedDownloadAttempts, last)
}

func (lib *library) ownedTransferAttempt(parent context.Context, d *boothDownload, root, dest, dir, fileRoute string, trace *ownedRouteTrace, watchSlow bool) (ownedTransfer, error) {
	part, metaPath := filepath.Join(dir, "data.part"), filepath.Join(dir, "meta.json")
	var meta ownedPartialMeta
	for _, file := range []string{part, metaPath} {
		if st, err := os.Lstat(file); err == nil && !st.Mode().IsRegular() {
			return ownedTransfer{}, errors.New("BOOTH 临时下载数据不是普通文件")
		}
	}
	var offset int64
	if raw, err := os.ReadFile(metaPath); err == nil && json.Unmarshal(raw, &meta) == nil && meta.Validator != "" && meta.Size > 0 {
		if st, err := os.Stat(part); err == nil && st.Size() > 0 && st.Size() < meta.Size {
			offset = st.Size()
		}
	}
	boothWait()
	ctx, cancel := context.WithCancelCause(parent)
	timer := time.AfterFunc(ownedDownloadIdle, func() { cancel(errOwnedIdle) })
	defer func() { timer.Stop(); cancel(nil) }()
	link := ownedDownloadBase + "/downloadables/" + d.File
	if d.Variant != "" {
		link += "?variation_id=" + d.Variant
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return ownedTransfer{}, err
	}
	req.Header.Set("User-Agent", boothUserAgent)
	req.Header.Set("Cookie", boothSessionName+"="+lib.boothAccount(d.User).Cookie)
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		req.Header.Set("If-Range", meta.Validator)
	}
	res, err := ownedClient(fileRoute, trace).Do(req)
	if err != nil {
		if parent.Err() != nil {
			return ownedTransfer{}, parent.Err()
		}
		// url.Error 包含可能带签名的下载地址，不放进页面或日志。
		if errors.Is(context.Cause(ctx), errOwnedIdle) {
			err = errOwnedIdle
		} else if uerr, ok := err.(*url.Error); ok {
			err = uerr.Err
		}
		return ownedTransfer{}, &ownedTemporaryError{err}
	}
	defer res.Body.Close()
	if res.Request != nil && strings.Contains(res.Request.URL.Path, "sign_in") || res.StatusCode == http.StatusUnauthorized {
		return ownedTransfer{}, errBoothLoggedOut
	}
	if res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone {
		return ownedTransfer{}, errors.New("这个文件在 BOOTH 上已经没有了（作者删除或更新了文件），请重新读取已购列表")
	}
	if res.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 {
		os.Remove(metaPath) // 下次从头读，不能凭 416 把不完整文件当完成
		return ownedTransfer{}, &ownedTemporaryError{errors.New("续传位置已失效，正在重新下载")}
	}
	if res.StatusCode >= 500 && res.StatusCode <= 504 {
		return ownedTransfer{}, &ownedTemporaryError{fmt.Errorf("文件服务器暂时不可用（HTTP %d）", res.StatusCode)}
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		return ownedTransfer{}, statusError(res.StatusCode)
	}
	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		if res.Request != nil && res.Request.URL.Host == req.URL.Host {
			return ownedTransfer{}, errBoothLoggedOut
		}
		return ownedTransfer{}, errors.New("文件服务器返回了网页，未收到可下载文件")
	}
	if res.Uncompressed || res.Header.Get("Content-Encoding") != "" && res.Header.Get("Content-Encoding") != "identity" {
		return ownedTransfer{}, errors.New("文件服务器返回了不支持续传的压缩编码")
	}
	name := d.Name
	if _, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
		name = params["filename"]
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if !utf8.ValidString(name) || uploadAllowed(name, true) != nil {
		name = filepath.Base(strings.ReplaceAll(d.Name, "\\", "/"))
	}
	if err := uploadAllowed(name, true); err != nil {
		return ownedTransfer{}, fmt.Errorf("文件名不能存：%v", err)
	}
	size := res.ContentLength
	validator := ownedValidator(res.Header)
	if res.StatusCode == http.StatusPartialContent {
		start, end, total, ok := ownedRange(res.Header.Get("Content-Range"))
		if !ok || offset == 0 || start != offset || total != meta.Size || name != meta.Name || validator != meta.Validator || (res.ContentLength >= 0 && res.ContentLength != end-start+1) {
			os.Remove(metaPath)
			return ownedTransfer{}, &ownedTemporaryError{errors.New("服务器续传校验不一致，正在从头重试")}
		}
		size = total
	} else {
		offset = 0 // 服务器忽略 Range 或文件已变，必须覆盖临时数据，绝不能接在旧内容后面
	}
	if st, err := os.Stat(filepath.Join(dest, name)); !d.Changed && err == nil && st.Mode().IsRegular() && size >= 0 && st.Size() == size {
		return ownedTransfer{name: name, size: size, skipped: true}, nil
	}
	if free, ok := freeBytes(root); ok && size > offset && free < uint64(size-offset)+(512<<20) {
		return ownedTransfer{}, fmt.Errorf("存储空间不够：还剩 %s，尚需下载 %s", formatBytes(int64(free)), formatBytes(size-offset))
	}
	flags := os.O_WRONLY | os.O_CREATE
	if offset == 0 {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(part, flags, 0o600)
	if err != nil {
		return ownedTransfer{}, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return ownedTransfer{}, err
	}
	if err := writeJSONAtomic(metaPath, ownedPartialMeta{name, size, validator}); err != nil {
		return ownedTransfer{}, err
	}
	boothDL.Lock()
	d.Size, d.Got, d.Updated = size, offset, time.Now().UnixMilli()
	d.Route, d.RouteReason = trace.route, trace.reason
	if trace.slow && d.RouteReason == "retry" {
		d.RouteReason = "slow"
	}
	if offset > 0 {
		d.Message = "正在从 " + formatBytes(offset) + " 继续下载"
	} else {
		d.Message = ""
	}
	boothDL.Unlock()
	var reader io.Reader = ownedIdleReader{res.Body, timer}
	if watchSlow && trace.canSwitch && validator != "" && size-offset > 1<<20 {
		reader = &ownedSpeedReader{r: reader, start: time.Now().Add(ownedSlowWarmup), remaining: size - offset}
	}
	got, err := copyCounting(ctx, f, reader, d, offset)
	if closeErr := f.Close(); closeErr != nil {
		return ownedTransfer{}, closeErr
	}
	if parent.Err() != nil {
		return ownedTransfer{}, parent.Err()
	}
	if errors.Is(context.Cause(ctx), errOwnedIdle) {
		err = errOwnedIdle
	}
	if err == nil && size >= 0 && got != size {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		var disk *os.PathError
		if errors.As(err, &disk) || errors.Is(err, io.ErrShortWrite) {
			return ownedTransfer{}, err
		}
		return ownedTransfer{}, &ownedTemporaryError{err}
	}
	return ownedTransfer{name: name, part: part, size: got}, nil
}
