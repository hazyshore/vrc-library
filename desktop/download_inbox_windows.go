package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"vrclibrary/productfolder"
)

type inboxStamp struct {
	Size     int64
	Modified int64
}
type inboxFile struct {
	inboxStamp
	inboxAssessment
	ID      string
	State   string // history, settling, pending, handled
	Bundle  string `json:",omitempty"`
	Checked int    `json:",omitempty"`
}
type inboxAssessment struct {
	Likely bool   `json:",omitempty"`
	Reason string `json:",omitempty"`
}

func inspectInboxDownload(ctx context.Context, path string) inboxAssessment {
	// 调用随桌面版一起分发的服务端，共用压缩包解析器和模型别名表。
	fallback := inboxAssessment{Reason: "素材识别暂不可用，需手动确认"}
	exe, err := os.Executable()
	if err != nil {
		return fallback
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), serverExe), "-inspect-download", path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	raw, err := cmd.Output()
	var result inboxAssessment
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Reason == "" {
		return fallback
	}
	return result
}

type inboxFolder struct {
	blockedBundles map[string]bool
	notifyBundles  map[string]bool
	Path           string
	Initialized    bool
	Files          map[string]inboxFile
}
type inboxState struct {
	Folders    map[string]*inboxFolder
	Discovered bool
	Removed    map[string]bool
}
type downloadInbox struct {
	sync.Mutex
	state   inboxState
	file    string
	grants  map[string]inboxGrant
	history map[string]bool
	dirty   bool
	problem string
	notify  func(int)
}

func (a *desktopApp) startInbox(ctx context.Context) {
	b := &a.inbox
	file := filepath.Join(a.dataDir, "download-inbox.json")
	state := inboxState{}
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	b.Lock()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		b.problem = "无法读取下载待入库记录：" + err.Error()
		b.Unlock()
		return
	}
	b.notify = a.notifyInbox
	b.file = file
	b.state = state
	b.history = map[string]bool{}
	b.grants = map[string]inboxGrant{}
	if b.state.Folders == nil {
		b.state.Folders = map[string]*inboxFolder{}
	}
	if b.state.Removed == nil {
		b.state.Removed = map[string]bool{}
	}
	for key, folder := range b.state.Folders {
		if folder == nil || !filepath.IsAbs(folder.Path) || inboxKey(folder.Path) != key {
			delete(b.state.Folders, key)
		} else if folder.Files == nil {
			folder.Files = map[string]inboxFile{}
		}
	}
	discover := !b.state.Discovered
	b.Unlock()
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, windows.KF_FLAG_DONT_VERIFY); err == nil {
		b.add(dir, false)
	}
	go b.watch(ctx, 4*time.Second)
	if discover {
		go b.discover(ctx, localDriveRoots())
	}
}
func inboxKey(p string) string { return strings.ToLower(filepath.Clean(p)) }
func (b *downloadInbox) add(path string, manual bool) {
	b.Lock()
	defer b.Unlock()
	path = filepath.Clean(path)
	key := inboxKey(path)
	if !manual && b.state.Removed[key] {
		return
	}
	for existing := range b.state.Folders {
		if existing == key || strings.HasPrefix(key, existing+"\\") || strings.HasPrefix(existing, key+"\\") {
			return
		}
	}
	delete(b.state.Removed, key)
	b.state.Folders[key] = &inboxFolder{Path: path, Files: map[string]inboxFile{}}
	b.dirty = true
}
func (b *downloadInbox) persist() {
	if !b.dirty {
		return
	}
	data, err := json.Marshal(b.state)
	if err == nil {
		err = writeFileAtomic(b.file, data)
	}
	if err != nil {
		b.problem = "保存监听记录失败：" + err.Error()
		return
	}
	b.dirty = false
	b.problem = ""
}
func localDriveRoots() []string {
	drives, _ := windows.GetLogicalDrives()
	var roots []string
	for i := 0; i < 26; i++ {
		if drives&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		ptr, _ := windows.UTF16PtrFromString(root)
		if windows.GetDriveType(ptr) == windows.DRIVE_FIXED {
			roots = append(roots, root)
		}
	}
	return roots
}
func inboxReparse(info fs.FileInfo) bool {
	attr, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return info.Mode()&os.ModeSymlink != 0 || ok && attr.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
func (b *downloadInbox) discover(ctx context.Context, roots []string) {
	found := false
	for _, root := range roots {
		p := filepath.Join(root, "BaiduNetdiskDownload")
		if info, e := os.Lstat(p); e == nil && info.IsDir() && !inboxReparse(info) {
			b.add(p, false)
			found = true
		}
	}
	if !found {
		for _, root := range roots {
			filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if e != nil || !d.IsDir() {
					return nil
				}
				info, e := d.Info()
				if e != nil || inboxReparse(info) {
					return filepath.SkipDir
				}
				name := strings.ToLower(d.Name())
				if name == "baidunetdiskdownload" {
					b.add(p, false)
					return filepath.SkipDir
				}
				switch name {
				case "windows", "program files", "program files (x86)", "programdata", "appdata", "$recycle.bin", "system volume information", "node_modules", ".git":
					return filepath.SkipDir
				}
				// 分批让出磁盘，后台搜索可在退出时中断。
				time.Sleep(2 * time.Millisecond)
				return nil
			})
			if ctx.Err() != nil {
				return
			}
		}
	}
	b.Lock()
	b.state.Discovered = true
	b.dirty = true
	b.persist()
	b.Unlock()
}
func inboxAsset(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".rar", ".7z", ".unitypackage":
		return true
	}
	return false
}
func inboxStampOf(info fs.FileInfo) inboxStamp {
	return inboxStamp{info.Size(), info.ModTime().UnixNano()}
}

