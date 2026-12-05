package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// 调用方持有 lib.mu。只沿用已确认商品号、唯一且独立的商品目录；名称疑似匹配不参与。
func (lib *library) ownedBoundDir(booth string, vis *visibility) string {
	if booth == "" || lib.index == nil {
		return ""
	}
	var items []*Item
	for _, item := range lib.index.Items {
		if item.Booth == booth && vis.allows(lib, item) {
			items = append(items, item)
		}
	}
	return ownedProductDir(items)
}

func ownedProductDir(items []*Item) string {
	dir := ""
	for _, item := range items {
		if item.Base == "" || item.Base == "." || len(item.Parts) > 0 ||
			(item.Kind != "folder" && item.Kind != "extracted" && item.Kind != "pack") {
			return ""
		}
		p := treePath(item.Root, item.Base)
		if dir != "" && dir != p {
			return ""
		}
		dir = p
	}
	return dir
}

// 不创建失踪目录，也不跟随越出授权根目录的符号链接。排队后移动/解绑时要求重新发起。
func (lib *library) checkOwnedExisting(d *boothDownload) error {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.ownedBoundDir(d.Booth, nil) != d.Target {
		return errors.New("原商品目录已变化，请刷新清单后重新下载")
	}
	root, rel, err := lib.parseTreePath(d.Target)
	if err != nil {
		return err
	}
	base, err := filepath.EvalSymlinks(lib.rootPaths()[root])
	if err != nil {
		return errors.New("原商品目录不可用，请刷新清单后重新下载")
	}
	dest, err := filepath.EvalSymlinks(displayPath(lib.rootPaths()[root], rel))
	if err != nil {
		return errors.New("原商品目录已不存在，请刷新清单后重新下载")
	}
	inside, err := filepath.Rel(base, dest)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) || filepath.IsAbs(inside) {
		return errors.New("原商品目录不在授权目录内")
	}
	if st, err := os.Stat(dest); err != nil || !st.IsDir() {
		return errors.New("原商品目录已不存在，请刷新清单后重新下载")
	}
	return nil
}
