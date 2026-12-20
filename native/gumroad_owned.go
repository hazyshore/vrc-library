package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	gumroadID        = regexp.MustCompile(`^[a-f0-9]{64}$`)
	errGumroadLogin  = errors.New("请打开 Gumroad 登录窗口，完成登录后重新同步")
	errGumroadLimit  = errors.New("Gumroad 暂时限制请求，请稍后重试")
	errGumroadVerify = errors.New("商品需要验证或暂时无法读取，请在登录窗口打开购买页核对")
)

func gumroadProfile(a *account) string {
	return buyerProfile("gumroad",a)
}

type gumroadBuyer struct {
	config  storeBrowserSettings
	profile string
}
type gumroadPurchase struct {
	ID, URL, Name, Shop, Thumb, Variant string
}
type gumroadFile struct {
	ID, Name, Updated string
	Size              int64
	Folders           []string
}
type gumroadResponse struct {
	Error   string
	Pages   int
	Items   []gumroadPurchase
	URL     string
	Files   []gumroadFile
	Skipped int
	OK      bool
}

// 组件只接受当前浏览器会话里读到的购买编号和文件编号。登录 Cookie 和购买页留在组件里。
func (g gumroadBuyer) request(ctx context.Context, body map[string]any) (gumroadResponse, error) {
	var out gumroadResponse
	body["profile"] = g.profile
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := storeBrowserRequest(ctx, g.config, "/gumroad", body)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out) != nil {
		return out, errors.New("Gumroad 读取失败，请检查或更新独立浏览器组件")
	}
	switch out.Error {
	case "":
		return out, nil
	case "login", "expired":
		return out, errGumroadLogin
	case "limited":
		return out, errGumroadLimit
	default:
		return out, errGumroadVerify
	}
}

func gumroadPause(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(700 * time.Millisecond):
		return nil
	}
}

func (g gumroadBuyer) library(ctx context.Context) ([]gumroadPurchase, error) {
	var purchases []gumroadPurchase
	seen := map[string]bool{}
	for _, archived := range []bool{false, true} {
		for page := 1; ; page++ {
			if archived || page > 1 {
				if err := gumroadPause(ctx); err != nil {
					return nil, err
				}
			}
			result, err := g.request(ctx, map[string]any{"action": "library", "page": page, "archived": archived})
			if err != nil {
				return nil, err
			}
			if result.Items == nil || result.Pages < 0 || result.Pages > 500 || result.Pages < page && (page > 1 || len(result.Items) > 0) {
				return nil, errors.New("Gumroad 分页信息异常，保留原清单")
			}
			for _, item := range result.Items {
				if !gumroadID.MatchString(item.ID) {
					return nil, errors.New("购买记录编号无效")
				}
				if seen[item.ID] {
					continue
				}
				seen[item.ID] = true
				purchases = append(purchases, item)
			}
			if page >= result.Pages {
				break
			}
		}
	}
	return purchases, nil
}

// 临时签名只用于这次传输。向文件服务器发起全新的请求，不带任何登录或组件凭据。
func (g gumroadBuyer) stream(ctx context.Context, purchase string, file gumroadFile, span storeRange) (*http.Response, error) {
	result, err := g.request(ctx, map[string]any{"action": "resolve", "purchase": purchase, "file": file.ID})
	if err != nil {
		return nil, err
	}
	u, err := safeSourceURL(result.URL)
	if err != nil {
		return nil, errors.New("Gumroad 未提供可用的文件地址")
	}
	client := *sourceHTTP
	client.Timeout = 0
	if gumroadCDN(u.Hostname()) {
		client.Transport = boothNet
		client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			if _, err := safeSourceURL(r.URL.String()); err != nil || len(via) >= 4 || !gumroadCDN(r.URL.Hostname()) {
				return errors.New("文件跳转无效")
			}
			return nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, errors.New("Gumroad 文件地址无效")
	}
	span.apply(req)
	req.Header.Set("Accept-Encoding", "identity")
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 Gumroad 文件服务器")
	}
	return res, nil
}