func openInboxDownload(path string, expected inboxStamp) *os.File {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil
	}
	file := os.NewFile(uintptr(h), path)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || inboxStampOf(info) != expected {
		file.Close()
		return nil
	}
	return file
}

type inboxSnapshot struct {
	files    map[string]inboxStamp
	temp     map[string]bool
	complete bool
	bundles  map[string]string
}

func readInboxFolder(ctx context.Context, root string) (inboxSnapshot, error) {
	snapshot := inboxSnapshot{files: map[string]inboxStamp{}, temp: map[string]bool{}, complete: true, bundles: map[string]string{}}
	extras := map[string]inboxStamp{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			if p == root {
				return e
			}
			snapshot.complete = false
			return nil
		}
		info, e := d.Info()
		if e != nil {
			snapshot.complete = false
			return nil
		}
		if inboxReparse(info) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if inboxAsset(rel) {
			snapshot.files[rel] = inboxStampOf(info)
			return nil
		}
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".psd", ".tga", ".tif", ".tiff", ".mat", ".fbx", ".prefab", ".blend", ".txt", ".md", ".pdf", ".url", ".unity", ".controller", ".anim", ".meta", ".bmp", ".exr", ".hdr", ".vrm", ".shader", ".json":
			if info.Size() > 0 {
				extras[rel] = inboxStampOf(info)
			}
		}
		lower := strings.ToLower(rel)
		for _, suffix := range []string{".crdownload", ".part", ".partial", ".download", ".baiduyun.p.downloading", ".baiduyun.downloading", ".downloading", ".bdl"} {
			if strings.HasSuffix(lower, suffix) {
				snapshot.temp[strings.TrimSuffix(lower, suffix)] = true
				break
			}
		}
		return nil
	})
	if err == nil {
		candidates := map[string][]string{}
		mixed := map[string]bool{}
		for rel := range snapshot.files {
			for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
				sub, _ := filepath.Rel(dir, rel)
				first, _, nested := strings.Cut(filepath.ToSlash(sub), "/")
				if nested && !productfolder.ComponentDir(first) {
					mixed[dir] = true
					continue
				}
				candidates[dir] = append(candidates[dir], filepath.ToSlash(sub))
			}
		}
		for dir, names := range candidates {
			if mixed[dir] || !productfolder.Match(names) {
				delete(candidates, dir)
			}
		}
		assign := func(rel string) bool {
			for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
				if _, ok := candidates[dir]; ok {
					snapshot.bundles[rel] = dir
					return true
				}
			}
			return false
		}
		for rel := range snapshot.files {
			assign(rel)
		}
		for rel, stamp := range extras {
			if assign(rel) {
				snapshot.files[rel] = stamp
			}
		}
	}
	return snapshot, err
}
func (b *downloadInbox) scan(ctx context.Context, folder *inboxFolder) bool {
	return b.scanWith(ctx, folder, inspectInboxDownload)
}
func (b *downloadInbox) scanWith(ctx context.Context, folder *inboxFolder, inspect func(context.Context, string) inboxAssessment) bool {
	snap, err := readInboxFolder(ctx, folder.Path)
	if err != nil {
		return true
	}
	b.Lock()
	key := inboxKey(folder.Path)
	if folder != b.state.Folders[key] {
		b.Unlock()
		return false
	}
	include := b.history[key]
	delete(b.history, key)
	settling := false
	added := 0
	folder.blockedBundles = map[string]bool{}
	for pending := range snap.temp {
		for dir := filepath.Dir(pending); dir != "."; dir = filepath.Dir(dir) {
			folder.blockedBundles[dir] = true
		}
	}
	if folder.notifyBundles == nil {
		folder.notifyBundles = map[string]bool{}
	}
	firstObservation := map[string]bool{}
	for rel, stamp := range snap.files {
		f, exists := folder.Files[rel]
		bundle := snap.bundles[rel]
		if exists && f.Bundle != bundle {
			f.Bundle = bundle
			folder.Files[rel] = f
			b.dirty = true
		}
		if !exists || f.inboxStamp != stamp {
			f = inboxFile{inboxStamp: stamp, ID: rand.Text(), State: "settling", Bundle: bundle}
			if !folder.Initialized && !snap.temp[strings.ToLower(rel)] {
				f.State = "history"
			}
			folder.Files[rel] = f
			b.dirty = true
			if f.State == "settling" {
				settling = true
				firstObservation[rel] = true
				continue
			}
		}
		if include && f.State == "history" {
			f.State = "settling"
			folder.Files[rel] = f
			b.dirty = true
		}
	}
	// Publish the complete membership before unlocking for archive inspection.
	for rel, stamp := range snap.files {
		if firstObservation[rel] {
			continue
		}
		f := folder.Files[rel]
		legacy := f.State == "pending" && f.Checked < 3
		if f.State != "settling" && !legacy {
			continue
		}
		if stamp.Size == 0 || snap.temp[strings.ToLower(rel)] {
			continue // 写入或临时文件改名时，Windows 会再次通知。
		}
		path := filepath.Join(folder.Path, rel)
		file := openInboxDownload(path, stamp)
		if file == nil {
			settling = true
			continue
		}
		b.Unlock()
		if inboxAsset(rel) {
			f.inboxAssessment = inspect(ctx, path)
		} else {
			f.inboxAssessment = inboxAssessment{Reason: "商品目录附属文件"}
		}
		f.Checked = 3
		file.Close()
		b.Lock()
		if ctx.Err() != nil || b.state.Folders[key] != folder {
			b.Unlock()
			return false
		}
		if current := folder.Files[rel]; current.ID != f.ID || current.State != f.State {
			continue
		}
		f.State = "pending"
		folder.Files[rel] = f
		b.dirty = true
		if (f.Likely || f.Bundle != "") && !legacy {
			if f.Bundle != "" {
				folder.notifyBundles[f.Bundle] = true
			} else {
				added++
			}
		}
	}
	if snap.complete {
		for rel := range folder.Files {
			if _, ok := snap.files[rel]; !ok {
				if _, err := os.Lstat(filepath.Join(folder.Path, rel)); os.IsNotExist(err) || !inboxAsset(rel) {
					delete(folder.Files, rel)
					b.dirty = true
				}
			}
		}
	}
	if !folder.Initialized {
		folder.Initialized = true
		b.dirty = true
	}
	if len(folder.notifyBundles) > 0 {
		for _, row := range folder.rows() {
			if len(row.Members) == 0 {
				continue
			}
			dir := folder.Files[row.parts[0]].Bundle
			if folder.notifyBundles[dir] {
				added++
				delete(folder.notifyBundles, dir)
			}
		}
	}
	b.persist()
	b.Unlock()
	if added > 0 && b.notify != nil {
		b.notify(added)
	}
	return settling
}

