package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// The marker travels with the product when it is moved or restored. A scan
// keeps unrelated filenames in the same item, even without a cover or BOOTH ID.
const attachedFolderMarker = ".vrc-item"

func attachedFolderKind(n *dirNode) string {
	switch {
	case n.subArch > n.imageFileCount:
		return "folder"
	case n.sig:
		return "extracted"
	default:
		return "pack"
	}
}

func looseUploadItem(item *Item) bool { return item.Kind == "pair" || item.Kind == "image" }

func (lib *library) appendUploadTarget(r *http.Request, id string) (Item, string, int, error) {
	if lib.accounts != nil && !currentUser(r).can(permUpload) {
		return Item{}, "", 403, errors.New("没有「上传」权限")
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	item := lib.item(id)
	if item == nil || !lib.visibilityFor(r).allows(lib, item) {
		return Item{}, "", 404, errors.New("找不到这个素材，请刷新后重试")
	}
	if len(item.Parts) > 0 || (!looseUploadItem(item) && item.Base == "") {
		return Item{}, "", 400, errors.New("这个素材没有独立文件夹，无法添加文件")
	}
	if looseUploadItem(item) && !lib.canOrganize(r) {
		return Item{}, "", 403, errors.New("把散放文件归到同一个素材文件夹需要「整理」权限")
	}
	roots := lib.rootPaths()
	if item.Root < 0 || item.Root >= len(roots) {
		return Item{}, "", 409, errors.New("授权目录不存在")
	}
	return *item, roots[item.Root], 200, nil
}

func (lib *library) appendUploadedFile(r *http.Request, m *uploadMeta, data string) (name, target string, code int, err error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	item, root, code, err := lib.appendUploadTarget(r, m.Item)
	if err != nil {
		return "", "", code, err
	}
	if item.Root != m.Root {
		return "", "", 409, errors.New("素材已经换了授权目录，请重新选择文件上传")
	}
	parent := displayPath(root, item.Base)
	if info, err := os.Lstat(parent); err != nil || !info.IsDir() {
		return "", "", 409, errors.New("素材所在文件夹不存在，请刷新后重试")
	}
	unlock := lockUploadDestination(parent)
	defer unlock()
	beginOwnWrite()
	defer endOwnWrite()

	base := item.Base
	if looseUploadItem(&item) {
		base, name, err = groupAndAppendFile(root, &item, m.Name, data)
	} else {
		name, err = appendFileToFolder(parent, m.Name, data)
	}
	if err != nil {
		return "", "", 409, describeRenameError(err, m.Name)
	}
	lib.patchAppendedItem(&item, root, base)
	lib.note(r, "upload", fmt.Sprintf("给「%s」添加 %s（%s）", item.Title, name, formatBytes(m.Size)))
	return name, base, 200, nil
}

// Commit the group together. Until the final directory rename the new group is
// hidden from scans, and a failed move puts the files back at their old paths.
func groupAndAppendFile(root string, item *Item, name, data string) (base, saved string, err error) {
	parent := displayPath(root, item.Base)
	title := item.Title
	if !importPathOK(title) {
		title = "素材 " + item.ID
	}
	dir, err := freeName(parent, title)
	if err != nil {
		return "", "", err
	}
	base = path.Join(item.Base, dir)
	entries, err := planMove(item, base)
	if err != nil {
		return "", "", err
	}
	for _, name := range item.Documents {
		from := path.Join(item.Base, name)
		if path.Base(name) == name && !slices.ContainsFunc(entries, func(e moveEntry) bool { return e.From == from }) {
			entries = append(entries, moveEntry{From: from, To: path.Join(base, name)})
		}
	}
	entries = append(entries, companionEntries(root, item, base, entries)...)
	for _, f := range item.Files {
		if info, err := os.Lstat(filepath.Join(parent, f.Name)); err != nil || !info.Mode().IsRegular() {
			return "", "", errors.New("原素材文件已移动或删除，请刷新后重试")
		}
	}
	stage := filepath.Join(parent, ".vrc-待归组-"+newUploadID())
	if err = os.Mkdir(stage, 0o775); err != nil {
		return "", "", err
	}
	var moved []moveEntry
	defer func() {
		if err == nil {
			return
		}
		for i := len(moved) - 1; i >= 0; i-- {
			e := moved[i]
			if restoreErr := os.Rename(e.To, e.From); restoreErr != nil {
				log.Printf("添加文件：未能从 %s 还原 %s：%v", e.To, e.From, restoreErr)
			}
		}
		_ = os.Remove(filepath.Join(stage, attachedFolderMarker))
		_ = os.Remove(stage)
	}()
	for _, entry := range entries {
		source, dest := displayPath(root, entry.From), filepath.Join(stage, path.Base(entry.To))
		if info, statErr := os.Lstat(source); statErr == nil && info.Mode().IsRegular() {
			if err = os.Rename(source, dest); err != nil {
				return "", "", err
			}
			moved = append(moved, moveEntry{From: source, To: dest})
		} else if !os.IsNotExist(statErr) {
			return "", "", fmt.Errorf("素材文件已变化，请刷新后重试：%s", path.Base(entry.From))
		}
	}
	if len(moved) == 0 {
		return "", "", errors.New("原素材文件已移动或删除，请刷新后重试")
	}
	if saved, err = appendFileToFolder(stage, name, data); err != nil {
		return "", "", err
	}
	moved = append(moved, moveEntry{From: data, To: filepath.Join(stage, saved)})
	if err = os.Rename(stage, displayPath(root, base)); err != nil {
		return "", "", err
	}
	return base, saved, nil
}

func appendFileToFolder(dir, name, data string) (string, error) {
	saved, err := freeName(dir, name)
	if err != nil {
		return "", err
	}
	if saved != name && volumeBase(name) != "" {
		return "", errors.New("已有同名分卷，请先核对原文件")
	}
	marker := filepath.Join(dir, attachedFolderMarker)
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	var created bool
	if err == nil {
		_ = f.Close()
		created = true
	} else if info, statErr := os.Lstat(marker); !os.IsExist(err) || statErr != nil || !info.Mode().IsRegular() {
		return "", err
	}
	if err := os.Rename(data, filepath.Join(dir, saved)); err != nil {
		if created {
			_ = os.Remove(marker)
		}
		return "", err
	}
	return saved, nil
}

// Refresh just this item before the deferred library scan, so the other files
// in the upload queue and old detail links can still resolve the same item.
func (lib *library) patchAppendedItem(previous *Item, root, base string) {
	roots := lib.rootPaths()
	s := scanner{roots: roots, newNotes: map[string]string{}, opts: lib.scanOptions()}
	if previous.Booth != "" {
		s.opts.BoothImages = lib.boothImageCatalog()
	}
	n := s.read(previous.Root, displayPath(root, base), base, nil, nil)
	s.addProduct(previous.Root, n, previous.Dir, attachedFolderKind(n))
	next := s.items[0]
	next.Added = previous.Added
	if previous.Booth != "" {
		next.Booth = previous.Booth
	}
	if next.ID != previous.ID || bindKey(next) != bindKey(previous) {
		done := boothRenameDone{ID: previous.ID, Title: previous.Title, oldKey: bindKey(previous), newKey: bindKey(next)}
		lib.carryKeys([]boothRenameDone{done}, map[string]string{previous.ID: next.Booth})
	}
	lib.mu.Lock()
	defer lib.mu.Unlock()
	current := lib.item(previous.ID)
	if lib.index == nil || current == nil {
		return
	}
	next.ID = current.ID
	next.Source, next.NoSource = current.Source, current.NoSource
	lib.byID[current.ID] = next
	index := *lib.index
	index.Items = slices.Clone(index.Items)
	for i, item := range index.Items {
		if item == current {
			index.Items[i] = next
			break
		}
	}
	lib.index = &index
	lib.aliasLocked(next)
	lib.catalogRevision.Add(1)
}
