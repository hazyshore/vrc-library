package main

import (
	"context"
	"log"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const connectionPageURL = homeURL + "connection"

// 旧服务端在错误的入口路径上只返回一行纯文本。让用户能直接改地址或切换库。
const recoverLoginEntry = `if (location.hash.startsWith('#vrc-desktop') &&
  document.contentType === 'text/plain' && document.body?.textContent.trim() === '请先登录') {
  location.replace('http://wails.localhost/?switch=1&entry=login');
}`

type desktopConnection struct {
	mu     sync.Mutex
	window interface{ Invoke(func()) }
	view   *edge.Chromium
	issue  connectionIssue
}

type connectionIssue struct {
	Server string `json:"server"`
	Retry  string `json:"retry"`
	Reason string `json:"reason"`
}

// Wails v2 passes its Windows frontend in the runtime context, but doesn't expose its
// navigation callbacks. Keep the two private field reads here and retain Wails' handler.
func windowsFrontendField(ctx context.Context, name string) any {
	frontend := reflect.ValueOf(ctx.Value("frontend"))
	if frontend.Kind() != reflect.Pointer || frontend.IsNil() || frontend.Elem().Kind() != reflect.Struct {
		return nil
	}
	field := frontend.Elem().FieldByName(name)
	if !field.IsValid() || !field.CanAddr() {
		return nil
	}
	return reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface()
}

func (a *desktopApp) installConnectionRecovery(ctx context.Context) {
	window, windowOK := windowsFrontendField(ctx, "mainWindow").(interface{ Invoke(func()) })
	view, viewOK := windowsFrontendField(ctx, "chromium").(*edge.Chromium)
	if !windowOK || !viewOK || view == nil {
		log.Print("无法接入 WebView2 连接恢复")
		return
	}
	window.Invoke(func() {
		downloads := &downloadHost{app: a, window: window, view: view}
		previous := view.NavigationCompletedCallback
		view.NavigationCompletedCallback = func(sender *edge.ICoreWebView2, args *edge.ICoreWebView2NavigationCompletedEventArgs) {
			if previous != nil {
				previous(sender, args)
			}
			connected, reason := navigationConnectionStatus(args)
			if !connected && reason == "" {
				return
			}
			source, err := sender.GetSource()
			if connected && err == nil {
				downloads.attach(sender, source)
			}
			issue := a.libraryConnectionIssue(source, reason)
			if err != nil || issue.Retry == "" {
				return
			}
			a.connection.mu.Lock()
			if connected {
				a.connection.issue = connectionIssue{}
			} else {
				a.connection.issue = issue
			}
			a.connection.mu.Unlock()
			if !connected {
				log.Printf("素材库连接失败，打开本地恢复页：%s", reason)
				if err := sender.Navigate(connectionPageURL); err != nil {
					log.Printf("打开本地连接恢复页失败：%v", err)
				}
			}
		}
		a.connection.mu.Lock()
		a.connection.window, a.connection.view = window, view
		a.connection.mu.Unlock()
	})
}

func (a *desktopApp) navigateDesktop(ctx context.Context, target string) {
	a.connection.mu.Lock()
	window, view := a.connection.window, a.connection.view
	a.connection.mu.Unlock()
	if view != nil {
		window.Invoke(func() {
			if controller := view.GetController(); controller != nil {
				if webview, err := controller.GetCoreWebView2(); err == nil {
					defer webview.Release()
					if err := webview.Navigate(target); err == nil {
						return
					}
				}
			}
			view.Eval("location.href = " + jsString(target))
		})
		return
	}
	wailsruntime.WindowExecJS(ctx, "location.href = "+jsString(target))
}

func navigationConnectionStatus(args *edge.ICoreWebView2NavigationCompletedEventArgs) (bool, string) {
	if args == nil {
		return false, ""
	}
	// ICoreWebView2NavigationCompletedEventArgs (IUnknown, IsSuccess, WebErrorStatus).
	// go-webview2 v1.0.22 has the slots but doesn't expose these two COM getters.
	type completedVtbl struct {
		queryInterface, addRef, release uintptr
		isSuccess, webErrorStatus       uintptr
	}
	vtable := *(**completedVtbl)(unsafe.Pointer(args))
	var success, status int32
	result, _, _ := syscall.SyscallN(vtable.isSuccess, uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&success)))
	if int32(result) < 0 {
		return false, ""
	}
	if success != 0 {
		return true, ""
	}
	result, _, _ = syscall.SyscallN(vtable.webErrorStatus, uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&status)))
	if int32(result) < 0 {
		return false, ""
	}
	return false, connectionFailureMessage(status)
}

func connectionFailureMessage(status int32) string {
	// COREWEBVIEW2_WEB_ERROR_STATUS. Leave certificate, authentication, and cancellation cases to WebView2.
	switch status {
	case 7:
		return "等待服务器响应超时"
	case 8, 9, 10:
		return "服务器没有返回完整响应"
	case 6, 11, 12, 13:
		return "无法连接到服务器"
	}
	return ""
}

func (a *desktopApp) libraryConnectionIssue(source, reason string) connectionIssue {
	base := a.clipboardLibrary()
	target, err := url.Parse(source)
	if base == nil || err != nil || target.User != nil || !sameLibraryOrigin(base, target) {
		return connectionIssue{}
	}
	root := strings.TrimSuffix(base.EscapedPath(), "/")
	if path := target.EscapedPath(); path != root && !strings.HasPrefix(path, root+"/") {
		return connectionIssue{}
	}
	// Resume a board shortcut if it was the navigation that failed. Other retries start at the library root.
	board := target.Fragment == "vrc-desktop&open=board"
	server := base.String()
	base.Fragment = "vrc-desktop"
	if board {
		base.Fragment += "&open=board"
	}
	return connectionIssue{Server: server, Retry: base.String(), Reason: reason}
}

func sameLibraryOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func (a *desktopApp) currentConnectionIssue(board bool) connectionIssue {
	base := a.clipboardLibrary()
	if base == nil {
		return connectionIssue{}
	}
	a.connection.mu.Lock()
	issue := a.connection.issue
	a.connection.mu.Unlock()
	if !board && issue.Server == base.String() {
		return issue
	}
	if board {
		base.Fragment = "vrc-desktop&open=board"
	}
	return a.libraryConnectionIssue(base.String(), "请检查网络和素材库服务，再试一次")
}
