package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// 应用数据备份：设置（别名、我的模型、手动指定的文件夹、忽略的更新…）、入库时间、移动记录、BOOTH 资料缓存。
//   - 设置 → 备份 可以导出成文件、从文件导入；
//   - 自动备份：每天一次，写进第一个授权目录下的隐藏文件夹 .vrc-library（扫描时不显示），
//     重装应用、应用数据丢失后，可以从这里一键恢复。保留最新一份，另有 4 个按周轮换的位置（覆盖写入，不删除文件）。

const (
	backupDirName  = ".vrc-library"
	backupLatest   = "backup-latest.json.gz"
	backupInterval = 24 * time.Hour
	backupKeep     = 4
)

type backupFile struct {
	App      string                `json:"app"`
	Version  string                `json:"version"`
	Created  time.Time             `json:"created"`
	Settings settings              `json:"settings"`
	Added    map[string]int64      `json:"added"`       // 素材 ID → 入库时间
	ByFile   map[string]int64      `json:"addedByFile"` // 第一个压缩包（名称 + 大小）→ 入库时间，移动后也能认出来
	Moves    []*moveBatch          `json:"moves,omitempty"`
	Booth    map[string]*boothInfo `json:"booth,omitempty"`
	Items    int                   `json:"items"`
}

func (lib *library) makeBackup() ([]byte, error) {
	lib.mu.RLock()
	b := backupFile{App: "vrc-library", Version: version, Created: time.Now(), Settings: lib.settings,
		Added: map[string]int64{}, ByFile: map[string]int64{}, Booth: lib.boothCache}
	if lib.index != nil {
		b.Items = len(lib.index.Items)
		for _, item := range lib.index.Items {
			if item.Added == 0 {
				continue
			}
			b.Added[item.ID] = item.Added
			if key := contentKey(item); key != "" {
				b.ByFile[key] = item.Added
			}
		}
	}
	data, err := json.Marshal(b)
	lib.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	// 移动记录单独读（不在锁里）
	var withMoves backupFile
	_ = json.Unmarshal(data, &withMoves)
	withMoves.Moves = lib.loadMoves()
	if data, err = json.Marshal(withMoves); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(data); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func parseBackup(data []byte) (*backupFile, error) {
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if data, err = io.ReadAll(io.LimitReader(zr, 512<<20)); err != nil {
			return nil, err
		}
	}
	var b backupFile
	if err := json.Unmarshal(data, &b); err != nil || b.App != "vrc-library" {
		return nil, errors.New("不是 VRC 素材库的备份文件")
	}
	return &b, nil
}

type restoreResult struct {
	Added int `json:"added"` // 恢复了入库时间的素材数
	Booth int `json:"booth"` // 补回的 BOOTH 资料数
	Moves int `json:"moves"`
}

// restoreBackup：设置整体换成备份里的；入库时间、BOOTH 资料只补不覆盖较新的；移动记录在当前为空时恢复。
func (lib *library) restoreBackup(b *backupFile) (restoreResult, error) {
	var res restoreResult
	lib.mu.Lock()
	lib.settings = b.Settings
	setNoBoothDirs(lib.currentNoBoothDirs(), lib.settings.NoBoothFolderPaths)
	if lib.index != nil {
		lib.applyBinds(lib.index.Items)
		lib.applySources(lib.index.Items)
	}
	for id, info := range b.Booth {
		if cur := lib.boothCache[id]; cur == nil || (cur.Status != "ok" && info.Status == "ok") {
			lib.boothCache[id] = info
			res.Booth++
		}
	}
	var index *Index
	if lib.index != nil {
		for _, item := range lib.index.Items {
			at := b.Added[item.ID]
			if at == 0 {
				at = b.ByFile[contentKey(item)]
			}
			if at != 0 && at != item.Added {
				item.Added = at
				res.Added++
			}
		}
		sortByAdded(lib.index.Items)
		lib.index.AddedTracked = true
		lib.order = workOrder(lib.index.Items, lib.fresh)
		index = lib.index
	}
	lib.mu.Unlock()
	if err := lib.saveSettings(); err != nil {
		return res, fmt.Errorf("设置保存失败：%v", err)
	}
	lib.saveBooth()
	if index != nil {
		lib.mu.RLock()
		err := writeJSONAtomic(lib.indexPath(), index)
		lib.mu.RUnlock()
		if err != nil {
			return res, fmt.Errorf("索引保存失败：%v", err)
		}
	}
	if len(lib.loadMoves()) == 0 && len(b.Moves) > 0 {
		if err := lib.saveMoves(b.Moves); err == nil {
			res.Moves = len(b.Moves)
		}
	}
	go func() {
		lib.rematch()
		select {
		case lib.boothWake <- struct{}{}:
		default:
		}
	}()
	return res, nil
}

