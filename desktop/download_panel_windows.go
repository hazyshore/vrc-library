package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"log"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

//go:embed download-panel.js
var downloadPanelScript string

type downloadHost struct {
	app       *desktopApp
	view      *edge.Chromium
	window    interface{ Invoke(func()) }
	installed bool
}

type downloadStarting interface {
	start(*edge.ICoreWebView2, *startingArgs) uintptr
}

func init() {
	combridge.RegisterVTable[combridge.IUnknown, downloadStarting]("{EFEDC989-C396-41CA-83F7-07F845A55724}", func(this uintptr, sender *edge.ICoreWebView2, args *startingArgs) uintptr {
		return combridge.Resolve[downloadStarting](this).start(sender, args)
	})
}

func (h *downloadHost) libraryOrigin(source string) string {
	base := h.app.clipboardLibrary()
	u, err := url.Parse(source)
	if err != nil || base == nil || !sameLibraryOrigin(u, base) {
		return ""
	}
	root := strings.TrimRight(base.Path, "/")
	if u.Path != root && u.Path != root+"/" && u.Path != root+"/index.html" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (h *downloadHost) attach(sender *edge.ICoreWebView2, source string) {
	origin := h.libraryOrigin(source)
	if origin == "" {
		return
	}
	if !h.app.inboxFrame.Load() {
		h.app.inboxFrame.Store(enableInboxFrameRequests(sender))
	}
	if !h.installed {
		var core *combridge.IUnknownImpl
		iid, _ := windows.GUIDFromString("{20d02d59-6df2-42dc-bd06-f98a694b1302}")
		if combridge.IUnknownFromPointer(unsafe.Pointer(sender)).QueryInterface(&iid, &core) != nil {
			return
		}
		defer core.Release()
		callback := combridge.New[downloadStarting](h)
		defer callback.Close()
		var token int64
		vtbl := *(**struct {
			combridge.IUnknownVtbl
			baseMethods                        [58]uintptr // ICoreWebView2
			version2                           [7]uintptr
			version3                           [5]uintptr
			addFrame, removeFrame, addDownload uintptr
		})(unsafe.Pointer(core))
		hr, _, _ := syscall.SyscallN(vtbl.addDownload, uintptr(unsafe.Pointer(core)), callback.Ref(), uintptr(unsafe.Pointer(&token)))
		if int32(hr) < 0 {
			log.Printf("注册下载面板失败：0x%x", hr)
			return
		}
		h.installed = true
	}
	h.view.Eval("if(location.origin===" + jsString(origin) + "){" + h.app.toolScript(downloadPanelScript) + "}")
}

// Wails v2 uses the older, top-document-only request filter. Register only the
// trusted inbox endpoint for requests initiated by the embedded settings frame.
func enableInboxFrameRequests(sender *edge.ICoreWebView2) bool {
	var core *combridge.IUnknownImpl
	iid, _ := windows.GUIDFromString("{DB75DFC7-A857-4632-A398-6969DDE26C0A}")
	if combridge.IUnknownFromPointer(unsafe.Pointer(sender)).QueryInterface(&iid, &core) != nil {
		return false
	}
	defer core.Release()
	// WebView2.h: ICoreWebView2_22Vtbl inherits 123 entries through _21.
	vtbl := *(**struct {
		inherited [123]uintptr
		addFilter uintptr
	})(unsafe.Pointer(core))
	path, _ := windows.UTF16PtrFromString(homeURL + "api/inbox")
	hr, _, _ := syscall.SyscallN(vtbl.addFilter, uintptr(unsafe.Pointer(core)), uintptr(unsafe.Pointer(path)), 0, 1) // ALL contexts, DOCUMENT sources
	return int32(hr) >= 0
}

func (h *downloadHost) start(sender *edge.ICoreWebView2, args *startingArgs) uintptr {
	source, err := sender.GetSource()
	origin := h.libraryOrigin(source)
	if err != nil || origin == "" {
		return 0
	}
	path := downloadPath(args.vtbl.getPath, unsafe.Pointer(args))
	if path == "" {
		return 0
	}
	var op *downloadOperation
	hr, _, _ := syscall.SyscallN(args.vtbl.operation, uintptr(unsafe.Pointer(args)), uintptr(unsafe.Pointer(&op)))
	if int32(hr) < 0 || op == nil {
		return 0
	}
	hr, _, _ = syscall.SyscallN(args.vtbl.handled, uintptr(unsafe.Pointer(args)), 1)
	if int32(hr) < 0 {
		op.vtbl.Release(unsafe.Pointer(op))
		return 0
	}
	ctx, stop := context.WithCancel(context.Background())
	job := &saveDownload{origin: origin, started: time.Now(), stop: stop, webview: true, state: saveDownloadState{ID: rand.Text(), Name: filepath.Base(path), Phase: "running"}}
	d := &h.app.downloads
	d.mu.Lock()
	if d.jobs == nil {
		d.jobs = make(map[string]*saveDownload)
	}
	d.jobs[job.state.ID] = job
	d.mu.Unlock()
	var update func()
	update = func() {
		if ctx.Err() != nil {
			syscall.SyscallN(op.vtbl.cancel, uintptr(unsafe.Pointer(op)))
		}
		var phase, reason int32
		var done, total int64
		stateHR := op.read(op.vtbl.state, unsafe.Pointer(&phase))
		op.read(op.vtbl.received, unsafe.Pointer(&done))
		op.read(op.vtbl.total, unsafe.Pointer(&total))
		d.mu.Lock()
		job.state.Done, job.state.Total = done, total
		finished := stateHR < 0 || phase != 0
		if finished {
			job.finished = time.Now()
			switch {
			case stateHR >= 0 && phase == 2:
				job.state.Phase = "done"
				job.path = path
				if actual := downloadPath(op.vtbl.getPath, unsafe.Pointer(op)); actual != "" {
					job.path = actual
					job.state.Name = filepath.Base(actual)
				}
			default:
				op.read(op.vtbl.reason, unsafe.Pointer(&reason))
				if reason == 26 /* USER_CANCELED */ {
					job.state.Phase = "canceled"
				} else {
					job.state.Phase = "error"
					job.state.Error = "下载中断，请重新下载"
				}
			}
		}
		completedPath := job.path
		d.mu.Unlock()
		if finished {
			if completedPath != "" {
				go h.app.inbox.excludeExport(completedPath)
			}
			stop()
			op.vtbl.Release(unsafe.Pointer(op))
			return
		}
		time.AfterFunc(450*time.Millisecond, func() { h.window.Invoke(update) })
	}
	update()
	h.app.notifyDownload(origin)
	return 0
}

func (a *desktopApp) notifyDownload(origin string) {
	if a.ctx != nil {
		runtime.WindowExecJS(a.ctx, "if(location.origin==="+jsString(origin)+"){window.dispatchEvent(new Event('vrc-download-start'))}")
	}
}

func (a *desktopApp) handleDownloadList(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if !a.libraryOrigins()[origin] {
		writeJSON(w, 403, map[string]string{"error": "请从当前素材库打开下载列表"})
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("action") == "folder" {
		dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
		if err == nil {
			cmd := exec.Command("explorer.exe", dir)
			err = cmd.Start()
			if err == nil {
				_ = cmd.Process.Release()
			}
		}
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "无法打开下载文件夹"})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	d := &a.downloads
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.Method == http.MethodPost {
		switch r.URL.Query().Get("action") {
		case "clear":
			for _, j := range d.jobs {
				if j.origin == origin && !j.finished.IsZero() {
					j.hidden = true
				}
			}
		case "cancel":
			if j := d.jobs[r.URL.Query().Get("id")]; j != nil && j.origin == origin && j.finished.IsZero() {
				j.stop()
			}
		case "locate":
			j := d.jobs[r.URL.Query().Get("id")]
			if j == nil || j.origin != origin || j.state.Phase != "done" || !filepath.IsAbs(j.path) {
				writeJSON(w, 404, map[string]string{"error": "找不到这条下载记录"})
				return
			}
			cmd := exec.Command("explorer.exe")
			cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + j.path + `"`}
			if err := cmd.Start(); err != nil {
				writeJSON(w, 500, map[string]string{"error": "无法定位文件"})
				return
			}
			_ = cmd.Process.Release()
		default:
			writeJSON(w, 400, map[string]string{"error": "未知操作"})
			return
		}
	} else if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	jobs := make([]*saveDownload, 0)
	for id, j := range d.jobs {
		if !j.finished.IsZero() && time.Since(j.finished) > 10*time.Minute {
			delete(d.jobs, id)
			continue
		}
		if j.origin == origin && !j.hidden {
			jobs = append(jobs, j)
		}
	}
	sort.Slice(jobs, func(i, k int) bool { return jobs[i].started.After(jobs[k].started) })
	states := make([]saveDownloadState, len(jobs))
	for i, j := range jobs {
		states[i] = j.state
	}
	writeJSON(w, 200, states)
}

// WebView2 DownloadStartingEventArgs and DownloadOperation slots up to the
// last method we use. All calls and releases run on WebView2's UI thread.
type startingArgs struct {
	vtbl *struct {
		combridge.IUnknownVtbl
		operation, getCancel, putCancel, getPath, putPath, getHandled, handled uintptr
	}
}
type downloadOperation struct {
	vtbl *struct {
		combridge.IUnknownVtbl
		changeEvents                                                                      [6]uintptr
		uri, disposition, mime, total, received, estimate, getPath, state, reason, cancel uintptr
	}
}

func (op *downloadOperation) read(method uintptr, value unsafe.Pointer) int32 {
	hr, _, _ := syscall.SyscallN(method, uintptr(unsafe.Pointer(op)), uintptr(value))
	return int32(hr)
}
func downloadPath(method uintptr, obj unsafe.Pointer) string {
	var path *uint16
	hr, _, _ := syscall.SyscallN(method, uintptr(obj), uintptr(unsafe.Pointer(&path)))
	if int32(hr) < 0 || path == nil {
		return ""
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path)
}