func gumroadCDN(host string) bool {
	host = strings.ToLower(host)
	return strings.HasSuffix(host, ".gumroad.com") || strings.HasSuffix(host, ".gumroadusercontent.com")
}

func (lib *library) gumroadData(a *account, kind string) string {
	return lib.dataPath("gumroad-" + kind + "-" + gumroadProfile(a) + ".json")
}

func (lib *library) gumroadJob(a *account) *storeFileJob {
	j, _ := lib.storeFileJobs.LoadOrStore(lib.gumroadData(a, "sync"), &storeFileJob{})
	return j.(*storeFileJob)
}

func (lib *library) gumroadAuto(a *account, c storeBrowserSettings) bool {
	data, err := os.ReadFile(lib.gumroadData(a, "sync"))
	var saved struct{ Worker string }
	return err == nil && json.Unmarshal(data, &saved) == nil && saved.Worker != "" && saved.Worker == c.URL
}

func (lib *library) scheduleGumroad(a *account) {
	if !fileExistsPath(lib.gumroadData(a, "sync")) {
		return
	}
	c := lib.storeBrowserConfig()
	if !lib.gumroadAuto(a, c) {
		return
	}
	j := lib.gumroadJob(a)
	j.mu.Lock()
	due := !j.status.Running && time.Since(time.Unix(j.status.Checked, 0)) >= ownedSyncInterval
	j.mu.Unlock()
	if due {
		lib.startGumroad(a, j, c, gumroadTask{Action: "check"})
	}
}

type gumroadTask struct {
	Action, Target string
	Files          []string
	projects       map[string]bool
}

