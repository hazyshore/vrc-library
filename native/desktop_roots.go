package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// The initial roots never change. Appending a desktop folder publishes a new
// slice, so active scans and file operations keep their original path mapping.
func (lib *library) rootPaths() []string {
	if roots := lib.addedRoots.Load(); roots != nil {
		return *roots
	}
	return lib.roots
}

// Keep folder selections with this desktop library when switching the primary
// folder on the launch screen. Never transfer local authorizations in a backup.
func (lib *library) desktopRootsPath() string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(lib.roots[0]))))
	return lib.dataPath(fmt.Sprintf("desktop-roots-%x.json", sum[:16]))
}

func (lib *library) loadDesktopRoots() error {
	data, err := os.ReadFile(lib.desktopRootsPath())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var extra []string
	if err := json.Unmarshal(data, &extra); err != nil {
		return err
	}
	// Keep unavailable drives in their original slots. Favorites, move history
	// and category paths still refer to the same IDs when they reconnect.
	roots := append([]string{lib.roots[0]}, extra...)
	lib.addedRoots.Store(&roots)
	return nil
}

func insideRoot(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (lib *library) appendDesktopRoot(dir string) ([]string, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("请选择完整的文件夹路径")
	}
	path, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, errors.New("无法访问所选文件夹")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return nil, errors.New("所选路径不是可访问的文件夹")
	}
	lib.rootConfigMu.Lock()
	defer lib.rootConfigMu.Unlock()
	current := lib.rootPaths()
	for _, root := range current {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			resolved = root
		}
		if insideRoot(resolved, path) || insideRoot(path, resolved) {
			return nil, fmt.Errorf("所选文件夹与已有目录「%s」相同或相互包含", root)
		}
	}
	roots := append(append([]string(nil), current...), path)
	if err := writeJSONAtomic(lib.desktopRootsPath(), roots[1:]); err != nil {
		return nil, fmt.Errorf("保存素材目录失败：%w", err)
	}
	lib.addedRoots.Store(&roots)
	return roots, nil
}

func (lib *library) handleDesktopRoots(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if lib.rootPickerKey == "" || !isAdmin(r) {
		writeJSON(w, 403, map[string]string{"error": "请在桌面本地库中使用管理员账号添加目录"})
		return
	}
	var in struct{ Path, Proof string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&in); err != nil {
		writeJSON(w, 400, map[string]string{"error": "目录信息无效"})
		return
	}
	proof, err := hex.DecodeString(in.Proof)
	mac := hmac.New(sha256.New, []byte(lib.rootPickerKey))
	mac.Write([]byte(in.Path))
	if err != nil || !hmac.Equal(proof, mac.Sum(nil)) {
		writeJSON(w, 403, map[string]string{"error": "请重新点「添加文件夹」选择目录"})
		return
	}
	roots, err := lib.appendDesktopRoot(in.Path)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	go lib.rescan()
	writeJSON(w, 200, map[string]any{"roots": roots})
}
