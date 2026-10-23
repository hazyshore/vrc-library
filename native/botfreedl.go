package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
)

// 机器人下载免费鸡蛋（交接文档：cortico-world-vrc-library/docs/FREEBIE-DOWNLOAD-HANDOFF.zh-CN.md）：
//   GET  freebies/<商品号>          预览：商品图、全部档位和价格、免费档位的文件；BOOTH 账号和下载位置能不能用（不排队、不下载）
//   POST freebies/downloads         创建下载任务：排队前重新向 BOOTH 确认选中的文件现在还免费，交给「BOOTH 已购与免费鸡蛋」的下载队列
//   GET  freebies/downloads/<任务>  查进度：queued → downloading → indexing → ready（带真实素材编号）/ failed（带错误码）
// 下载用素材库账号自己的 BOOTH 登录（网页里连的 Cookie），Cookie 和 NAS 路径都不出现在结果里。
// 下载位置由服务器定：已绑定这个商品的唯一素材文件夹 → 预选分类（downloaddir.go）→ 账号的默认下载位置。
// 下完只是入库；要发 QQ 照旧走 shares，「允许机器人提供的分类」等许可不会因为是机器人下载的就放宽。

const (
	botFreeMaxFiles = 20
	botJobKeep      = 14 * 24 * time.Hour
)

type botJob struct {
	ID        string            `json:"id"`
	TokenID   string            `json:"token"`
	TokenName string            `json:"tokenName"`
	User      string            `json:"user"`
	Booth     string            `json:"booth"`
	Title     string            `json:"title"`
	Files     []string          `json:"files"`
	Target    string            `json:"target"` // 树路径（不返回给机器人，只给分类名）
	Existing  bool              `json:"existing,omitempty"`
	Created   int64             `json:"created"`
	ItemID    string            `json:"itemId,omitempty"` // 入库后的素材编号
	Ready     int64             `json:"ready,omitempty"`
	Audience  map[string]string `json:"audience,omitempty"`
	Idem      string            `json:"idem"`
}

// botAccountReady：这个账号的 BOOTH 登录能不能用（填了 Cookie，上次检查没失效）。
func botAccountReady(a boothAccount) bool {
	return a.Cookie != "" && !(a.Checked > 0 && !a.OK)
}

// botFreeTarget：下载位置（树路径）和是否放进现有商品文件夹；都没有时为空。
func (lib *library) botFreeTarget(c *botCaller, it *boothFreeItem) (string, bool) {
	var vis *visibility
	if c.acct.Role == roleGuest {
		vis = &visibility{blocked: c.acct.Blocked}
	}
	lib.mu.RLock()
	bound := lib.ownedBoundDir(it.ID, vis)
	lib.mu.RUnlock()
	if bound != "" {
		return bound, true
	}
	if s := lib.suggestDownloadDir(it.Title, it.Tags, it.Category); s != nil {
		return s.Path, false
	}
	return lib.boothAccount(c.acct.Name).Target, false
}

