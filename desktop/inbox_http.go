package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type inboxMember struct {
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Rel   string `json:"rel"`
	Token string `json:"token"`
}

type inboxGrant struct {
	Members                      []inboxMember
	Folder, Relative, ID, Origin string
	Info                         os.FileInfo
	Until                        time.Time
}
type inboxRow struct {
	Members []string `json:",omitempty"`
	parts   []string
	inboxAssessment
	ID, Name, Path string
	Size           int64
	Modified       int64
}

func (b *downloadInbox) rows() []inboxRow {
	rows := []inboxRow{}
	for _, folder := range b.state.Folders {
		rows = append(rows, folder.rows()...)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Modified == rows[j].Modified {
			return rows[i].Path < rows[j].Path
		}
		return rows[i].Modified > rows[j].Modified
	})
	return rows
}
func (b *downloadInbox) lookup(id string) (*inboxFolder, string, inboxFile) {
	for _, folder := range b.state.Folders {
		for rel, f := range folder.Files {
			if f.ID == id && f.State == "pending" {
				return folder, rel, f
			}
		}
	}
	return nil, "", inboxFile{}
}
func inboxError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (a *desktopApp) handleInbox(w http.ResponseWriter, r *http.Request) bool {
	b := &a.inbox
	switch r.URL.Path {
	case "/inbox":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		ancestors := "'none'"
		if target := a.clipboardLibrary(); target != nil {
			ancestors = target.Scheme + "://" + target.Host
		}
		w.Header().Set("Content-Security-Policy", "frame-ancestors "+ancestors)
		w.Header().Set("Cache-Control", "no-store")
		a.writePage(w, inboxPage)
		return true
	case "/api/inbox-count":
		b.Lock()
		count := 0
		for _, row := range b.rows() {
			if row.Likely {
				count++
			}
		}
		b.Unlock()
		writeJSON(w, 200, map[string]any{"count": count, "embedded": a.inboxFrame.Load()})
		return true
	case "/api/inbox-transfer":
		a.inboxTransfer(w, r)
		return true
	case "/api/inbox":
	default:
		return false
	}
	if r.Header.Get("X-VRC-Desktop") != "1" {
		inboxError(w, 403, "请在桌面客户端打开")
		return true
	}
	target := a.clipboardLibrary()
	base := ""
	if target != nil {
		base = target.String()
	}
	if r.Method == "GET" {
		b.Lock()
		dirs := []string{}
		for _, folder := range b.state.Folders {
			dirs = append(dirs, folder.Path)
		}
		sort.Strings(dirs)
		result := map[string]any{"folders": dirs, "items": b.rows(), "library": base, "discovering": !b.state.Discovered, "error": b.problem}
		b.Unlock()
		writeJSON(w, 200, result)
		return true
	}
	var body struct{ Action, Path, ID string }
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil {
		inboxError(w, 400, "请求无效")
		return true
	}
	if body.Action == "pick" {
		path, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("选择下载目录")})
		if err != nil {
			inboxError(w, 500, err.Error())
			return true
		}
		if path != "" {
			if err := b.selectFolder(path, body.Path); err != nil {
				inboxError(w, 400, err.Error())
				return true
			}
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return true
	}
	b.Lock()
	defer b.Unlock()
	if b.state.Folders == nil || b.grants == nil {
		inboxError(w, 503, "下载待入库尚未就绪")
		return true
	}
	switch body.Action {
	case "remove":
		key := inboxKey(body.Path)
		delete(b.state.Folders, key)
		b.state.Removed[key] = true
		b.dirty = true
	case "history":
		for key := range b.state.Folders {
			b.history[key] = true
		}
	case "ignore", "import":
		folder, row := b.selected(body.ID)
		if folder == nil {
			inboxError(w, 409, "文件已变化，请刷新")
			return true
		}
		if body.Action == "ignore" {
			for _, rel := range row.parts {
				f := folder.Files[rel]
				f.State = "handled"
				folder.Files[rel] = f
			}
			b.dirty = true
			break
		}
		if target == nil {
			inboxError(w, 409, "请先打开目标素材库")
			return true
		}
		for token, g := range b.grants {
			if time.Now().After(g.Until) {
				delete(b.grants, token)
			}
		}
		origin := target.Scheme + "://" + target.Host
		until := time.Now().Add(time.Hour)
		grants := map[string]inboxGrant{}
		selectedIDs := map[string]bool{}
		var members []inboxMember
		var token string
		for i, rel := range row.parts {
			f := folder.Files[rel]
			info, err := os.Lstat(filepath.Join(folder.Path, rel))
			if err != nil || !info.Mode().IsRegular() || inboxReparse(info) || f.inboxStamp != inboxStampOf(info) {
				inboxError(w, 409, "文件已变化，请稍后再试")
				return true
			}
			token = rand.Text()
			selectedIDs[f.ID] = true
			grants[token] = inboxGrant{Folder: folder.Path, Relative: rel, ID: f.ID, Origin: origin, Info: info, Until: until}
			if len(row.Members) > 0 {
				members = append(members, inboxMember{filepath.Base(rel), f.Size, row.Name + "/" + row.Members[i], token})
			}
		}
		if len(members) > 0 {
			token = rand.Text()
			grants[token] = inboxGrant{Origin: origin, Until: until, Members: members}
		}
		for key, grant := range b.grants {
			if selectedIDs[grant.ID] {
				delete(b.grants, key)
			}
		}
		for key, grant := range grants {
			b.grants[key] = grant
		}
		target.Fragment = "vrc-desktop&inbox=" + token
		writeJSON(w, 200, map[string]string{"url": target.String()})
		return true
	default:
		inboxError(w, 400, "未知操作")
		return true
	}
	b.persist()
	if b.problem != "" {
		inboxError(w, 500, b.problem)
		return true
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return true
}
func (b *downloadInbox) selectFolder(path, replace string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || inboxReparse(info) {
		return errors.New("请选择可读取的实际文件夹")
	}
	if filepath.Dir(path) == path {
		return errors.New("请选择下载文件夹，不能监听整块磁盘")
	}
	b.Lock()
	defer b.Unlock()
	if b.state.Folders == nil || b.grants == nil {
		return errors.New("下载待入库尚未就绪")
	}
	if replace != "" && b.state.Folders[inboxKey(replace)] == nil {
		return errors.New("监听目录已变化")
	}
	if replace != "" && inboxKey(replace) == inboxKey(path) {
		return nil
	}
	for _, d := range b.state.Folders {
		if replace != "" && inboxKey(d.Path) == inboxKey(replace) {
			continue
		}
		a, c := inboxKey(d.Path), inboxKey(path)
		if a == c || strings.HasPrefix(c, a+"\\") || strings.HasPrefix(a, c+"\\") {
			return errors.New("这个目录与已有监听目录重叠")
		}
	}
	if replace != "" {
		delete(b.state.Folders, inboxKey(replace))
		b.state.Removed[inboxKey(replace)] = true
	}
	delete(b.state.Removed, inboxKey(path))
	b.state.Folders[inboxKey(path)] = &inboxFolder{Path: path, Files: map[string]inboxFile{}}
	b.dirty = true
	b.persist()
	if b.problem != "" {
		return errors.New(b.problem)
	}
	return nil
}

