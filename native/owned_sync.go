package main

import (
	"context"
	"errors"
	"time"
)

const ownedSyncInterval = 6 * time.Hour

func (lib *library) ownedSyncLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		lib.syncDuePurchases()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (lib *library) syncDuePurchases() {
	for _, user := range lib.accounts.names() {
		me := lib.accounts.userByName(user)
		if me == nil || me.Disabled || me.Role == roleGuest {
			continue
		}
		a := lib.boothAccount(user)
		if a.AutoSync && a.AutoOwner == me.Created && a.Cookie != "" && time.Since(time.Unix(a.Checked, 0)) >= ownedSyncInterval {
			lib.startBoothOwnedSync(user)
		}
		if me.can(permBooth) {
			lib.scheduleItchSync(me)
			lib.scheduleGumroad(me)
			lib.schedulePayhip(me)
		}
	}
}

// BOOTH 清单只给文件名和下载编号。相同文件名换了编号也要提示，直到该版本成功落盘。
func compareBoothFiles(previous boothOwnedSaved, items []boothOwned) {
	if previous.Synced == 0 {
		return
	}
	old := make(map[string][]boothOwnedFile, len(previous.Items))
	for _, it := range previous.Items {
		old[it.ID] = it.Files
	}
	for _, it := range items {
		byID := map[string]boothOwnedFile{}
		byName := map[string]bool{}
		for _, f := range old[it.ID] {
			byID[f.ID] = f
			byName[ownedFileKey(f.Name)] = true
		}
		for i, f := range it.Files {
			before, known := byID[f.ID]
			switch {
			case known && before.Name == f.Name:
				it.Files[i].Change = before.Change
				it.Files[i].SavedName = before.SavedName
			case known || byName[ownedFileKey(f.Name)]:
				it.Files[i].Change = "updated"
			default:
				it.Files[i].Change = "new"
			}
		}
	}
}

// 下载和同步可能交叠。只确认下载编号仍然匹配的版本，已发布的清单快照保持只读。
func (lib *library) recordOwnedDownload(d *boothDownload, name string) error {
	boothOwnedState.Lock()
	defer boothOwnedState.Unlock()
	st := lib.loadOwnedStateLocked(d.User)
	for i, it := range st.saved.Items {
		if it.ID != d.Booth {
			continue
		}
		for j, f := range it.Files {
			if f.ID != d.File || f.Name != d.Name {
				continue
			}
			if f.Change == "" && firstNonEmpty(f.SavedName, f.Name) == name {
				return nil
			}
			next := st.saved
			next.Items = append([]boothOwned(nil), next.Items...)
			files := append([]boothOwnedFile(nil), it.Files...)
			files[j].Change = ""
			files[j].SavedName = name
			next.Items[i].Files = files
			if err := writeJSONAtomic(lib.ownedPath(d.User), next); err != nil {
				return errors.New("文件已下载，保存版本记录失败")
			}
			st.setSaved(next)
			return nil
		}
	}
	return nil
}