type inboxWatch struct {
	handle windows.Handle
	folder *inboxFolder
	again  bool
}

func (b *downloadInbox) watch(ctx context.Context, interval time.Duration) {
	watches := map[string]*inboxWatch{}
	defer func() {
		for _, w := range watches {
			if w.handle != 0 {
				windows.FindCloseChangeNotification(w.handle)
			}
		}
		b.Lock()
		b.persist()
		b.Unlock()
	}()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for ctx.Err() == nil {
		b.Lock()
		folders := maps.Clone(b.state.Folders)
		history := maps.Clone(b.history)
		b.persist()
		b.Unlock()
		for key, w := range watches {
			if folders[key] != w.folder {
				if w.handle != 0 {
					windows.FindCloseChangeNotification(w.handle)
				}
				delete(watches, key)
			}
		}
		for key, folder := range folders {
			w := watches[key]
			if w == nil {
				w = &inboxWatch{folder: folder, again: true}
				watches[key] = w
			}
			if w.handle == 0 {
				h, err := windows.FindFirstChangeNotification(folder.Path, true, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_SIZE|windows.FILE_NOTIFY_CHANGE_LAST_WRITE)
				if err != nil {
					continue
				}
				w.handle = h
				w.again = true
			}
			event, err := windows.WaitForSingleObject(w.handle, 0)
			if err == nil && event == windows.WAIT_OBJECT_0 {
				err = windows.FindNextChangeNotification(w.handle)
				w.again = true
			}
			if err != nil {
				windows.FindCloseChangeNotification(w.handle)
				w.handle = 0
				continue
			}
			if w.again || history[key] {
				w.again = b.scan(ctx, folder)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (b *downloadInbox) excludeExport(path string) {
	info, e := os.Stat(path)
	if e != nil || !inboxAsset(path) {
		return
	}
	b.Lock()
	defer b.Unlock()
	for _, folder := range b.state.Folders {
		rel, e := filepath.Rel(folder.Path, path)
		if e != nil || !filepath.IsLocal(rel) {
			continue
		}
		folder.Files[rel] = inboxFile{inboxStamp: inboxStampOf(info), ID: rand.Text(), State: "handled"}
		b.dirty = true
	}
	b.persist()
}
