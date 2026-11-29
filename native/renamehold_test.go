package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 绑定后要改名的素材：改名前后台的补封面、补商品图、说明回写都跳过它（不然会按旧文件名写出一个「仅图片」素材）；放开后照常补
func TestRenameHoldBlocksBackfill(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Avatars/Seraphina_v1-02.zip")
	lib := newTestLibrary(t, root)
	item := findItem(t, lib, "Seraphina_v1-02")
	lib.boothCache["5597214"] = &boothInfo{Status: "ok", Name: "Seraphina", IntroVer: boothIntroVer, ImagesVer: 1, Images: []string{"https://booth.pximg.net/a.jpg"}}

	lib.mu.Lock()
	item.Booth = "5597214"
	lib.holdForRenameLocked(item.ID)
	lib.mu.Unlock()

	if lib.nextCoverItem() != nil || lib.nextGalleryItem() != nil || lib.nextNoteBackfill() != "" {
		t.Fatal("等改名的素材，后台不应挑它补图、补说明")
	}
	lib.fillCover(item)
	lib.fillGallery(item)
	lib.writeNotesFor("5597214")
	if entries, _ := os.ReadDir(filepath.Join(root, "Avatars")); len(entries) != 1 {
		t.Fatalf("改名前不应按旧文件名写出任何文件：%d 个", len(entries))
	}

	lib.releaseRename(item.ID)
	if lib.nextCoverItem() != item || lib.nextNoteBackfill() != "5597214" {
		t.Fatal("放开后应照常补")
	}
}
