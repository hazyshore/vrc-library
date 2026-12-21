package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ownedTransferFixture(t *testing.T) (*library, *boothDownload) {
	t.Helper()
	oldDelay, oldIdle, oldInterval := ownedRetryDelay, ownedDownloadIdle, boothInterval
	oldFill, oldRescan, oldBase := ownedFill, ownedRescan, ownedDownloadBase
	oldWarmup, oldWindow, oldRate := ownedSlowWarmup, ownedSlowWindow, ownedSlowRate
	ownedRetryDelay, boothInterval = 0, 0
	ownedFill, ownedRescan = func(*library, []*Item) {}, func(*library) {}
	resetOwnedState()
	t.Cleanup(func() {
		ownedRetryDelay, ownedDownloadIdle, boothInterval = oldDelay, oldIdle, oldInterval
		ownedFill, ownedRescan, ownedDownloadBase = oldFill, oldRescan, oldBase
		ownedSlowWarmup, ownedSlowWindow, ownedSlowRate = oldWarmup, oldWindow, oldRate
		resetOwnedState()
	})
	root := t.TempDir()
	touch(t, root, "Incoming/Existing.zip")
	lib := newTestLibrary(t, root)
	if err := lib.setBoothAccount("boss", func(a *boothAccount) { a.Cookie, a.Target = strings.Repeat("private-cookie", 3), "0/Incoming" }); err != nil {
		t.Fatal(err)
	}
	return lib, &boothDownload{User: "boss", File: "8001", Booth: "777", Target: "0/Incoming", Name: "Suit.zip", Title: "Test Suit"}
}

func TestOwnedDownloadResumeAfterEOF(t *testing.T) {
	for _, mode := range []string{"resume", "ignore-range", "changed-etag", "changed-206", "wrong-range", "no-validator", "weak-etag", "range-416"} {
		t.Run(mode, func(t *testing.T) {
			lib, d := ownedTransferFixture(t)
			data := strings.Repeat("PK-new-data-", 6000)
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := hits.Add(1)
				w.Header().Set("Content-Type", "application/zip")
				if mode != "no-validator" {
					w.Header().Set("ETag", `"same"`)
				}
				if mode == "weak-etag" {
					w.Header().Set("ETag", `W/"same"`)
				}
				if mode == "changed-206" && n > 1 {
					w.Header().Set("ETag", `"new"`)
				}
				if n == 1 {
					w.Header().Set("Content-Length", strconv.Itoa(len(data)))
					if strings.HasPrefix(mode, "changed") {
						io.WriteString(w, strings.Repeat("old-", 32))
					} else {
						io.WriteString(w, data[:128])
					}
					return // 比 Content-Length 少：真实 HTTP 连接提前关闭
				}
				start := 0
				if r.Header.Get("Range") != "" {
					if r.Header.Get("If-Range") != `"same"` || mode == "no-validator" || mode == "weak-etag" {
						t.Error("不能使用弱校验器续传")
					}
					fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
					if mode == "range-416" {
						w.WriteHeader(416)
						return
					}
					if mode == "resume" || mode == "wrong-range" || mode == "changed-206" {
						if mode == "wrong-range" {
							start++ // 不能把偏移错的 206 拼进去
						}
						w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
						w.Header().Set("Content-Length", strconv.Itoa(len(data)-start))
						w.WriteHeader(206)
					} else {
						start = 0 // 服务器忽略 Range/文件变更时返回完整 200
					}
				}
				io.WriteString(w, data[start:])
			}))
			defer srv.Close()
			ownedDownloadBase = srv.URL
			path, size, skipped, err := lib.downloadOwnedFile(context.Background(), d)
			if err != nil || skipped || size != int64(len(data)) || d.Got != size || hits.Load() < 2 {
				t.Fatalf("应自动恢复，不能把半文件报成功：%s %d %v %v %+v", path, size, skipped, err, d)
			}
			got, err := os.ReadFile(filepath.Join(lib.roots[0], filepath.FromSlash(strings.TrimPrefix(path, "0/"))))
			if err != nil || string(got) != data {
				t.Fatalf("续传不能重复/混合/跳过字节：%v len=%d", err, len(got))
			}
			if _, err := os.Stat(ownedPartialDir(lib.roots[0], d)); !os.IsNotExist(err) {
				t.Fatal("成功后应移走临时文件并清理元数据")
			}
		})
	}
}