func (a *desktopApp) inboxTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token, Action  string
		Offset, Length int64
	}
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req) != nil {
		inboxError(w, 400, "请求无效")
		return
	}
	b := &a.inbox
	b.Lock()
	g, ok := b.grants[req.Token]
	if !ok || g.Origin != r.Header.Get("Origin") || !time.Now().Before(g.Until) {
		b.Unlock()
		inboxError(w, 403, "入库授权已过期，请从待入库列表重新选择")
		return
	}
	if len(g.Members) > 0 {
		b.Unlock()
		if req.Action != "info" {
			inboxError(w, 400, "请选择商品目录中的文件")
			return
		}
		writeJSON(w, 200, map[string]any{"files": g.Members})
		return
	}
	folder := b.state.Folders[inboxKey(g.Folder)]
	if folder == nil || folder.Files[g.Relative].ID != g.ID || (folder.Files[g.Relative].State != "pending" && folder.Files[g.Relative].State != "history") {
		b.Unlock()
		inboxError(w, 409, "文件已变化")
		return
	}
	if req.Action == "done" {
		f := folder.Files[g.Relative]
		f.State = "handled"
		folder.Files[g.Relative] = f
		b.dirty = true
		b.persist()
		if b.problem != "" {
			message := b.problem
			b.Unlock()
			inboxError(w, 500, message)
			return
		}
		delete(b.grants, req.Token)
		b.Unlock()
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	g.Until = time.Now().Add(time.Hour)
	b.grants[req.Token] = g
	b.Unlock()
	if req.Action == "info" {
		writeJSON(w, 200, map[string]any{"name": filepath.Base(g.Relative), "size": g.Info.Size()})
		return
	}
	if req.Action != "read" || req.Offset < 0 || req.Length <= 0 || req.Length > 8<<20 || req.Offset > g.Info.Size()-req.Length {
		inboxError(w, 400, "文件分块范围无效")
		return
	}
	root, err := os.OpenRoot(g.Folder)
	if err != nil {
		inboxError(w, 409, "下载目录已变化")
		return
	}
	defer root.Close()
	file, err := root.Open(g.Relative)
	if err != nil {
		inboxError(w, 409, "下载文件已移走")
		return
	}
	defer file.Close()
	same := func() bool {
		info, e := file.Stat()
		return e == nil && info.Mode().IsRegular() && os.SameFile(info, g.Info) && inboxStampOf(info) == inboxStampOf(g.Info)
	}
	if !same() {
		inboxError(w, 409, "下载文件已变化")
		return
	}
	data := make([]byte, req.Length)
	_, err = io.ReadFull(io.NewSectionReader(file, req.Offset, req.Length), data)
	if err != nil || !same() {
		inboxError(w, 409, "读取时文件发生变化")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}
