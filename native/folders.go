package main

// 分类文件夹：侧栏分类树里新建子分类（/api/mkdir，在 fileops.go）、删除空的分类（/api/rmdir）。
// 删除只删「里面一个文件都没有」的文件夹：从最深的子文件夹往上逐个 os.Remove，碰到任何文件都不删，
// 所以不会误删素材；授权目录本身不能删。两者都要「整理」权限，看不到的分类（可见范围外）不能动。
import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
)

// noteEmptyDir：新建的文件夹马上出现在分类树里（素材数 0），不用等下次扫描。
func (lib *library) noteEmptyDir(p string) {
	lib.noteEmptyDirs(p)
}

func (lib *library) noteEmptyDirs(paths ...string) {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if lib.index == nil {
		return
	}
	before := len(lib.index.EmptyDirs)
	for _, p := range paths {
		if !slices.Contains(lib.index.EmptyDirs, p) {
			lib.index.EmptyDirs = append(lib.index.EmptyDirs, p)
		}
	}
	if len(lib.index.EmptyDirs) == before {
		return
	}
	lib.tree = buildTree(lib.index)
	lib.catalogRevision.Add(1)
}

// forgetEmptyDir：删掉的文件夹（连同它下面的空子文件夹）从分类树里去掉。
func (lib *library) forgetEmptyDir(p string) {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if lib.index == nil {
		return
	}
	kept := lib.index.EmptyDirs[:0]
	for _, d := range lib.index.EmptyDirs {
		if !underPath(d, p) {
			kept = append(kept, d)
		}
	}
	lib.index.EmptyDirs = kept
	lib.tree = buildTree(lib.index)
	lib.catalogRevision.Add(1)
}

// emptyDirTree：dir 下一个文件都没有时，返回它和所有子文件夹（深的在前）；有文件时返回第一个文件的相对路径。
func emptyDirTree(dir string) (dirs []string, file string, err error) {
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			file, _ = filepath.Rel(dir, p)
			return fs.SkipAll
		}
		dirs = append(dirs, p)
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	return dirs, filepath.ToSlash(file), err
}

func (lib *library) handleRmdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	lib.mu.RLock()
	root, rel, err := lib.parseTreePath(body.Path)
	rootDir := ""
	if err == nil {
		rootDir = lib.rootPaths()[root]
	}
	blocked := lib.visibilityFor(r).blockedPath(treePath(root, rel))
	lib.mu.RUnlock()
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if rel == "" {
		writeJSON(w, 400, map[string]string{"error": "授权目录本身不能删除"})
		return
	}
	if blocked {
		writeJSON(w, 403, map[string]string{"error": "没有这个分类的权限"})
		return
	}
	target := displayPath(rootDir, rel)
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		writeJSON(w, 404, map[string]string{"error": "文件夹不存在（可能已经删掉了），请刷新"})
		return
	}
	dirs, file, err := emptyDirTree(target)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "读取文件夹失败：" + err.Error()})
		return
	}
	if file != "" {
		writeJSON(w, 409, map[string]string{"error": "文件夹里还有文件（如「" + file + "」），只能删除空的分类"})
		return
	}
	for _, d := range dirs {
		if err := os.Remove(d); err != nil {
			if errors.Is(err, fs.ErrPermission) {
				writeJSON(w, 403, map[string]string{"error": "没有写入权限：请在应用设置的「授权目录」里把资源库改为「读写」"})
				return
			}
			// 刚好有东西放进来了：os.Remove 不会删非空文件夹，停下来报告
			writeJSON(w, 409, map[string]string{"error": "删除失败（文件夹可能刚放进了文件）：" + err.Error()})
			return
		}
	}
	p := treePath(root, rel)
	lib.forgetEmptyDir(p)
	writeJSON(w, 200, map[string]string{"path": p, "parent": path.Dir(p)})
}