func TestOwnedDownloadTemporaryHTMLAndUnknownSize(t *testing.T) {
	for _, mode := range []string{"html-503", "login-401", "missing-404", "unknown-size", "slow-progress"} {
		t.Run(mode, func(t *testing.T) {
			lib, d := ownedTransferFixture(t)
			ownedDownloadIdle = 150 * time.Millisecond
			data := strings.Repeat("PK", 100)
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := hits.Add(1)
				switch mode {
				case "html-503":
					if n == 1 {
						w.Header().Set("Content-Type", "text/html")
						http.Error(w, "<html>temporary error</html>", 503)
						return
					}
				case "login-401":
					http.Error(w, "login required", 401)
					return
				case "missing-404":
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/zip")
				if mode == "unknown-size" || mode == "slow-progress" {
					w.WriteHeader(200)
					w.(http.Flusher).Flush() // chunked：总大小未知
				}
				if mode == "slow-progress" {
					for range 6 {
						io.WriteString(w, data)
						w.(http.Flusher).Flush()
						time.Sleep(50 * time.Millisecond)
					}
				} else {
					io.WriteString(w, data)
				}
			}))
			defer srv.Close()
			ownedDownloadBase = srv.URL
			if mode == "unknown-size" {
				touch(t, lib.roots[0], "Incoming/Test Suit/Suit.zip")
			}
			_, got, skipped, err := lib.downloadOwnedFile(context.Background(), d)
			switch mode {
			case "login-401", "missing-404":
				if err == nil || hits.Load() != 1 {
					t.Fatalf("永久失败不能循环撞：%v %d", err, hits.Load())
				}
			default:
				want := int64(len(data))
				if mode == "slow-progress" {
					want *= 6
				}
				if err != nil || skipped || got != want {
					t.Fatalf("5xx 应重试；未知大小不应跳过；持续传输不设总超时：%v %v %d", err, skipped, got)
				}
			}
		})
	}
}

func TestOwnedDownloadKeepsProgressForManualRetry(t *testing.T) {
	lib, d := ownedTransferFixture(t)
	data := strings.Repeat("PK-suit-", 1024)
	var recover atomic.Bool
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		start := 0
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
		w.Header().Set("ETag", `"same"`)
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)-start))
		if start > 0 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
			w.WriteHeader(206)
		}
		if recover.Load() {
			io.WriteString(w, data[start:])
		} else {
			io.WriteString(w, data[start:start+16])
		}
	}))
	defer srv.Close()
	ownedDownloadBase = srv.URL
	_, _, _, err := lib.downloadOwnedFile(context.Background(), d)
	if err == nil || hits.Load() != ownedDownloadAttempts || d.Got != 64 || !strings.Contains(err.Error(), "进度已保留") {
		t.Fatalf("有限重试后应保留进度：%v %+v hits=%d", err, d, hits.Load())
	}
	if len(lib.settings.BoothBinds) != 0 || fileExistsPath(filepath.Join(lib.roots[0], "Incoming", "Test Suit", "Suit.zip")) {
		t.Fatal("半成品不能入库或绑定")
	}
	lib.cleanStaleUploads()
	if st, err := os.Stat(filepath.Join(ownedPartialDir(lib.roots[0], d), "data.part")); err != nil || st.Size() != 64 {
		t.Fatal("网页上传清理不能删除下载进度")
	}
	other := *d
	other.User = "member"
	if ownedPartialDir(lib.roots[0], d) == ownedPartialDir(lib.roots[0], &other) {
		t.Fatal("不同账号不能共用进度")
	}
	recover.Store(true)
	if _, _, _, err := lib.downloadOwnedFile(context.Background(), d); err != nil || hits.Load() != ownedDownloadAttempts+1 {
		t.Fatalf("手动重试应从上次进度继续：%v", err)
	}
}

func TestOwnedDownloadIdleAndStop(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			lib, d := ownedTransferFixture(t)
			ownedDownloadIdle = 150 * time.Millisecond
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/zip")
				w.Header().Set("Content-Length", "100")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer srv.Close()
			ownedDownloadBase = srv.URL
			ctx := context.Background()
			if stop {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 75*time.Millisecond)
				defer cancel()
			}
			_, _, _, err := lib.downloadOwnedFile(ctx, d)
			if err == nil || stop && hits.Load() != 1 || !stop && hits.Load() != ownedDownloadAttempts {
				t.Fatalf("无数据不能一直挂着，用户停止不能重试：%v hits=%d", err, hits.Load())
			}
		})
	}
}

