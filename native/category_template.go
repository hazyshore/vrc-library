package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type categoryTemplateGroup struct {
	Name     string    `json:"name"`
	Children []planRow `json:"children,omitempty"`
}

func categoryTemplate() []categoryTemplateGroup {
	names := []string{
		"单模型适配 Single", "多模型适配衣服 FullSet", "发型(多模型适配) Hair", "饰品 Accessories",
		"姿势 Pose", "着色器 Shader", "模型插件 AvatarPlugins", "Blender",
		"地图 Maps", "地图插件 MapPlugins", "VRCA", "VRCW", "未整理",
	}
	groups := make([]categoryTemplateGroup, 0, len(names))
	for _, name := range names {
		groups = append(groups, categoryTemplateGroup{Name: name, Children: planDefaults(name)})
	}
	return groups
}

type categoryTemplateRoot struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Dirs int    `json:"dirs"`
}

func readCategoryTemplateRoot(id int, dir string) categoryTemplateRoot {
	root := categoryTemplateRoot{ID: id, Name: filepath.Base(dir), Kind: "unavailable"}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return root
	}
	root.Kind = "empty"
	for _, entry := range entries {
		if skipName(entry.Name()) {
			continue
		}
		if entry.IsDir() {
			root.Dirs++
		}
		if root.Kind == "empty" {
			root.Kind = "flat"
		}
	}
	if root.Dirs > 0 {
		root.Kind = "classified"
	}
	return root
}

func categoryTemplateSelection(selected []string) ([]string, error) {
	allowed := map[string]bool{}
	for _, group := range categoryTemplate() {
		allowed[group.Name] = true
		for _, row := range group.Children {
			allowed[group.Name+"/"+row.Name] = true
		}
	}
	if len(selected) > len(allowed) {
		return nil, errors.New("选择的分类过多")
	}
	dirs := map[string]bool{}
	for _, name := range selected {
		if !allowed[name] {
			return nil, errors.New("选择的文件夹不在分类模板中")
		}
		dirs[name] = true
		if parent, _, child := strings.Cut(name, "/"); child {
			dirs[parent] = true
		}
	}
	ordered := make([]string, 0, len(dirs))
	for dir := range dirs {
		ordered = append(ordered, dir)
	}
	slices.Sort(ordered) // 父目录排序在子目录之前。
	return ordered, nil
}

func (lib *library) createCategoryTemplate(rootID int, dirs []string) ([]string, error) {
	root, err := os.OpenRoot(lib.rootPaths()[rootID])
	if err != nil {
		return nil, errors.New("无法打开授权目录，请检查目录是否可访问")
	}
	defer root.Close()
	var missing []string
	for _, dir := range dirs {
		info, err := root.Lstat(filepath.FromSlash(dir))
		switch {
		case os.IsNotExist(err):
			missing = append(missing, dir)
		case err != nil:
			return nil, fmt.Errorf("无法读取「%s」，请检查目录权限", dir)
		case !info.IsDir() || info.Mode()&os.ModeSymlink != 0:
			return nil, fmt.Errorf("「%s」已被同名文件或链接占用", dir)
		}
	}
	beginOwnWrite()
	defer endOwnWrite()
	created, indexed := []string{}, []string{}
	defer func() {
		if len(indexed) > 0 {
			lib.noteEmptyDirs(indexed...)
			lib.touchWatch(rootID, "")
			lib.rescanSoon()
		}
	}()
	for _, dir := range missing {
		if err := root.Mkdir(filepath.FromSlash(dir), 0o775); err != nil {
			if isPermissionError(err) {
				return created, errors.New("素材目录需要写入权限，请将授权目录或 Docker 挂载改为读写后重试")
			}
			return created, fmt.Errorf("无法创建「%s」，请检查是否已有同名文件", dir)
		}
		created = append(created, dir)
		indexed = append(indexed, treePath(rootID, dir))
	}
	return created, nil
}

func (lib *library) handleCategoryTemplate(w http.ResponseWriter, r *http.Request) {
	if user := currentUser(r); user == nil || user.Role != roleAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "请使用管理员账号管理分类模板"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		roots := make([]categoryTemplateRoot, 0, len(lib.rootPaths()))
		for i, dir := range lib.rootPaths() {
			roots = append(roots, readCategoryTemplateRoot(i, dir))
		}
		writeJSON(w, http.StatusOK, map[string]any{"roots": roots, "groups": categoryTemplate(), "modelFolders": defaultSubRows()})
	case http.MethodPost:
		var body struct {
			Root   *int     `json:"root"`
			Paths  []string `json:"paths"`
			Finish bool     `json:"finish"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "分类选项格式错误"})
			return
		}
		dirs, err := categoryTemplateSelection(body.Paths)
		if err != nil || len(dirs) > 0 && (body.Root == nil || *body.Root < 0 || *body.Root >= len(lib.rootPaths())) {
			msg := "请选择有效的授权目录"
			if err != nil {
				msg = err.Error()
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}
		fileOpsMu.Lock()
		defer fileOpsMu.Unlock()
		if r.Context().Err() != nil {
			return
		}
		created := []string{}
		if len(dirs) > 0 {
			created, err = lib.createCategoryTemplate(*body.Root, dirs)
			if err != nil {
				msg := err.Error()
				if len(created) > 0 {
					msg = fmt.Sprintf("已创建 %d 个文件夹。%s", len(created), msg)
				}
				writeJSON(w, http.StatusConflict, map[string]any{"error": msg, "created": created})
				return
			}
		}
		if body.Finish {
			lib.mu.Lock()
			next := lib.settings
			if next.CategorySetupPending {
				next.CategorySetupPending = false
				err = writeJSONAtomic(lib.dataPath("settings.json"), next)
				if err == nil {
					lib.settings = next
				}
			}
			lib.mu.Unlock()
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "无法保存分类引导进度，请重试"})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"created": created})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持此请求方式"})
	}
}