func (lib *library) handleGumroadOwned(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a := currentUser(r)
	if a == nil || a.Role == roleGuest || !a.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要商品来源权限"})
		return
	}
	c := lib.storeBrowserConfig()
	j := lib.gumroadJob(a)
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var b gumroadTask
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if b.Action == "resume" {
			if !a.can(permUpload) {
				writeJSON(w, 403, map[string]string{"error": "需要上传权限"})
				return
			}
			q, err := lib.resumeSelection(a, "gumroad")
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			b.Action, b.Target, b.Files = "download", q.Target, q.Files
			j.restoreChanges(q)
		}
		switch b.Action {
		case "stop", "disable", "disconnect":
			j.mu.Lock()
			if j.cancel != nil {
				j.cancel()
			}
			var err error
			if b.Action != "stop" {
				err = os.Remove(lib.gumroadData(a, "sync"))
			}
			if b.Action == "disconnect" {
				j.pendingPath = ""
				_ = os.Remove(lib.storeQueuePath(a, "gumroad"))
				j.status.Changes = nil
				j.status.Queue = nil
			}
			j.mu.Unlock()
			if err != nil && !os.IsNotExist(err) {
				writeJSON(w, 500, map[string]string{"error": "关闭自动同步失败"})
				return
			}
			if b.Action == "disconnect" {
				buyer := gumroadBuyer{c, gumroadProfile(a)}
				out, err := buyer.request(r.Context(), map[string]any{"action": "disconnect"})
				if err != nil || !out.OK {
					writeJSON(w, 502, map[string]string{"error": "未能清除组件登录，请检查组件连接后重试"})
					return
				}
				if _, err := lib.mergeSyncedShelf(a, "gumroad", storeShelf{}, true); err != nil {
					writeJSON(w, 500, map[string]string{"error": err.Error()})
					return
				}
			}
		case "enable", "check", "download":
			if validStoreBrowserConfig(c) != nil {
				writeJSON(w, 400, map[string]string{"error": "请先在 Gumroad 登录窗口连接独立浏览器组件"})
				return
			}
			if b.Action == "download" {
				if !a.can(permUpload) {
					writeJSON(w, 403, map[string]string{"error": "下载到素材库需要上传权限"})
					return
				}
				if _, err := lib.storeDestination(a, b.Target); err != nil {
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
				if len(b.Files) == 0 || len(b.Files) > 500 {
					writeJSON(w, 400, map[string]string{"error": "请选 1 至 500 个文件"})
					return
				}
				b.projects = map[string]bool{}
				for _, key := range b.Files {
					purchase, version, _ := strings.Cut(key, "/")
					if !gumroadID.MatchString(purchase) || !gumroadID.MatchString(version) {
						writeJSON(w, 400, map[string]string{"error": "文件标识无效，请重新检查"})
						return
					}
					b.projects[purchase] = true
				}
			}
			if !lib.startGumroad(a, j, c, b) {
				writeJSON(w, 409, map[string]string{"error": "Gumroad 任务正在进行"})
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
	writeJSON(w, 200, map[string]any{"pending": len(lib.readStoreQueue(a, "gumroad").Files), "configured": validStoreBrowserConfig(c) == nil, "auto": lib.gumroadAuto(a, c), "task": j.snapshot(a.Streamer)})
}

func (lib *library) startGumroad(a *account, j *storeFileJob, c storeBrowserSettings, b gumroadTask) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	if !j.beginSelection(cancel, b.projects, b.Files) {
		cancel()
		return false
	}
	if b.Action == "download" {
		if err := lib.prepareStoreQueue(a, "gumroad", b.Target, c.URL, b.Files, true, j); err != nil {
			cancel()
			j.finish(errors.New("无法保存下载队列，请检查数据目录"))
			return true
		}
	}
	go func() {
		defer cancel()
		err := lib.runGumroad(ctx, a, j, gumroadBuyer{c, gumroadProfile(a)}, b)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		j.finish(err)
	}()
	return true
}

func (lib *library) runGumroad(ctx context.Context, a *account, j *storeFileJob, buyer gumroadBuyer, b gumroadTask) error {
	purchases, err := buyer.library(ctx)
	if err != nil {
		return err
	}
	records, err := readStoreRecords(lib.gumroadData(a, "files"))
	if err != nil {
		return err
	}
	selected := map[string]bool{}
	for _, key := range b.Files {
		if b.Action == "download" {
			selected[key] = true
		}
	}
	fresh := storeShelf{}
	complete := b.Action != "download"
	downloaded := false
	defer func() {
		if downloaded {
			ownedRescan(lib)
		}
	}()
	for i, p := range purchases {
		if b.Action == "download" && !b.projects[p.ID] {
			continue
		}
		if err := gumroadPause(ctx); err != nil {
			return err
		}
		if !lib.currentStoreUser(a, b.Action == "download") {
			return errors.New("账号或权限已变更，已停止同步")
		}
		j.mu.Lock()
		j.status.Message = fmt.Sprintf("正在核对 Gumroad 商品 %d / %d", i+1, len(purchases))
		j.mu.Unlock()
		details, err := buyer.request(ctx, map[string]any{"action": "content", "purchase": p.ID})
		if errors.Is(err, errGumroadLogin) || errors.Is(err, errGumroadLimit) {
			return err
		}
		ref := storeProductURL("gumroad", firstNonEmpty(details.URL, p.URL))
		if ref == "" {
			complete = false
			j.problem(errGumroadVerify)
			continue
		}
		entry := storeEntry{Platform: "gumroad", URL: ref, Name: sourceGPTClip(p.Name, 500), Shop: sourceGPTClip(p.Shop, 150), Thumb: productImage(p.Thumb), Synced: true}
		fresh[ref] = entry
		if err != nil || details.Files == nil {
			complete = false
			j.problem(errGumroadVerify)
			continue
		}
		j.mu.Lock()
		j.status.Skipped += details.Skipped
		j.mu.Unlock()
		title := entry.Name
		if p.Variant != "" {
			title += " · " + sourceGPTClip(p.Variant, 120)
		}
		for _, file := range details.Files {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !file.supported() || a.Streamer && streamAdultText(title+" "+file.Name+" "+strings.Join(file.Folders, " ")) {
				j.mu.Lock()
				j.status.Skipped++
				j.mu.Unlock()
				continue
			}
			id := p.ID + "/" + file.ID
			name := strings.Join(append(file.Folders, file.Name), "/")
			revision := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%s", name, file.Size, file.Updated))))
			key := fmt.Sprintf("%s/%x", p.ID, sha256.Sum256([]byte(id+revision)))
			change := lib.compareStoreFile(ctx, storeChange{Key: key, Name: name, Product: title, Size: file.Size}, revision, records[id])
			chosen := selected[key]
			delete(selected, key)
			if change.Kind == "" {
				if chosen {
					j.queueState(key, "skipped")
				}
				continue
			}
			if chosen {
				j.mu.Lock()
				j.status.Message = fmt.Sprintf("正在下载，队列剩余 %d 个", len(selected))
				j.mu.Unlock()
				folder := fmt.Sprintf("%s [Gumroad-%s]", sourceGPTClip(ownedFolderName(title, ""), 44), p.ID[:12])
				j.queueState(key, "downloading")
				spec := storeDownload{ID: id, Progress: func(n int64) { j.queueProgress(key, n) }, Filename: file.Name, Folders: append([]string{folder}, file.Folders...), Size: file.Size, Revision: revision}
				receipt, err := lib.saveStoreDownload(ctx, a, b.Target, entry, spec, func(ctx context.Context, span storeRange) (*http.Response, error) {
					return buyer.stream(ctx, p.ID, file, span)
				})
				if err == nil {
					downloaded = true
					records[id] = receipt
					if err := writeJSONAtomic(lib.gumroadData(a, "files"), records); err != nil {
						return errors.New("文件已下载，但保存版本记录失败")
					}
					j.mu.Lock()
					j.status.Downloaded++
					if receipt.Warning != "" {
						j.status.Failed++
						j.status.Problem = receipt.Warning
					}
					j.mu.Unlock()
					j.queueState(key, "done")
					continue
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				j.queueState(key, "failed")
				if errors.Is(err, errGumroadLogin) || errors.Is(err, errGumroadLimit) {
					return err
				}
				j.problem(err)
			}
			j.mu.Lock()
			j.status.Changes = append(j.status.Changes, change)
			j.mu.Unlock()
		}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !lib.currentStoreUser(a, false) {
		return errors.New("账号权限已变更")
	}
	if _, err := lib.mergeSyncedShelf(a, "gumroad", fresh, complete); err != nil {
		return err
	}
	if b.Action == "enable" {
		if err := writeJSONAtomic(lib.gumroadData(a, "sync"), map[string]string{"worker": buyer.config.URL}); err != nil {
			return errors.New("保存自动同步设置失败")
		}
	}
	if len(selected) > 0 {
		return errors.New("部分文件已变化或不可用，请重新核对清单")
	}
	return nil
}

func (f gumroadFile) supported() bool {
	if !gumroadID.MatchString(f.ID) || f.Size <= 0 || f.Size > 1<<40 || len(f.Folders) > 12 || !filepath.IsLocal(f.Name) || validFolderName(f.Name) != nil || uploadAllowed(f.Name, true) != nil {
		return false
	}
	for _, part := range f.Folders {
		if validFolderName(part) != nil {
			return false
		}
	}
	return true
}

func (j *storeFileJob) queueState(key, state string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.pendingPath != "" && (state == "done" || state == "skipped") {
		for i, k := range j.pending.Files {
			if k == key {
				j.pending.Files = append(j.pending.Files[:i], j.pending.Files[i+1:]...)
				break
			}
		}
		if err := j.savePending(); err != nil {
			j.status.Problem = "保存队列失败，恢复时将重新核对已下载文件"
			j.status.Failed++
		}
	}
	for i := range j.status.Queue {
		if j.status.Queue[i].Key == key {
			j.status.Queue[i].State = state
			return
		}
	}
}

func (j *storeFileJob) queueProgress(key string, received int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for i := range j.status.Queue {
		if j.status.Queue[i].Key == key {
			j.status.Queue[i].Received = received
			return
		}
	}
}