func TestOwnedDownloadFileRouteAndCookie(t *testing.T) {
	lib, d := ownedTransferFixture(t)
	data := []byte(strings.Repeat("PK-file-", 1024))
	var directHits, proxyHits atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		if r.Header.Get("Cookie") != "" {
			t.Error("文件服务器不能收到 BOOTH Cookie")
		}
		w.Header().Set("ETag", `"same"`)
		http.ServeContent(w, r, "Suit.zip", time.Time{}, bytes.NewReader(data))
	}))
	defer cdn.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") == "" {
			t.Error("登录入口需保留自己的 Cookie")
		}
		http.Redirect(w, r, cdn.URL+"/file", 302)
	}))
	defer origin.Close()
	direct := newDirectTransport()
	defer direct.CloseIdleConnections()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host == strings.TrimPrefix(cdn.URL, "http://") {
			proxyHits.Add(1)
			if r.Header.Get("Cookie") != "" {
				t.Error("代理的 CDN 请求不能收到登录 Cookie")
			}
			w.Header().Set("ETag", `"same"`)
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data[:128])
			return
		}
		clone := r.Clone(r.Context())
		clone.RequestURI = ""
		res, err := direct.RoundTrip(clone)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer res.Body.Close()
		for key, values := range res.Header {
			w.Header()[key] = values
		}
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
	}))
	defer proxy.Close()
	previousNet, previousClient := boothNet, boothDownloadClient
	u, _ := url.Parse(proxy.URL)
	p := &proxyFallback{direct: direct}
	p.set(u)
	boothNet, boothDownloadClient = p, &http.Client{Transport: p}
	defer func() { p.via.CloseIdleConnections(); boothNet, boothDownloadClient = previousNet, previousClient }()
	ownedDownloadBase = origin.URL
	if _, _, _, err := lib.downloadOwnedFile(context.Background(), d); err != nil || proxyHits.Load() != 1 || directHits.Load() != 1 {
		t.Fatalf("代理中途断线后应只对文件服务器尝试直连：%v proxy=%d direct=%d", err, proxyHits.Load(), directHits.Load())
	}
	if p.state()["proxy"] != proxy.URL {
		t.Fatal("不能修改全局代理配置")
	}
	if d.Route != "direct" || d.RouteReason != "retry" {
		t.Fatal("应说明代理断线后重试直连", d.Route, d.RouteReason)
	}
}

func TestOwnedManagedRedirectAndImageCooldown(t *testing.T) {
	old, client, base := boothNet, boothDownloadClient, ownedDownloadBase
	defer func() { boothNet, boothDownloadClient, ownedDownloadBase = old, client, base }()
	ownedDownloadBase = "https://booth.pm"
	var proxy, direct []string
	response := func(req *http.Request, code int) *http.Response {
		return &http.Response{StatusCode: code, Header: make(http.Header), Request: req, Body: http.NoBody}
	}
	managed := &proxyFallback{via: newDirectTransport(), direct: newDirectTransport()}
	managed.via.RegisterProtocol("https", sourceRoundTrip(func(req *http.Request) (*http.Response, error) {
		host := req.URL.Hostname()
		proxy = append(proxy, host)
		switch host {
		case "booth.pximg.net":
			return response(req, 502), nil
		case "booth.pm":
			res := response(req, 302)
			res.Header.Set("Location", "https://cdn.example.org/file?signature=temporary")
			return res, nil
		case "cdn.example.org":
			if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
				t.Fatal("文件跳转不能携带账号凭据")
			}
		default:
			t.Fatal(host)
		}
		return response(req, 200), nil
	}))
	managed.direct.RegisterProtocol("https", sourceRoundTrip(func(req *http.Request) (*http.Response, error) {
		direct = append(direct, req.URL.Hostname())
		return response(req, 200), nil
	}))
	boothNet = &proxyFallback{managed: managed}
	boothNet.managedOn.Store(true)
	boothDownloadClient = &http.Client{Transport: boothNet}
	for _, want := range []string{"fallback", "cooldown"} {
		req := httptest.NewRequest("GET", "https://booth.pximg.net/cover.jpg", nil)
		var reason string
		if _, err := managed.roundTrip(req, func(_, why string) { reason = why }); err != nil || reason != want {
			t.Fatal(reason, err)
		}
	}
	trace := &ownedRouteTrace{}
	req, _ := http.NewRequest("GET", ownedDownloadBase+"/downloadables/1234", nil)
	req.Header.Set("Cookie", "test=demo")
	req.Header.Set("Authorization", "test")
	res, err := ownedClient("", trace).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if strings.Join(proxy, ",") != "booth.pximg.net,booth.pm,cdn.example.org" || len(direct) != 2 || trace.route != "proxy" || trace.reason != "" {
		t.Fatal(proxy, direct, trace)
	}
	if boothNet.forRequest(res.Request) != boothNet {
		t.Fatal("下载之外的请求不应走这个节点")
	}
}

