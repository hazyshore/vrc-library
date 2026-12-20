package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type storeChange struct {
	Key     string `json:"key"`
	Product string `json:"product"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Size    int64  `json:"size"`
}
type storeQueueItem struct {
	storeChange
	State    string `json:"state"`
	Received int64  `json:"received"`
}
type storeTaskStatus struct {
	Queue      []storeQueueItem `json:"queue,omitempty"`
	Running    bool             `json:"running"`
	Message    string           `json:"message"`
	Checked    int64            `json:"checked"`
	Changes    []storeChange    `json:"changes"`
	Downloaded int              `json:"downloaded"`
	Failed     int              `json:"failed"`
	Skipped    int              `json:"skipped"`
	Problem    string           `json:"problem,omitempty"`
}
type storeFileJob struct {
	pending     pendingStoreQueue
	pendingPath string
	mu          sync.Mutex
	status      storeTaskStatus
	cancel      context.CancelFunc
}

func (lib *library) itchData(a *account, kind string) string {
	return lib.dataPath(fmt.Sprintf("itch-%s-%x.json", kind, sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", a.Name, a.Created)))))
}

func (lib *library) itchJobFor(a *account) *storeFileJob {
	j, _ := lib.storeFileJobs.LoadOrStore(lib.itchData(a, "account"), &storeFileJob{})
	return j.(*storeFileJob)
}
func (j *storeFileJob) begin(cancel context.CancelFunc) bool {
	return j.beginTask(cancel, nil)
}

func (j *storeFileJob) beginTask(cancel context.CancelFunc, projects map[string]bool) bool {
	return j.beginSelection(cancel, projects, nil)
}

func (j *storeFileJob) beginSelection(cancel context.CancelFunc, projects map[string]bool, keys []string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.Running {
		return false
	}
	j.cancel = cancel
	var retained []storeChange
	var queue []storeQueueItem
	chosen := make(map[string]bool, len(keys))
	for _, key := range keys {
		chosen[key] = true
	}
	if len(projects) > 0 {
		for _, change := range j.status.Changes {
			project, _, _ := strings.Cut(change.Key, "/")
			if chosen[change.Key] {
				queue = append(queue, storeQueueItem{storeChange: change, State: "queued"})
			}
			if !projects[project] {
				retained = append(retained, change)
			}
		}
	}
	j.status = storeTaskStatus{Running: true, Queue: queue, Changes: retained, Message: "正在同步已拥有商品…", Checked: time.Now().Unix()}
	return true
}
func (j *storeFileJob) finish(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.Running = false
	j.cancel = nil
	if j.pendingPath != "" {
		j.pending.Auto = false
		if saveErr := j.savePending(); saveErr != nil {
			err = errors.New("保存未完成队列失败")
		}
		j.pendingPath = ""
	}
	for i, item := range j.status.Queue {
		if item.State == "queued" || item.State == "downloading" {
			j.status.Queue[i].State = "failed"
			if errors.Is(err, context.Canceled) {
				j.status.Queue[i].State = "stopped"
			}
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		j.status.Message = "已停止，已完成的下载已保留"
	case errors.Is(err, context.DeadlineExceeded):
		j.status.Message = "任务超时，可重试"
	case err != nil:
		j.status.Message = err.Error()
	case j.status.Failed > 0:
		j.status.Message = "部分商品未完成，请检查后重试"
	default:
		j.status.Message = "同步完成"
	}
}

func (lib *library) itchToken(a *account) string {
	token, _ := lib.readItchSecret(lib.itchData(a, "account"))
	return token
}

func (lib *library) scheduleItchSync(a *account) {
	if !fileExistsPath(lib.itchData(a, "account")) {
		return
	}
	job := lib.itchJobFor(a)
	job.mu.Lock()
	due := !job.status.Running && time.Since(time.Unix(job.status.Checked, 0)) >= ownedSyncInterval
	job.mu.Unlock()
	if due {
		lib.startItchJob(a, job, itchRequest{Action: "check"})
	}
}

type itchRequest struct {
	Action, Token, Target string
	Files                 []string
	projects              map[string]bool
}

func (lib *library) handleItchOwned(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	me := currentUser(r)
	if me == nil || me.Role == roleGuest || !me.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源权限"})
		return
	}
	j := lib.itchJobFor(me)
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var b itchRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if b.Action == "resume" {
			if !me.can(permUpload) {
				writeJSON(w, 403, map[string]string{"error": "需要上传权限"})
				return
			}
			q, err := lib.resumeSelection(me, "itch")
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			b.Action, b.Target, b.Files = "download", q.Target, q.Files
			j.restoreChanges(q)
		}
		switch b.Action {
		case "stop", "disconnect":
			j.mu.Lock()
			if j.cancel != nil {
				j.cancel()
			}
			var err error
			if b.Action == "disconnect" {
				j.pendingPath = ""
				_ = os.Remove(lib.storeQueuePath(me, "itch"))
				storeSecretMu.Lock()
				err = os.Remove(lib.itchData(me, "account"))
				storeSecretMu.Unlock()
			}
			j.mu.Unlock()
			if err != nil && !os.IsNotExist(err) {
				writeJSON(w, 500, map[string]string{"error": "清除自动同步密钥失败"})
				return
			}
		case "enable", "check", "download":
			if b.Action == "download" {
				if !me.can(permUpload) {
					writeJSON(w, 403, map[string]string{"error": "下载到素材库需要上传权限"})
					return
				}
				if _, err := lib.storeDestination(me, b.Target); err != nil {
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
				if len(b.Files) == 0 || len(b.Files) > 500 {
					writeJSON(w, 400, map[string]string{"error": "请选 1 至 500 个文件"})
					return
				}
			}
			b.Token = strings.TrimSpace(b.Token)
			if b.Token == "" {
				b.Token = lib.itchToken(me)
			}
			if b.Token == "" || len(b.Token) > 4096 || strings.ContainsAny(b.Token, "\n\r") {
				writeJSON(w, 400, map[string]string{"error": "请填写 itch.io API 密钥"})
				return
			}
			if b.Action == "download" {
				b.projects = map[string]bool{}
				for _, key := range b.Files {
					id, _, ok := strings.Cut(key, "/")
					if !ok || !catalogDigits.MatchString(id) {
						writeJSON(w, 400, map[string]string{"error": "文件标识无效，请重新检查"})
						return
					}
					b.projects[id] = true
				}
			}
			if !lib.startItchJob(me, j, b) {
				writeJSON(w, 409, map[string]string{"error": "已有 itch.io 任务正在进行"})
				return
			}
		default:
			writeJSON(w, 400, map[string]string{"error": "未知操作"})
			return
		}
	default:
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	status := j.snapshot(me.Streamer)
	token, keyErr := lib.readItchSecret(lib.itchData(me, "account"))
	if keyErr != nil && !status.Running {
		status.Message = keyErr.Error()
	}
	writeJSON(w, 200, map[string]any{"pending": len(lib.readStoreQueue(me, "itch").Files), "auto": token != "", "task": status})
}

func (lib *library) startItchJob(a *account, j *storeFileJob, b itchRequest) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	if !j.beginSelection(cancel, b.projects, b.Files) {
		cancel()
		return false
	}
	if b.Token == "" {
		b.Token = lib.itchToken(a)
		if b.Token == "" {
			cancel()
			j.finish(context.Canceled)
			return false
		}
	}
	if b.Action == "download" {
		if err := lib.prepareStoreQueue(a, "itch", b.Target, "", b.Files, b.Token == lib.itchToken(a), j); err != nil {
			cancel()
			j.finish(errors.New("无法保存下载队列，请检查数据目录"))
			return true
		}
	}
	go func() {
		defer cancel()
		err := lib.runItchJob(ctx, a, j, b)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		j.finish(err)
	}()
	return true
}

func (lib *library) currentStoreUser(a *account, download bool) bool {
	current := lib.accounts.userByName(a.Name)
	return current != nil && current.Created == a.Created && !current.Disabled && current.Role != roleGuest && current.can(permBooth) && (!download || current.can(permUpload))
}

func (lib *library) runItchJob(ctx context.Context, a *account, j *storeFileJob, b itchRequest) error {
	fresh, err := lib.syncItchShelf(ctx, a, b.Token)
	if err != nil {
		return err
	}
	if b.Action == "enable" {
		j.mu.Lock()
		if ctx.Err() == nil {
			err = lib.saveItchToken(a, b.Token)
		}
		j.mu.Unlock()
		if err != nil {
			return errors.New("已读取清单，但自动同步密钥保存失败")
		}
	}
	records, err := lib.itchRecords(a)
	if err != nil {
		return err
	}
	selected := map[string]bool{}
	if b.Action == "download" {
		for _, key := range b.Files {
			selected[key] = true
		}
	}
	var refs []string
	for ref, e := range fresh {
		if len(b.projects) > 0 && !b.projects[strconv.FormatInt(e.GameID, 10)] {
			continue
		}
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	downloaded := false
	defer func() {
		if downloaded {
			ownedRescan(lib)
		}
	}()
	for idx, ref := range refs {
		if idx > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !lib.currentStoreUser(a, b.Action == "download") {
			return errors.New("账号或权限已变更，任务已停止")
		}
		e := fresh[ref]
		j.mu.Lock()
		j.status.Message = fmt.Sprintf("正在核对文件 %d / %d", idx+1, len(refs))
		j.mu.Unlock()
		if a.Streamer && streamAdultText(e.Name) {
			continue
		}
		files, err := itchUploads(ctx, b.Token, e)
		if err != nil {
			if errors.Is(err, errItchAuth) || errors.Is(err, errItchLimit) {
				return err
			}
			j.problem(err)
			continue
		}
		for _, file := range files {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !file.supported() || a.Streamer && streamAdultText(file.Filename) {
				j.mu.Lock()
				j.status.Skipped++
				j.mu.Unlock()
				continue
			}
			id := file.recordID(e)
			change := file.compare(ctx, lib, e, records[id])
			if change.Kind == "" {
				delete(selected, change.Key)
				j.queueState(change.Key, "skipped")
				continue
			}
			if selected[change.Key] {
				j.queueState(change.Key, "downloading")
				delete(selected, change.Key)
				j.mu.Lock()
				j.status.Message = fmt.Sprintf("正在下载第 %d 个文件", j.status.Downloaded+1)
				j.mu.Unlock()
				receipt, err := lib.downloadItch(ctx, a, b.Target, b.Token, e, file, func(n int64) { j.queueProgress(change.Key, n) })
				if err == nil {
					downloaded = true
					records[id] = receipt
					if err := writeJSONAtomic(lib.itchData(a, "files"), records); err != nil {
						return errors.New("文件已下载，但保存版本记录失败")
					}
					j.mu.Lock()
					j.status.Downloaded++
					if receipt.Warning != "" {
						j.status.Problem = receipt.Warning
						j.status.Failed++
					}
					j.mu.Unlock()
					j.queueState(change.Key, "done")
					continue
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				j.queueState(change.Key, "failed")
				if errors.Is(err, errItchAuth) || errors.Is(err, errItchLimit) {
					return err
				}
				j.problem(err)
			}
			j.mu.Lock()
			j.status.Changes = append(j.status.Changes, change)
			j.mu.Unlock()
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(selected) > 0 {
		return errors.New("所选文件已变化或暂时无法读取，请核对最新清单")
	}
	return nil
}
func (j *storeFileJob) problem(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status.Failed++
	j.status.Problem = err.Error()
}

func (j *storeFileJob) snapshot(streamer bool) storeTaskStatus {
	j.mu.Lock()
	status := j.status
	status.Changes = append([]storeChange(nil), status.Changes...)
	status.Queue = append([]storeQueueItem(nil), status.Queue...)
	j.mu.Unlock()
	if streamer {
		filtered := status.Changes[:0]
		for _, change := range status.Changes {
			if !streamAdultText(change.Product + " " + change.Name) {
				filtered = append(filtered, change)
			}
		}
		status.Changes = filtered
		visible := status.Queue[:0]
		for _, q := range status.Queue {
			if !streamAdultText(q.Product + " " + q.Name) {
				visible = append(visible, q)
			}
		}
		status.Queue = visible
	}
	return status
}