func botBoothID(s string) bool {
	if len(s) < 4 || len(s) > 12 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

/* ---------- GET freebies/<商品号> ---------- */

func (lib *library) botFreePreview(w http.ResponseWriter, c *botCaller, id string) {
	if !botBoothID(id) {
		botErr(w, 400, "bad_request", "商品号格式不对")
		return
	}
	it, err := lib.freeLookup(c.acct.Name, id)
	if err != nil {
		var fe *boothFetchError
		if errors.As(err, &fe) {
			botErr(w, 503, "upstream_unavailable", "暂时连不上 BOOTH，请稍后再试")
		} else {
			botErr(w, 404, "not_found", err.Error())
		}
		return
	}
	byID := map[string]boothOwnedFile{}
	for _, f := range it.Files {
		byID[f.ID] = f
	}
	vars := []map[string]any{}
	free, paid := 0, 0
	for _, v := range it.Variations {
		files := []map[string]any{}
		for _, fid := range v.Files {
			f := byID[fid]
			files = append(files, map[string]any{"id": f.ID, "name": f.Name, "sizeLabel": f.Size})
		}
		isFree := v.Price == 0 && len(v.Files) > 0
		if isFree {
			free++
		} else {
			paid++
		}
		vars = append(vars, map[string]any{"name": v.Name, "price": v.Price, "currency": "JPY", "free": isFree, "soldOut": v.SoldOut, "files": files})
	}
	status := "none"
	switch {
	case free > 0 && paid == 0:
		status = "free"
	case free > 0:
		status = "partial"
	}
	images := []map[string]string{}
	for i, img := range it.Images {
		if i >= 6 {
			break
		}
		images = append(images, map[string]string{"url": img.Full, "thumb": img.Thumb})
	}
	desc := it.Desc
	if rs := []rune(desc); len(rs) > 1200 {
		desc = string(rs[:1200]) + "…"
	}
	acct := lib.boothAccount(c.acct.Name)
	target, _ := lib.botFreeTarget(c, it)
	// 库里已经有绑定这个商品、看得到的素材
	var have []string
	lib.mu.RLock()
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if item.Booth == id && lib.botVisible(c, item) {
				have = append(have, item.ID)
			}
		}
	}
	lib.mu.RUnlock()
	out := map[string]any{"boothId": id, "title": it.Title, "shop": it.Shop, "productUrl": "https://booth.pm/ja/items/" + id,
		"freeStatus": status, "priceLabel": it.Price, "images": images, "variations": vars, "description": desc,
		"downloadAccountReady": botAccountReady(acct), "downloadTargetReady": target != "",
		"inLibrary": len(have) > 0, "itemIds": have}
	if target != "" {
		if _, rel, err := lib.parseTreePath(target); err == nil {
			out["downloadCategory"] = categoryLabel(rel)
		}
	}
	writeJSON(w, 200, out)
}

/* ---------- POST freebies/downloads ---------- */