func TestOwnedDownloadSustainedSlowRoute(t *testing.T) {
	for _, mode := range []string{"proxy-slow", "direct-slow", "both-slow", "no-validator", "fast", "healthy-stream", "small", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			lib, d := ownedTransferFixture(t)
			ownedSlowWarmup, ownedSlowWindow, ownedSlowRate = 10*time.Millisecond, 40*time.Millisecond, 1<<30
			data := []byte(strings.Repeat("PK-slow-route-", 350000))
			if mode == "fast" || mode == "healthy-stream" {
				ownedSlowRate = 64 << 10
			}
			if mode == "small" {
				data = data[:512<<10]
			}
			var proxyHits, directHits, rangeHits atomic.Int32
			serve := func(w http.ResponseWriter, r *http.Request, slow bool) {
				if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Error("CDN 不应收到登录凭据")
				}
				if mode != "no-validator" {
					w.Header().Set("ETag", `"same"`)
				}
				w.Header().Set("Content-Type", "application/zip")
				start := 0
				if r.Header.Get("Range") != "" {
					rangeHits.Add(1)
					fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start)
					if start == 0 || r.Header.Get("If-Range") != `"same"` {
						t.Error("切线必须保留偏移及强校验器")
					}
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
				}
				w.Header().Set("Content-Length", strconv.Itoa(len(data)-start))
				if start > 0 {
					w.WriteHeader(206)
				}
				if !slow {
					w.Write(data[start:])
					return
				}
				for pos := start; pos < len(data); {
					end := min(pos+64<<10, len(data))
					if _, err := w.Write(data[pos:end]); err != nil {
						return
					}
					w.(http.Flusher).Flush()
					pos = end
					select {
					case <-r.Context().Done():
						return
					case <-time.After(5 * time.Millisecond):
					}
				}
			}
			cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				directHits.Add(1)
				serve(w, r, mode == "direct-slow" || mode == "both-slow")
			}))
			defer cdn.Close()
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Cookie") == "" {
					t.Error("BOOTH 登录入口仍需 Cookie")
				}
				http.Redirect(w, r, cdn.URL+"/file", 302)
			}))
			defer origin.Close()
			direct := newDirectTransport()
			defer direct.CloseIdleConnections()
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Host == strings.TrimPrefix(cdn.URL, "http://") {
					n := proxyHits.Add(1)
					if mode == "direct-slow" && n == 1 {
						w.WriteHeader(502) // 实际落到直连；不能仅按“配置了代理”推断路线。
						return
					}
					serve(w, r, mode != "direct-slow" && mode != "fast")
					return
				}
				clone := r.Clone(r.Context())
				clone.RequestURI = ""
				res, err := direct.RoundTrip(clone)
				if err != nil {
					w.WriteHeader(502)
					return
				}
				defer res.Body.Close()
				for k, values := range res.Header {
					w.Header()[k] = values
				}
				w.WriteHeader(res.StatusCode)
				io.Copy(w, res.Body)
			}))
			defer proxy.Close()
			oldNet, oldClient := boothNet, boothDownloadClient
			u, _ := url.Parse(proxy.URL)
			p := &proxyFallback{direct: direct}
			p.set(u)
			boothNet, boothDownloadClient = p, &http.Client{Transport: p}
			defer func() { p.via.CloseIdleConnections(); boothNet, boothDownloadClient = oldNet, oldClient }()
			ownedDownloadBase = origin.URL
			ctx := context.Background()
			if mode == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 25*time.Millisecond)
				defer cancel()
			}
			path, _, _, err := lib.downloadOwnedFile(ctx, d)
			if mode == "cancel" {
				if err == nil || proxyHits.Load() != 1 || directHits.Load() != 0 {
					t.Fatalf("主动停止不能换线重试：%v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(lib.roots[0], filepath.FromSlash(strings.TrimPrefix(path, "0/"))))
			if err != nil || !bytes.Equal(got, data) {
				t.Fatal("换线后必须完整一致，不能混合/遗漏字节", err)
			}
			wantProxy, wantDirect, wantRange, wantRoute := int32(1), int32(1), int32(1), "direct"
			if mode == "direct-slow" {
				wantProxy, wantRoute = 2, "proxy"
			}
			if mode == "no-validator" || mode == "fast" || mode == "healthy-stream" || mode == "small" {
				wantDirect, wantRange, wantRoute = 0, 0, "proxy"
			}
			if proxyHits.Load() != wantProxy || directHits.Load() != wantDirect || rangeHits.Load() != wantRange || d.Route != wantRoute {
				t.Fatalf("低速仅换一次、直连慢能换回代理、安全续传及真实路线：proxy=%d direct=%d ranges=%d route=%s", proxyHits.Load(), directHits.Load(), rangeHits.Load(), d.Route)
			}
			if (wantRange == 1) != (d.RouteReason == "slow") {
				t.Fatal("低速换线原因不符", mode, d.RouteReason)
			}
			if p.state()["proxy"] != proxy.URL {
				t.Fatal("不能更改全局代理配置")
			}
		})
	}
}
