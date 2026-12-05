package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type migrationPlan struct {
	Targets []string        `json:"targets"`
	Present map[string]bool `json:"present"`
}
type migrationTicket struct {
	Token string
	User  string
}

func migrationTargets(m migrationManifest) []string {
	var names []string
	for _, group := range m.Groups {
		if group != "credentials" && group != "network" {
			names = append(names, migrationGroups[group]...)
		}
	}
	if containsString(m.Groups, "accounts") {
		// Sessions and BOOTH logins/caches belong to the identities being replaced.
		names = append(names, "sessions.json", "booth-owned", "booth-owned.json")
		if !m.Credentials {
			names = append(names, "booth-accounts.json", "booth-account.json")
		}
	}
	if m.Credentials {
		names = append(names, migrationSecrets...)
	}
	if containsString(m.Groups, "network") {
		names = append(names, "https.json", "tls")
	}
	if m.Version == 1 {
		names = append(names, "index.json")
	}
	return names
}
func existsMigration(path string) (bool, error) {
	_, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return false, nil
	}
	return e == nil, e
}

func prepareMigrationPlan(stage string, m migrationManifest) error {
	plan := migrationPlan{migrationTargets(m), map[string]bool{}}
	for _, name := range plan.Targets {
		ok, e := existsMigration(filepath.Join(stage, "new", name))
		if e != nil {
			return e
		}
		plan.Present[name] = ok
	}
	return writeJSONAtomic(filepath.Join(stage, "plan.json"), plan)
}

