package main

// 桌面版「用它开始改模」「导入到当前工程」取素材文件用（desktop/modding.go）。
//
// 桌面版窗口里打开的素材库页面有登录 Cookie，但真正下载、解包、交给 Unity 的是桌面程序自己（Go），它没有 Cookie。
// 所以页面先用自己的登录换一张下载票据（POST /api/desktop-ticket {id}），交给桌面程序，桌面程序拿票据来取：
//   GET /desktop-dl/contents?t=&nested=1   列出素材内的 unitypackage，nested=1 时递归列出子包
//   GET /desktop-dl/file?t=&n=&archive=&entry=   按 archive（可重复）和 entry 定向取出一个 unitypackage
// 票据只对这一个素材有效，30 分钟过期，只存摘要；每次用都按票据的账号重新检查下载权限，额度和下载记录照 /raw 一样算。
// 访客不能换票据（桌面版改模要下载原文件）。

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

const (
	desktopDLPath    = "/desktop-dl/"
	desktopTicketTTL = 30 * time.Minute
)

type desktopTicket struct {
	user    string
	item    string
	file    string // 手动下载只授权这一个原文件，不能列目录或取内部条目
	expires time.Time
}

var desktopTickets = struct {
	sync.Mutex
	m map[string]*desktopTicket // 票据的 sha256 → 票据
}{m: map[string]*desktopTicket{}}

