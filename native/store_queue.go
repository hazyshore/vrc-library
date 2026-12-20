package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
)

// 只保存选中的版本、分类和账号作用域。恢复时重新读取授权和远端文件列表。
type pendingStoreQueue struct {
	Target string
	Base   string
	Worker string
	Auto   bool
	Files  []string
	Items  []storeQueueItem
}

func (lib *library) storeQueuePath(a *account, platform string) string {
	return lib.dataPath("pending-" + platform + "-" + storeBrowserProfile(a) + ".json")
}

func (lib *library) readStoreQueue(a *account, platform string) pendingStoreQueue {
	data, err := os.ReadFile(lib.storeQueuePath(a, platform))
	var q pendingStoreQueue
	if err != nil || json.Unmarshal(data, &q) != nil || len(q.Files) > 500 {
		return pendingStoreQueue{}
	}
	return q
}

func (lib *library) prepareStoreQueue(a *account, platform, target, worker string, files []string, auto bool, j *storeFileJob) error {
	base, err := lib.storeDestination(a, target)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pendingPath = lib.storeQueuePath(a, platform)
	j.pending = pendingStoreQueue{Target: target, Base: base, Worker: worker, Auto: auto, Files: append([]string(nil), files...), Items: j.status.Queue}
	if err := j.savePending(); err != nil {
		j.pendingPath = ""
		return err
	}
	return nil
}

// 调用方持有 j.mu。文件发布并写入下载记录后才移出待办。
func (j *storeFileJob) savePending() error {
	if j.pendingPath == "" {
		return nil
	}
	if len(j.pending.Files) == 0 {
		err := os.Remove(j.pendingPath)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		j.pendingPath = ""
		return nil
	}
	return writeJSONAtomic(j.pendingPath, j.pending)
}

func (lib *library) resumeSelection(a *account, platform string) (pendingStoreQueue, error) {
	q := lib.readStoreQueue(a, platform)
	if len(q.Files) == 0 {
		return q, errors.New("没有可恢复的任务")
	}
	dest, err := lib.storeDestination(a, q.Target)
	if err != nil || dest != q.Base {
		return q, errors.New("下载目录已变化，请重新选择")
	}
	if platform == "gumroad" && q.Worker != lib.storeBrowserConfig().URL {
		return q, errors.New("浏览器组件已变化，请重新登录")
	}
	return q, nil
}

func (lib *library) recoverStoreQueues() {
	lib.restoreBoothQueue()
	for _, user := range lib.accounts.names() {
		a := lib.accounts.userByName(user)
		if a == nil || !lib.currentStoreUser(a, true) {
			continue
		}
		for _, platform := range []string{"gumroad", "itch"} {
			q, err := lib.resumeSelection(a, platform)
			if err != nil || !q.Auto {
				continue
			}
			projects := map[string]bool{}
			for _, key := range q.Files {
				id, _, _ := strings.Cut(key, "/")
				projects[id] = true
			}
			if platform == "gumroad" {
				j := lib.gumroadJob(a)
				j.restoreChanges(q)
				lib.startGumroad(a, j, lib.storeBrowserConfig(), gumroadTask{Action: "download", Target: q.Target, Files: q.Files, projects: projects})
			} else if token := lib.itchToken(a); token != "" {
				j := lib.itchJobFor(a)
				j.restoreChanges(q)
				lib.startItchJob(a, j, itchRequest{Action: "download", Target: q.Target, Files: q.Files, Token: token, projects: projects})
			}
		}
	}
}

func (j *storeFileJob) restoreChanges(q pendingStoreQueue) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.Running {
		return
	}
	seen := map[string]bool{}
	for _, c := range j.status.Changes {
		seen[c.Key] = true
	}
	for _, item := range q.Items {
		if !seen[item.Key] && containsString(q.Files, item.Key) {
			j.status.Changes = append(j.status.Changes, item.storeChange)
		}
	}
}

type queuedBoothFile struct {
	User, Scope, Target, Base, File, Booth string
	Existing                               bool
}

// 调用方持有 boothDL 锁。只记录未完成项，重启时从已购清单重建任务。
func (lib *library) saveBoothQueue() error {
	var q []queuedBoothFile
	for _, d := range boothDL.list {
		if d.Scope != "" && (d.Status == "queued" || d.Status == "running") {
			q = append(q, queuedBoothFile{d.User, d.Scope, d.Target, d.Base, d.File, d.Booth, d.Existing})
		}
	}
	return writeJSONAtomic(lib.dataPath("pending-booth.json"), q)
}

func (lib *library) restoreBoothQueue() {
	data, err := os.ReadFile(lib.dataPath("pending-booth.json"))
	var q []queuedBoothFile
	if err != nil || json.Unmarshal(data, &q) != nil {
		return
	}
	var jobs []*boothDownload
	for _, d := range q {
		a := lib.accounts.userByName(d.User)
		if a == nil || a.Disabled || !a.can(permUpload) || d.Scope != storeBrowserProfile(a) || lib.boothAccount(d.User).Cookie == "" {
			continue
		}
		base, err := lib.storeDestination(a, d.Target)
		if err != nil || base != d.Base {
			continue
		}
		for _, it := range lib.boothOwnedItems(d.User).Items {
			if it.ID != d.Booth {
				continue
			}
			for _, file := range it.Files {
				if file.ID != d.File {
					continue
				}
				jobs = append(jobs, &boothDownload{User: d.User, Scope: d.Scope, Target: d.Target, Base: d.Base, Existing: d.Existing, File: d.File, Booth: it.ID, Title: it.Title, Name: file.Name, Variant: file.Variation, Changed: file.Change == "updated", Status: "queued"})
				break
			}
			break
		}
	}
	boothDL.Lock()
	defer boothDL.Unlock()
	boothDL.list = append(boothDL.list, jobs...)
	_ = lib.saveBoothQueue()
	if len(jobs) > 0 && !boothDL.running {
		boothDL.running = true
		go lib.runBoothDownloads()
	}
}