/* ---------- 自动备份到资源库 ---------- */

func (lib *library) backupDir() string {
	if len(lib.rootPaths()) == 0 {
		return ""
	}
	if deployment == fnosTestDeployment {
		return filepath.Join(lib.rootPaths()[0], ".vrc-library-test")
	}
	return filepath.Join(lib.rootPaths()[0], backupDirName)
}

// autoBackupLoop：启动 10 分钟后、之后每天备份一次。
func (lib *library) autoBackupLoop() {
	time.Sleep(10 * time.Minute)
	for {
		if !lib.scanBusy() {
			lib.mu.RLock()
			off := lib.settings.NoAutoBackup || lib.index == nil
			lib.mu.RUnlock()
			if !off {
				if err := lib.writeLibraryBackup(); err != nil {
					lib.support.record(supportIssue("自动备份", err.Error()))
					log.Printf("自动备份失败：%v", err)
				}
			}
		}
		time.Sleep(backupInterval)
	}
}

func (lib *library) writeLibraryBackup() error {
	dir := lib.backupDir()
	if dir == "" {
		return errors.New("没有授权目录")
	}
	data, err := lib.makeBackup()
	if err != nil {
		return err
	}
	beginOwnWrite()
	defer endOwnWrite()
	defer lib.touchWatch(0, "")
	if err := os.MkdirAll(dir, 0o775); err != nil {
		lib.setBackupState("", err)
		return err
	}
	if err := writeBytesAtomic(filepath.Join(dir, backupLatest), data); err != nil {
		lib.setBackupState("", err)
		return err
	}
	// 按周轮换的 4 个位置：第 N 周写 backup-week-(N%4+1)，覆盖同名旧文件，不删除任何文件
	_, week := time.Now().ISOWeek()
	_ = writeBytesAtomic(filepath.Join(dir, fmt.Sprintf("backup-week-%d.json.gz", week%backupKeep+1)), data)
	lib.setBackupState(time.Now().Format(time.RFC3339), nil)
	return nil
}

func (lib *library) setBackupState(at string, err error) {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	if err != nil {
		lib.backupError = "自动备份失败：" + err.Error()
		if os.IsPermission(err) || isPermissionError(err) {
			lib.backupError = "授权目录是只读的，无法把备份写进资源库。把授权改为「读写」并重启应用。"
		}
		return
	}
	lib.backupError = ""
	lib.settings.LastBackup = at
}

// Test packages used the production backup slot before gaining a separate directory.
func (lib *library) libraryBackupPath() string {
	dir := lib.backupDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, backupLatest)
	if deployment == fnosTestDeployment {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return filepath.Join(lib.rootPaths()[0], backupDirName, backupLatest)
		}
	}
	return path
}

// libraryBackupInfo：资源库里现有备份的时间与素材数（读文件头部，不整份解析）。
func (lib *library) libraryBackupInfo() map[string]any {
	path := lib.libraryBackupPath()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	b, err := parseBackup(data)
	if err != nil {
		return nil
	}
	return map[string]any{"created": b.Created, "items": b.Items, "version": b.Version}
}

/* ---------- 接口 ---------- */

// handleBackup：GET 导出；POST 导入（上传的文件，或 {"source":"library"} 从资源库里的备份恢复）。
func (lib *library) handleBackup(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if r.URL.Query().Get("info") == "1" {
			lib.mu.RLock()
			out := map[string]any{"auto": !lib.settings.NoAutoBackup, "last": lib.settings.LastBackup, "error": lib.backupError,
				"dir": filepath.ToSlash(lib.backupDir()), "fresh": lib.freshInstall}
			lib.mu.RUnlock()
			out["library"] = lib.libraryBackupInfo()
			writeJSON(w, 200, out)
			return
		}
		data, err := lib.makeBackup()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="vrc-library-backup-%s.json.gz"`, time.Now().Format("20060102")))
		_, _ = w.Write(data)
	case http.MethodPost:
		var data []byte
		var err error
		if r.URL.Query().Get("source") == "library" {
			data, err = os.ReadFile(lib.libraryBackupPath())
		} else if r.URL.Query().Get("now") == "1" {
			if err := lib.writeLibraryBackup(); err != nil {
				writeJSON(w, 500, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		} else {
			data, err = io.ReadAll(io.LimitReader(r.Body, 256<<20))
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": "读取备份失败：" + err.Error()})
			return
		}
		b, err := parseBackup(data)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		res, err := lib.restoreBackup(b)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		lib.mu.Lock()
		lib.freshInstall = false
		lib.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "result": res, "created": b.Created})
	default:
		writeJSON(w, 405, map[string]string{"error": "不支持"})
	}
}