// handleDesktopTicket：POST /api/desktop-ticket {id}，返回 {ticket, expires}。
func (lib *library) handleDesktopTicket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID   string `json:"id"`
		File string `json:"file"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return
	}
	a := currentUser(r)
	if a == nil || (a.Role == roleGuest && body.File == "") {
		writeJSON(w, 403, map[string]string{"error": "访客账号不能用桌面版导入"})
		return
	}
	if body.File != "" {
		if _, _, ok := lib.resolveFileFor(r, body.ID, body.File); !ok {
			writeJSON(w, 404, map[string]string{"error": "文件不存在或不可见"})
			return
		}
	}
	lib.mu.RLock()
	item := lib.item(body.ID)
	if !lib.visibilityFor(r).allows(lib, item) {
		item = nil
	}
	allowed := item != nil && canDownloadItem(a, item)
	var id string
	if item != nil {
		id = item.ID
	}
	lib.mu.RUnlock()
	if item == nil {
		writeJSON(w, 404, map[string]string{"error": "素材不存在，可能已被移动，请刷新"})
		return
	}
	if !allowed {
		writeJSON(w, 403, map[string]string{"error": errNoDownload.Error()})
		return
	}
	ticket := randomToken("vd_")
	expires := time.Now().Add(desktopTicketTTL)
	desktopTickets.Lock()
	for k, t := range desktopTickets.m {
		if time.Now().After(t.expires) {
			delete(desktopTickets.m, k)
		}
	}
	desktopTickets.m[sha256Hex(ticket)] = &desktopTicket{user: a.Name, item: id, file: body.File, expires: expires}
	desktopTickets.Unlock()
	writeJSON(w, 200, map[string]any{"ticket": ticket, "expires": expires.Unix(), "file": body.File})
}

// desktopPackage：压缩包里的一个 unitypackage。
type desktopPackage struct {
	Entry    string   `json:"entry"`
	Size     int64    `json:"size"`
	Archives []string `json:"archives,omitempty"`
}

type desktopFile struct {
	Name     string           `json:"name"`
	Size     int64            `json:"size"`
	Package  bool             `json:"package,omitempty"`  // 本身就是 unitypackage
	Packages []desktopPackage `json:"packages,omitempty"` // 压缩包里的 unitypackage
	Error    string           `json:"error,omitempty"`    // 压缩包读不了（加密、分卷、格式不对）
}

// handleDesktopDL：/desktop-dl/contents、/desktop-dl/file（凭票据，不看 Cookie；authMiddleware 直接放行到这里）。
func (lib *library) handleDesktopDL(w http.ResponseWriter, r *http.Request) {
	if p := strings.TrimPrefix(r.URL.Path, desktopDLPath); p == "match" || p == "thumb" || p == "booth" || p == "plugins" { // 凭素材清单凭证（desktopmatch.go）
		lib.handleDesktopMatch(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSON(w, 405, map[string]string{"error": "需要 GET"})
		return
	}
	query := r.URL.Query()
	desktopTickets.Lock()
	t := desktopTickets.m[sha256Hex(query.Get("t"))]
	if t != nil && time.Now().After(t.expires) {
		delete(desktopTickets.m, sha256Hex(query.Get("t")))
		t = nil
	}
	desktopTickets.Unlock()
	if t == nil {
		writeJSON(w, 401, map[string]string{"error": "下载票据无效或已过期，请在素材库里重新点一次"})
		return
	}
	if t.file != "" && (r.URL.Path != desktopDLPath+"file" || query.Get("n") != t.file || query.Get("entry") != "" || len(query["archive"]) != 0) {
		http.NotFound(w, r)
		return
	}
	a := lib.accounts.userByName(t.user)
	if a == nil || a.Disabled {
		writeJSON(w, 401, map[string]string{"error": "账号已停用"})
		return
	}
	lib.mu.RLock()
	item := lib.item(t.item)
	if !accountVisibility(a).allows(lib, item) {
		item = nil
	}
	allowed := item != nil && canDownloadItem(a, item)
	var base string
	var files []FileEntry
	var title, id string
	if item != nil && item.Root < len(lib.rootPaths()) {
		base = displayPath(lib.rootPaths()[item.Root], item.Base)
		files = append(files, item.Files...)
		title, id = item.Title, item.ID
	}
	lib.mu.RUnlock()
	if item == nil || base == "" {
		writeJSON(w, 404, map[string]string{"error": "素材不存在，可能已被移动，请刷新"})
		return
	}
	if !allowed {
		writeJSON(w, 403, map[string]string{"error": errNoDownload.Error()})
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, a))
	switch strings.TrimPrefix(r.URL.Path, desktopDLPath) {
	case "contents":
		ctx, cancel := context.WithTimeout(r.Context(), 110*time.Second)
		defer cancel()
		nested := query.Get("nested") == "1"
		out := []desktopFile{}
		for _, f := range files {
			ext := strings.ToLower(path.Ext(f.Name))
			df := desktopFile{Name: f.Name, Size: f.Size, Package: ext == ".unitypackage"}
			if listable(f.Name) {
				file := filepath.Join(base, filepath.FromSlash(f.Name))
				var pkgs []desktopPackage
				var err error
				if nested {
					pkgs, err = nestedDesktopPackages(ctx, file, lib.dataDir)
				} else {
					pkgs, err = archivePackages(file)
				}
				if err != nil {
					df.Error = err.Error()
				}
				df.Packages = pkgs
			} else if !df.Package && !archiveExts[ext] {
				continue // 图片、说明之类不列
			}
			out = append(out, df)
		}
		writeJSON(w, 200, map[string]any{"id": id, "title": title, "files": out, "nested": nested})
	case "file":
		name, entry := query.Get("n"), query.Get("entry")
		chain := query["archive"]
		if len(chain) > 0 && entry == "" {
			writeJSON(w, 400, map[string]string{"error": "缺少 unitypackage 路径"})
			return
		}
		file, material, ok := lib.resolveFileFor(r, id, name)
		if !ok {
			http.NotFound(w, r)
			return
		}
		var handle *os.File
		var info os.FileInfo
		var err error
		if entry == "" && isPreviewDocument(strings.ToLower(path.Ext(name))) {
			handle, err = openPreviewDocument(lib.rootPaths()[material.Root], file)
			if err == nil {
				defer handle.Close()
				info, err = handle.Stat()
			}
		} else {
			info, err = os.Stat(file)
		}
		if err != nil || !info.Mode().IsRegular() {
			http.Error(w, "文件无法读取，可能已被移动", 404)
			return
		}
		key, size, label := downloadKey(file), info.Size(), path.Base(name)
		var rc io.ReadCloser
		if entry != "" {
			rc, size, err = openNestedDesktopPackage(r.Context(), file, lib.dataDir, chain, entry)
			if err != nil {
				writeJSON(w, 404, map[string]string{"error": err.Error()})
				return
			}
			defer rc.Close()
			key = key + "\x00" + strings.Join(append(append([]string(nil), chain...), entry), "\x00")
			label += " 里的 " + path.Base(entry)
		}
		if r.Method == http.MethodGet { // startDownload 会按当天的文件键给续传去重
			if q, err := lib.accounts.startDownload(a.Name, key, size); err != nil {
				lib.activity.download(a.Name, "quota\x00"+key, "下载额度已用完，没能下载「"+title+"」的 "+label)
				refuseQuota(w, q)
				return
			}
			lib.activity.download(a.Name, key, "桌面版下载「"+title+"」的 "+label+"（"+formatBytes(size)+"）")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(path.Base(name)))
		w.Header().Set("Cache-Control", "no-store")
		if rc == nil {
			if handle == nil {
				handle, err = os.Open(file)
				if err != nil {
					http.Error(w, "文件无法读取", 404)
					return
				}
				defer handle.Close()
			}
			lib.downloadPriority.serve(w, r, info.ModTime(), handle) // 整个文件：支持断点续传
			return
		}
		// 压缩包里的一项：边解压边发，不支持续传
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Header().Set("X-Accel-Buffering", "no")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = io.Copy(w, bulkDownloadReader{r.Context(), &lib.downloadPriority, rc})
	default:
		http.NotFound(w, r)
	}
}

var errEncryptedEntry = errors.New("这个 unitypackage 在加密的压缩包里，请先在电脑上解压")

// archivePackages：压缩包里的 unitypackage（zip / rar / 7z）。
func archivePackages(file string) (out []desktopPackage, err error) {
	defer func() {
		if recover() != nil {
			out, err = nil, errors.New("压缩包结构无法解析")
		}
	}()
	add := func(name string, size int64) {
		if strings.EqualFold(path.Ext(name), ".unitypackage") {
			out = append(out, desktopPackage{Entry: name, Size: size})
		}
	}
	lower := strings.ToLower(file)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		reader, err := zip.OpenReader(file)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		for _, f := range reader.File {
			add(zipName(f, file), int64(f.UncompressedSize64))
		}
	case strings.HasSuffix(lower, ".rar"):
		files, err := rardecode.List(file)
		if err != nil && len(files) == 0 {
			return nil, err
		}
		for _, f := range files {
			if !f.IsDir {
				add(f.Name, f.UnPackedSize)
			}
		}
	case strings.HasSuffix(lower, ".7z"), strings.HasSuffix(lower, ".7z.001"):
		reader, err := sevenzip.OpenReader(file)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		for _, f := range reader.File {
			if !f.FileInfo().IsDir() {
				add(f.Name, int64(f.UncompressedSize))
			}
		}
	}
	return out, nil
}

// openArchiveEntry：打开压缩包里名字正好是 entry 的那个 unitypackage。
func openArchiveEntry(file, entry string) (io.ReadCloser, int64, error) {
	if !strings.EqualFold(path.Ext(entry), ".unitypackage") {
		return nil, 0, errors.New("只能取出 unitypackage")
	}
	notFound := errors.New("压缩包里没有这个文件：" + entry)
	lower := strings.ToLower(file)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		reader, err := zip.OpenReader(file)
		if err != nil {
			return nil, 0, err
		}
		for _, f := range reader.File {
			if zipName(f, file) != entry {
				continue
			}
			if f.Flags&0x1 != 0 {
				reader.Close()
				return nil, 0, errEncryptedEntry
			}
			rc, err := f.Open()
			if err != nil {
				reader.Close()
				return nil, 0, err
			}
			return closeBoth{rc, reader}, int64(f.UncompressedSize64), nil
		}
		reader.Close()
	case strings.HasSuffix(lower, ".rar"):
		files, err := rardecode.List(file)
		if err != nil && len(files) == 0 {
			return nil, 0, err
		}
		for _, f := range files {
			if f.IsDir || f.Name != entry {
				continue
			}
			if f.Encrypted {
				return nil, 0, errEncryptedEntry
			}
			rc, err := f.Open()
			if err != nil {
				return nil, 0, err
			}
			return rc, f.UnPackedSize, nil
		}
	case strings.HasSuffix(lower, ".7z"), strings.HasSuffix(lower, ".7z.001"):
		reader, err := sevenzip.OpenReader(file)
		if err != nil {
			return nil, 0, err
		}
		for _, f := range reader.File {
			if f.Name != entry {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				reader.Close()
				if strings.Contains(strings.ToLower(err.Error()), "password") {
					return nil, 0, errEncryptedEntry
				}
				return nil, 0, err
			}
			return closeBoth{rc, reader}, int64(f.UncompressedSize), nil
		}
		reader.Close()
	}
	return nil, 0, notFound
}

type closeBoth struct {
	io.ReadCloser
	outer io.Closer
}

func (c closeBoth) Close() error {
	err := c.ReadCloser.Close()
	_ = c.outer.Close()
	return err
}