func (lib *library) botFreeDownload(w http.ResponseWriter, r *http.Request, c *botCaller) {
	var body struct {
		BoothID        string            `json:"boothId"`
		FileIDs        []string          `json:"fileIds"`
		IdempotencyKey string            `json:"idempotencyKey"`
		Audience       map[string]string `json:"audience"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body) != nil {
		botErr(w, 400, "bad_request", "请求格式错误")
		return
	}
	aud, okAud := cleanAudience(body.Audience)
	switch {
	case !botBoothID(body.BoothID):
		botErr(w, 400, "bad_request", "boothId 需要是 BOOTH 商品号")
		return
	case len(body.FileIDs) == 0 || len(body.FileIDs) > botFreeMaxFiles:
		botErr(w, 400, "bad_request", "fileIds 要明确选 1～20 个免费文件（不会默认下载全套）")
		return
	case !idemKeyRe.MatchString(body.IdempotencyKey):
		botErr(w, 400, "bad_request", "idempotencyKey 需要是 64 位小写十六进制")
		return
	case !okAud:
		botErr(w, 400, "bad_request", "audience 无效（channel 需要是 qq，各字段 ≤128 字）")
		return
	}
	seen := map[string]bool{}
	var files []string
	for _, f := range body.FileIDs {
		if !botBoothID(f) {
			botErr(w, 400, "bad_request", "fileIds 里有格式不对的文件编号")
			return
		}
		if !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	canon, _ := json.Marshal([]any{body.BoothID, files, aud})
	reqHash := sha256Hex(string(canon))
	// 重放：返回同一个任务的当前状态，不重新领取 / 下载
	if lib.botIdemCheck(w, c, "freedl", body.IdempotencyKey, reqHash, func(saved json.RawMessage) json.RawMessage {
		var res map[string]any
		_ = json.Unmarshal(saved, &res)
		id, _ := res["jobId"].(string)
		view, ok := lib.botJobView(c, id)
		if !ok {
			return saved
		}
		b, _ := json.Marshal(view)
		return b
	}) {
		return
	}
	if c.acct.Role == roleGuest || !c.acct.can(permUpload) {
		botErr(w, 403, "forbidden", "Token 绑定的账号没有「上传」权限，不能往 NAS 下载（访客不行）")
		return
	}
	acct := lib.boothAccount(c.acct.Name)
	if !botAccountReady(acct) {
		botErr(w, 409, "account_not_ready", "素材库账号「"+c.acct.Name+"」还没在「BOOTH 已购与免费鸡蛋」里连上 BOOTH，或登录已失效")
		return
	}
	// 排队前重新读一次商品：确认选中的文件现在还免费（涨价、限免结束就停，不转付费版本）
	it, err := fetchBoothFree(body.BoothID)
	if err != nil {
		var fe *boothFetchError
		if errors.As(err, &fe) {
			botErr(w, 503, "upstream_unavailable", "暂时连不上 BOOTH，请稍后再试")
		} else {
			botErr(w, 404, "not_found", err.Error())
		}
		return
	}
	free := map[string]bool{}
	for _, f := range it.Files {
		free[f.ID] = true
	}
	for _, f := range files {
		if !free[f] {
			botErr(w, 409, "no_longer_free", "选中的文件 "+f+" 现在不是免费的（或者不在这个商品里），没有下载")
			return
		}
	}
	boothOwnedState.Lock()
	st := ownedState(c.acct.Name)
	st.free, st.freeAt = it, time.Now() // 下载队列用这份刚读到的
	boothOwnedState.Unlock()
	target, existing := lib.botFreeTarget(c, it)
	if target == "" {
		botErr(w, 409, "target_not_ready", "没有下载位置：请在「BOOTH 已购与免费鸡蛋」里选一个默认下载位置")
		return
	}
	at := target
	if existing {
		at = ""
	}
	if _, err := lib.queueBoothFreeAt(c.acct.Name, body.BoothID, files, at, existing); err != nil {
		botErr(w, 409, "queue_failed", err.Error())
		return
	}
	job := &botJob{ID: "job_" + randomHex(8), TokenID: c.tok.ID, TokenName: c.tok.Name, User: c.acct.Name, Booth: body.BoothID, Title: it.Title,
		Files: files, Target: target, Existing: existing, Created: time.Now().Unix(), Audience: aud, Idem: body.IdempotencyKey}
	s := lib.bot
	s.mu.Lock()
	s.Jobs = append(s.Jobs, job)
	_ = s.saveLocked()
	s.mu.Unlock()
	view, _ := lib.botJobView(c, job.ID)
	lib.botIdemSave(c, "freedl", body.IdempotencyKey, reqHash, 200, map[string]any{"jobId": job.ID})
	lib.activity.add(c.acct.Name, "bot", fmt.Sprintf("机器人「%s」为 %s 下载免费鸡蛋「%s」%d 个文件到 NAS（%s）", c.tok.Name, audienceText(aud), it.Title, len(files), job.ID))
	writeJSON(w, 200, view)
}

/* ---------- GET freebies/downloads/<任务> ---------- */

func (lib *library) botFreeJob(w http.ResponseWriter, c *botCaller, id string) {
	if !botIDPattern(id) {
		botErr(w, 400, "bad_request", "任务编号格式不对")
		return
	}
	view, ok := lib.botJobView(c, id)
	if !ok {
		botErr(w, 404, "not_found", "没有这个下载任务")
		return
	}
	writeJSON(w, 200, view)
}

// botJobView：任务的当前状态（按下载队列和索引现算）；只给同一个账号看。
func (lib *library) botJobView(c *botCaller, id string) (map[string]any, bool) {
	s := lib.bot
	s.mu.Lock()
	var job *botJob
	for _, j := range s.Jobs {
		if j.ID == id && strings.EqualFold(j.User, c.acct.Name) {
			job = j
		}
	}
	var copyJob botJob
	if job != nil {
		copyJob = *job
	}
	s.mu.Unlock()
	if job == nil {
		return nil, false
	}
	j := copyJob
	out := map[string]any{"jobId": j.ID, "boothId": j.Booth, "title": j.Title, "fileIds": j.Files, "createdAt": botTime(time.Unix(j.Created, 0))}
	if _, rel, err := lib.parseTreePath(j.Target); err == nil {
		out["category"] = categoryLabel(rel)
	}
	// 下载队列里这个任务的文件（同一个文件取最新一条）
	want := map[string]bool{}
	for _, f := range j.Files {
		want[f] = true
	}
	latest := map[string]boothDownload{}
	boothDL.Lock()
	for _, d := range boothDL.list {
		if d.User == j.User && want[d.File] && d.Updated >= j.Created*1000 {
			latest[d.File] = *d
		}
	}
	boothDL.Unlock()
	var got, total int64
	waiting, running, done, failed := 0, 0, 0, 0
	var paths []string
	var failErr string
	for _, f := range j.Files {
		d, ok := latest[f]
		if !ok {
			continue
		}
		got += d.Got
		total += d.Size
		switch d.Status {
		case "queued":
			waiting++
		case "running":
			running++
		case "done", "skipped":
			done++
			got += d.Size - d.Got
			paths = append(paths, d.Path)
		case "failed":
			failed++
			failErr = d.Error
		}
	}
	progress := map[string]any{"files": len(j.Files), "done": done, "bytes": got}
	if total > 0 {
		progress["totalBytes"] = total
	}
	out["progress"] = progress
	// 入库了没有：下完的文件出现在看得到的素材里
	itemID := j.ItemID
	if itemID == "" && (done == len(j.Files) || len(latest) == 0) {
		itemID = lib.botJobItem(c, j, paths)
		if itemID != "" {
			s.mu.Lock()
			if job.ItemID == "" {
				job.ItemID, job.Ready = itemID, time.Now().Unix()
				_ = s.saveLocked()
			}
			s.mu.Unlock()
		}
	}
	switch {
	case itemID != "":
		out["status"] = "ready"
		lib.mu.RLock()
		if item := lib.item(itemID); item != nil && lib.botVisible(c, item) {
			out["itemId"] = item.ID
			files := []map[string]any{}
			for _, f := range item.Files {
				files = append(files, map[string]any{"name": f.Name, "sizeBytes": f.Size})
			}
			out["files"] = files
		} else {
			out["status"], out["code"], out["error"] = "failed", "not_visible", "已经入库，但这个账号现在看不到它"
		}
		lib.mu.RUnlock()
	case failed > 0 && waiting == 0 && running == 0:
		code := "download_failed"
		switch {
		case strings.Contains(failErr, errBoothLoggedOut.Error()):
			code = "account_not_ready"
		case strings.Contains(failErr, "存储空间"):
			code = "storage_full"
		case strings.Contains(failErr, "无法连接") || strings.Contains(failErr, "BOOTH 暂时拒绝"):
			code = "upstream_unavailable"
		}
		out["status"], out["code"], out["error"] = "failed", code, failErr
	case running > 0 || waiting > 0 && done > 0:
		out["status"] = "downloading"
	case waiting > 0:
		out["status"] = "queued"
	case done == len(j.Files):
		out["status"] = "indexing" // 下完了，等重新扫描入库、绑定商品号
	case len(latest) == 0 && time.Since(time.Unix(j.Created, 0)) > 2*time.Minute:
		// 下载记录只在内存里：应用重启过、又没入库
		out["status"], out["code"], out["error"] = "failed", "interrupted", "下载被中断（素材库重启过），请重新发起"
	default:
		out["status"] = "queued"
	}
	return out, true
}

// botJobItem：任务下完的文件在哪个素材里（按保存的位置找；下载记录没了就按绑定的商品号找唯一一个）。
func (lib *library) botJobItem(c *botCaller, j botJob, paths []string) string {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil {
		return ""
	}
	if len(paths) > 0 {
		for _, item := range lib.index.Items {
			if !lib.botVisible(c, item) {
				continue
			}
			for _, f := range item.Files {
				if containsString(paths, treePath(item.Root, path.Join(item.Base, f.Name))) {
					return item.ID
				}
			}
		}
		return ""
	}
	var hits []string
	for _, item := range lib.index.Items {
		if item.Booth == j.Booth && item.Added >= j.Created && lib.botVisible(c, item) {
			hits = append(hits, item.ID)
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

