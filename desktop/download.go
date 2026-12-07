package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sys/windows"
)

const saveDownloadAPI = "/api/mod/save-download"

type saveDownloads struct {
	mu   sync.Mutex
	jobs map[string]*saveDownload
}

type saveDownload struct {
	state    saveDownloadState
	stop     context.CancelFunc
	finished time.Time
	started  time.Time
	origin   string
	webview  bool
	hidden   bool
	path     string // completed file, used only by Explorer
}

type saveDownloadState struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phase string `json:"phase"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Error string `json:"error,omitempty"`
}

func (a *desktopApp) handleSaveDownload(w http.ResponseWriter, r *http.Request) {
	d := &a.downloads
	id := r.URL.Query().Get("id")
	if r.Method == http.MethodGet {
		if id == "" {
			writeJSON(w, 200, map[string]bool{"supported": true})
			return
		}
		d.mu.Lock()
		var state saveDownloadState
		if job := d.jobs[id]; job != nil {
			state = job.state
		}
		d.mu.Unlock()
		if state.ID == "" {
			writeJSON(w, 404, map[string]string{"error": "下载任务已结束或不存在"})
			return
		}
		writeJSON(w, 200, state)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if id != "" {
		d.mu.Lock()
		if job := d.jobs[id]; job != nil && job.finished.IsZero() {
			job.stop()
		}
		d.mu.Unlock()
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	var body struct{ Base, Ticket, File string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "下载请求内容不对"})
		return
	}
	base, err := a.checkBase(body.Base)
	if err != nil || !ticketFormat.MatchString(body.Ticket) || body.File == "" || strings.ContainsRune(body.File, 0) {
		writeJSON(w, 400, map[string]string{"error": "下载地址或票据无效"})
		return
	}
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DONT_VERIFY)
	if err != nil || dir == "" {
		writeJSON(w, 500, map[string]string{"error": "找不到 Windows 下载文件夹"})
		return
	}
	d.mu.Lock()
	active := 0
	for id, job := range d.jobs {
		if job.finished.IsZero() && !job.webview {
			active++
		} else if !job.finished.IsZero() && time.Since(job.finished) > 10*time.Minute {
			delete(d.jobs, id)
		}
	}
	if active >= 3 {
		d.mu.Unlock()
		writeJSON(w, 409, map[string]string{"error": "已有 3 个文件正在下载，完成或取消一个后再试"})
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	if d.jobs == nil {
		d.jobs = make(map[string]*saveDownload)
	}
	state := saveDownloadState{ID: rand.Text(), Name: savedDownloadName(body.File), Phase: "running"}
	parsed, _ := url.Parse(base)
	job := &saveDownload{state: state, stop: stop, started: time.Now(), origin: parsed.Scheme + "://" + parsed.Host}
	d.jobs[state.ID] = job
	d.mu.Unlock()
	u := base + "desktop-dl/file?" + url.Values{"t": {body.Ticket}, "n": {body.File}}.Encode()
	a.notifyDownload(job.origin)
	go func() {
		d.run(ctx, job, u, dir)
		d.mu.Lock()
		path := job.path
		d.mu.Unlock()
		if path != "" {
			a.inbox.excludeExport(path)
		}
	}()
	writeJSON(w, 200, state)
}

func (d *saveDownloads) run(ctx context.Context, job *saveDownload, u, dir string) {
	defer job.stop()
	name, err := saveDownloadFile(ctx, u, dir, job.state.Name, func(done, total int64) {
		d.mu.Lock()
		job.state.Done, job.state.Total = done, total
		d.mu.Unlock()
	})
	d.mu.Lock()
	defer d.mu.Unlock()
	job.finished = time.Now()
	switch {
	case err == nil:
		job.state.Phase, job.state.Name = "done", name
		job.path = filepath.Join(dir, name)
	case errors.Is(err, context.Canceled):
		job.state.Phase = "canceled"
	default:
		job.state.Phase, job.state.Error = "error", err.Error()
	}
}

func savedDownloadName(file string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, filepath.Base(file))
	name = strings.Trim(name, ". ")
	ext := filepath.Ext(name)
	if len([]rune(ext)) > 16 {
		ext = ""
	}
	stem := []rune(strings.TrimSuffix(name, ext))
	name = string(stem[:min(len(stem), 95)]) + ext
	if name == "" {
		return "素材下载"
	}
	if !filepath.IsLocal(name) {
		return "素材-" + name
	}
	return name
}

var saveDownloadClient = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) >= 5 || r.URL.Scheme != via[0].URL.Scheme || r.URL.Host != via[0].URL.Host {
		return errors.New("下载地址跳转到其他来源")
	}
	return nil
}}

// 后台边读边写，完成后才发布最终文件名。同名文件始终另存。
func saveDownloadFile(ctx context.Context, u, dir, name string, progress func(int64, int64)) (string, error) {
	requestCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(90*time.Second, func() { cancel(errors.New("下载长时间没有收到数据，请重试")) })
	defer idle.Stop()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, u, nil)
	if err != nil {
		return "", errors.New("下载地址无效")
	}
	res, err := saveDownloadClient.Do(req)
	if err != nil {
		if cause := context.Cause(requestCtx); cause != nil {
			return "", cause
		}
		return "", errors.New("无法连接素材库，请重试")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == http.StatusTooManyRequests {
			return "", errors.New("今天的下载额度已用完")
		}
		return "", fmt.Errorf("素材库无法提供文件（HTTP %d）", res.StatusCode)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("无法创建下载文件夹")
	}
	tmp, err := os.CreateTemp(dir, ".vrc-download-*.part")
	if err != nil {
		return "", errors.New("无法在下载文件夹中创建文件")
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	last := time.Time{}
	reader := &countingReader{r: res.Body, tick: func(done int64) {
		idle.Reset(90 * time.Second)
		if time.Since(last) >= 200*time.Millisecond {
			progress(done, res.ContentLength)
			last = time.Now()
		}
	}}
	n, err := io.Copy(tmp, reader)
	if cause := context.Cause(requestCtx); cause != nil {
		return "", cause
	}
	if err != nil || (res.ContentLength >= 0 && n != res.ContentLength) {
		return "", errors.New("下载未完成或写入失败，请重试")
	}
	idle.Stop()
	if err := tmp.Close(); err != nil {
		return "", errors.New("无法保存下载文件")
	}
	// 远程下载保留 Windows 的下载来源标记；不把含票据的网址写进文件。
	host := req.URL.Hostname()
	if !strings.EqualFold(host, "localhost") && !net.ParseIP(host).IsLoopback() {
		_ = os.WriteFile(tmp.Name()+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600)
	}
	progress(n, res.ContentLength)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	from, err := windows.UTF16PtrFromString(tmp.Name())
	if err != nil {
		return "", err
	}
	for i := 0; i < 1000; i++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		dst := name
		if i > 0 {
			dst = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		to, err := windows.UTF16PtrFromString(filepath.Join(dir, dst))
		if err != nil {
			return "", err
		}
		if err = windows.MoveFile(from, to); err == nil {
			return dst, nil
		}
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) && !errors.Is(err, windows.ERROR_FILE_EXISTS) {
			return "", errors.New("无法保存到下载文件夹")
		}
	}
	return "", errors.New("下载文件夹中有太多同名文件")
}
