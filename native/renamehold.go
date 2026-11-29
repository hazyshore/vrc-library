package main

import "time"

// 「绑定后重命名」：绑定时素材马上有了 Booth 号，但要先去 BOOTH 取商品名（按节奏要等几秒）才改名。
// 这段时间里后台的说明回写、补封面、补商品图会按旧文件名写出「旧名-下载说明.txt」和商品图，
// 改名只带走压缩包，旧名的文件就留下来变成一个「仅图片」素材。所以改名前先把素材挂起：后台挑素材时跳过它。
// 改名后素材 ID 跟着文件名变，旧 ID 的挂起到期自然失效；没改成时立刻放开，按原名补。

const renameHoldFor = 2 * time.Minute

// holdForRenameLocked：调用方持有 lib.mu 写锁。
func (lib *library) holdForRenameLocked(id string) {
	if lib.renameHold == nil {
		lib.renameHold = map[string]time.Time{}
	}
	now := time.Now()
	for k, until := range lib.renameHold {
		if now.After(until) {
			delete(lib.renameHold, k)
		}
	}
	lib.renameHold[id] = now.Add(renameHoldFor)
}

func (lib *library) releaseRename(id string) {
	lib.mu.Lock()
	delete(lib.renameHold, id)
	lib.mu.Unlock()
}

// renameHeldLocked：这个素材是不是在等改名。调用方持有 lib.mu（读锁即可）。
func (lib *library) renameHeldLocked(id string) bool {
	until, ok := lib.renameHold[id]
	return ok && time.Now().Before(until)
}
