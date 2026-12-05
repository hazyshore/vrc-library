package main

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// 换绑 / 解除 Booth 号时，把按旧商品号写进素材文件夹的东西删掉，之后按新商品号重新补：
//   - 下载说明里应用写的 BOOTH 区块（整份说明都是应用写的就清空；自己写的内容保留）；
//   - 应用下载的商品图：「Booth-旧号-NN.jpg」「名字 [BOOTH-NN].jpg」；
//   - 同名配对补的那张同名预览图：只有和旧商品的第一张图一模一样时才删（自己放的预览图不动）。

var galleryMarked = regexp.MustCompile(`\s\[BOOTH-\d+\]\.[A-Za-z]+$`)

type boothPurge struct {
	Images int  `json:"images"` // 删掉的商品图
	Note   bool `json:"note"`   // 下载说明里删掉了旧的 BOOTH 资料
}

func (lib *library) purgeBoothData(item *Item, oldID string) boothPurge {
	var out boothPurge
	lib.mu.RLock()
	if item.Root >= len(lib.rootPaths()) || oldID == "" {
		lib.mu.RUnlock()
		return out
	}
	base := displayPath(lib.rootPaths()[item.Root], item.Base)
	images := append([]string(nil), item.Images...)
	var firstURL string
	if info := lib.boothCache[oldID]; info != nil && len(info.Images) > 0 {
		firstURL = info.Images[0]
	}
	lib.mu.RUnlock()

	beginOwnWrite()
	defer endOwnWrite()
	defer lib.touchWatch(item.Root, item.Base)

	var deletedNote string
	out.Note, deletedNote = lib.purgeOwnNote(item, base, oldID)

	ownPrefix := "booth-" + strings.ToLower(oldID) + "-"
	pairCover := ""
	if item.Kind == "pair" || item.Kind == "folder" && len(item.Files) == 1 {
		pairCover = pairStem(item.Files[0].Name, strings.ToLower(filepath.Ext(item.Files[0].Name)))
	}
	var removed []string
	for _, name := range images {
		file := path.Base(name)
		stem := strings.TrimSuffix(file, path.Ext(file))
		ours := strings.HasPrefix(strings.ToLower(file), ownPrefix) || galleryMarked.MatchString(file)
		if !ours && pairCover != "" && stem == pairCover && firstURL != "" {
			ours = sameAsRemote(filepath.Join(base, filepath.FromSlash(name)), firstURL)
		}
		if !ours {
			continue
		}
		if err := os.Remove(filepath.Join(base, filepath.FromSlash(name))); err != nil && !os.IsNotExist(err) {
			log.Printf("换绑：删除旧商品图 %s 失败：%v", name, err)
			continue
		}
		removed = append(removed, name)
	}
	out.Images = len(removed)

	// 内存里的素材也去掉这些图，后面的改名、补封面按现状来；旧商品号的补图记录清掉
	gone := map[string]bool{}
	for _, name := range removed {
		gone[name] = true
	}
	lib.mu.Lock()
	for _, it := range lib.currentItems(item) {
		kept := it.Images[:0:0]
		for _, name := range it.Images {
			if !gone[name] {
				kept = append(kept, name)
			}
		}
		it.Images = kept
		if deletedNote != "" {
			notes := it.Notes[:0:0]
			for _, n := range it.Notes {
				if n != deletedNote {
					notes = append(notes, n)
				}
			}
			it.Notes = notes
		}
		if gone[it.Cover] {
			it.Cover = ""
			if len(kept) > 0 {
				it.Cover = kept[0]
			}
		}
	}
	delete(lib.coverTried, item.ID)
	delete(lib.galleryTried, galleryKey(item))
	if info := lib.boothCache[oldID]; info != nil {
		delete(info.GalleryDone, galleryKey(item))
	}
	lib.mu.Unlock()
	if out.Images > 0 || out.Note {
		log.Printf("换绑：「%s」删掉了 Booth #%s 的 %d 张商品图%s", item.Title, oldID, out.Images, map[bool]string{true: "和下载说明里的资料", false: ""}[out.Note])
	}
	return out
}

// purgeOwnNote：去掉下载说明里应用写的 BOOTH 区块；整份都是应用写的（标题 + 旧商品链接）就清空。
func (lib *library) purgeOwnNote(item *Item, base, oldID string) (changed bool, deleted string) {
	name, create := noteTarget(item)
	if create {
		return false, ""
	}
	file := filepath.Join(base, name)
	data, err := os.ReadFile(file)
	if err != nil || len(data) > maxNoteSize {
		return false, ""
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\r\n", "\n")
	info, _, rest := parseBoothBlock(text)
	// 应用新建说明时写的开头：「标题\n\nBOOTH：\n链接」（标题是当时的名字，之后可能改过名）
	own := regexp.MustCompile(`^[^\n]*\n\nBOOTH：\nhttps://booth\.pm/(?:[a-z-]+/)?items/` + regexp.QuoteMeta(oldID) + `$`)
	if own.MatchString(strings.TrimSpace(rest)) {
		// 整份都是应用写的：删掉，绑定新商品号后重新写一份
		if err := os.Remove(file); err != nil {
			log.Printf("换绑：删除下载说明 %s 失败：%v", file, err)
			return false, ""
		}
		return true, name
	}
	if info == nil {
		return false, ""
	}
	next := strings.ReplaceAll(strings.TrimRight(rest, "\n \t")+"\n", "\n", "\r\n")
	if err := writeBytesAtomic(file, []byte(next)); err != nil {
		log.Printf("换绑：清理下载说明 %s 失败：%v", file, err)
		return false, ""
	}
	return true, ""
}

// sameAsRemote：本地文件和 BOOTH 上的图片内容完全一样（补封面时是原样保存的）。读不到就当不一样，不删。
func sameAsRemote(file, url string) bool {
	local, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	response, err := boothGetImage(url)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	remote, err := io.ReadAll(io.LimitReader(response.Body, maxCoverBytes+1))
	return err == nil && bytes.Equal(local, remote)
}