// Apply only on startup, before stores and workers can open the target files.
// Moving whole stores on the same filesystem also makes a partly completed
// install resumable. Every original stays under old/ until the final rename.
func applyPendingMigration(dir string) error {
	pending := filepath.Join(dir, migrationPending)
	b, e := os.ReadFile(filepath.Join(pending, "plan.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var plan migrationPlan
	if e = json.Unmarshal(b, &plan); e != nil {
		return e
	}
	allowed := migrationTargets(migrationManifest{Version: 1, Credentials: true, Groups: append(defaultMigrationGroups(true), "network")})
	for _, n := range plan.Targets {
		if !containsString(allowed, n) {
			return errors.New("迁移计划包含未知目标")
		}
	}
	old := filepath.Join(pending, "old")
	if e = os.MkdirAll(old, 0700); e != nil {
		return e
	}
	rollback := filepath.Join(pending, "rollback")
	reversing, e := existsMigration(rollback)
	if e != nil {
		return e
	}
	var failed error
	if !reversing {
		for _, name := range plan.Targets {
			dst, src, bak := filepath.Join(dir, name), filepath.Join(pending, "new", name), filepath.Join(old, name)
			staged, e := existsMigration(src)
			if e != nil {
				failed = e
				break
			}
			if plan.Present[name] && !staged {
				continue
			}
			saved, e := existsMigration(bak)
			if e != nil {
				failed = e
				break
			}
			if !saved {
				e = os.Rename(dst, bak)
				if e != nil && !os.IsNotExist(e) {
					failed = e
					break
				}
			}
			if staged {
				if e = os.Rename(src, dst); e != nil {
					failed = e
					break
				}
			}
		}
		if failed != nil {
			if e = os.WriteFile(rollback, []byte("rollback"), 0600); e != nil {
				return e
			}
			reversing = true
		}
	}
	if reversing {
		for i := len(plan.Targets) - 1; i >= 0; i-- {
			name := plan.Targets[i]
			dst, src, bak := filepath.Join(dir, name), filepath.Join(pending, "new", name), filepath.Join(old, name)
			staged, e := existsMigration(src)
			if e != nil {
				return e
			}
			if plan.Present[name] && !staged {
				if e = os.Rename(dst, src); e != nil {
					return e
				}
			}
			if e = os.Rename(bak, dst); e != nil && !os.IsNotExist(e) {
				return e
			}
		}
	}
	finished := filepath.Join(dir, migrationWork, "finished")
	if e = os.MkdirAll(filepath.Dir(finished), 0700); e != nil {
		return e
	}
	if e = os.Rename(pending, finished); e != nil {
		return e
	}
	result := map[string]any{"ok": !reversing, "at": time.Now().UTC()}
	if e = writeJSONAtomic(filepath.Join(dir, "migration-result.json"), result); e != nil {
		return e
	}
	if reversing {
		return fmt.Errorf("迁移失败，已恢复原数据：%v", failed)
	}
	return nil
}

func restoreMigrationDates(dir string, idx *Index) bool {
	if len(idx.Items) == 0 {
		return false
	}
	b, e := os.ReadFile(filepath.Join(dir, "migration-dates.json"))
	if e != nil {
		return false
	}
	var dates migrationDates
	if json.Unmarshal(b, &dates) != nil {
		return false
	}
	matched := false
	for _, item := range idx.Items {
		at := dates.IDs[item.ID]
		if at == 0 {
			at = dates.Files[contentKey(item)]
		}
		if at != 0 {
			matched = true
			item.Added = at
		}
	}
	if matched {
		sortByAdded(idx.Items)
	}
	return matched || len(dates.IDs)+len(dates.Files) == 0
}

func (lib *library) handleMigration(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(r) {
		writeJSON(w, 403, map[string]string{"error": "需要管理员权限"})
		return
	}
	migrationMu.Lock()
	defer migrationMu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	area := lib.dataPath(migrationWork)
	if e := os.MkdirAll(area, 0700); e != nil {
		writeJSON(w, 500, map[string]string{"error": "无法创建迁移暂存目录"})
		return
	}
	action := r.URL.Query().Get("action")
	fail := func(code int, e error) { writeJSON(w, code, map[string]string{"error": e.Error()}) }
	if action == "status" && r.Method == http.MethodGet {
		pending, err := existsMigration(lib.dataPath(migrationPending))
		if err != nil {
			fail(500, err)
			return
		}
		var last struct {
			OK bool      `json:"ok"`
			At time.Time `json:"at"`
		}
		b, _ := os.ReadFile(lib.dataPath("migration-result.json"))
		_ = json.Unmarshal(b, &last)
		writeJSON(w, 200, map[string]any{"pending": pending, "last": last})
		return
	}
	ticket := func(folder string) (migrationTicket, bool) {
		var t migrationTicket
		b, e := os.ReadFile(filepath.Join(folder, "ticket.json"))
		returnTicket := e == nil && json.Unmarshal(b, &t) == nil && t.User == currentUserName(r) && t.Token != "" && t.Token == r.URL.Query().Get("token")
		return t, returnTicket
	}
	if action == "download" && r.Method == http.MethodGet {
		folder := filepath.Join(area, "export")
		if _, ok := ticket(folder); !ok {
			fail(404, errors.New("下载已失效，请重新导出"))
			return
		}
		f, e := os.Open(filepath.Join(folder, "migration.zip"))
		if e != nil {
			fail(404, e)
			return
		}
		defer f.Close()
		st, e := f.Stat()
		if e != nil {
			fail(500, e)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="vrc-library-migration-`+time.Now().Format("20060102")+`.zip"`)
		http.ServeContent(w, r, "migration.zip", st.ModTime(), f)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if action == "cancel" {
		if e := os.RemoveAll(lib.dataPath(migrationPending)); e != nil {
			fail(500, e)
			return
		}
		writeJSON(w, 200, map[string]bool{"pending": false})
		return
	}
	if action == "confirm" {
		folder := filepath.Join(area, "preview")
		if _, ok := ticket(folder); !ok {
			fail(409, errors.New("请重新选择文件并预览"))
			return
		}
		if e := os.Rename(folder, lib.dataPath(migrationPending)); e != nil {
			fail(409, errors.New("无法安排恢复，请检查是否已有等待重启的迁移"))
			return
		}
		writeJSON(w, 200, map[string]bool{"pending": true})
		return
	}
	if action != "export" && action != "preview" {
		fail(400, errors.New("未知迁移操作"))
		return
	}
	if action == "preview" {
		if ok, e := existsMigration(lib.dataPath(migrationPending)); ok || e != nil {
			fail(409, errors.New("已有待执行的迁移，请先重启素材库"))
			return
		}
	}
	folder, e := os.MkdirTemp(area, "working-")
	if e != nil {
		fail(500, e)
		return
	}
	defer os.RemoveAll(folder)
	t := migrationTicket{Token: rand.Text(), User: currentUserName(r)}
	result := map[string]any{"token": t.Token}
	if action == "export" {
		var in struct {
			Password string
			Groups   []string
		}
		if e = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); e != nil {
			fail(400, errors.New("导出参数无效"))
			return
		}
		f, e := os.OpenFile(filepath.Join(folder, "migration.zip"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			fail(500, e)
			return
		}
		boardsMu.Lock()
		e = exportMigration(lib.dataDir, f, in.Password, version, in.Groups, lib.https)
		boardsMu.Unlock()
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			fail(400, e)
			return
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, migrationMax+(1<<20))
		mr, e := r.MultipartReader()
		if e != nil {
			fail(400, errors.New("请选择迁移 ZIP"))
			return
		}
		var password string
		hasFile := false
		for {
			part, e := mr.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				fail(400, e)
				return
			}
			switch part.FormName() {
			case "password":
				b, e := io.ReadAll(io.LimitReader(part, 1025))
				if e != nil || len(b) > 1024 {
					fail(400, errors.New("迁移口令过长"))
					return
				}
				password = string(b)
			case "file":
				if hasFile {
					fail(400, errors.New("只可选择一个迁移包"))
					return
				}
				hasFile = true
				f, e := os.OpenFile(filepath.Join(folder, "upload.zip"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if e != nil {
					fail(500, e)
					return
				}
				n, e := io.Copy(f, io.LimitReader(part, migrationMax+1))
				c := f.Close()
				if e != nil || c != nil || n > migrationMax {
					fail(400, errors.New("迁移包过大或上传失败"))
					return
				}
			default:
				fail(400, errors.New("未知表单字段"))
				return
			}
		}
		if !hasFile {
			fail(400, errors.New("请选择迁移 ZIP"))
			return
		}
		lib.accounts.mu.Lock()
		bootstrapSig := lib.accounts.AdminSig
		lib.accounts.mu.Unlock()
		st, m, e := stageMigration(filepath.Join(folder, "upload.zip"), filepath.Join(folder, "new"), password, bootstrapSig)
		if e != nil {
			fail(400, e)
			return
		}
		if e = os.Remove(filepath.Join(folder, "upload.zip")); e != nil {
			fail(500, e)
			return
		}
		if e = prepareMigrationPlan(folder, m); e != nil {
			fail(500, e)
			return
		}
		result["summary"], result["manifest"] = st, m
	}
	if e = writeJSONAtomic(filepath.Join(folder, "ticket.json"), t); e != nil {
		fail(500, e)
		return
	}
	dest := filepath.Join(area, action)
	if e = os.RemoveAll(dest); e == nil {
		e = os.Rename(folder, dest)
	}
	if e != nil {
		fail(500, e)
		return
	}
	time.AfterFunc(time.Hour, func() {
		migrationMu.Lock()
		defer migrationMu.Unlock()
		b, e := os.ReadFile(filepath.Join(dest, "ticket.json"))
		var current migrationTicket
		if e == nil && json.Unmarshal(b, &current) == nil && current.Token == t.Token {
			_ = os.RemoveAll(dest)
		}
	})
	writeJSON(w, 200, result)
}

func exportOfflineMigration(dir, dest, password string) error {
	f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	e = exportMigration(dir, f, password, "未知（离线数据目录）", nil, nil)
	c := f.Close()
	if e == nil {
		e = c
	}
	if e != nil {
		_ = os.Remove(dest)
	}
	return e
}
