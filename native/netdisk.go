package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/width"
)

var (
	panShareLink = regexp.MustCompile(`(?i)(?:https?://)?(?:pan|yun)\.baidu\.com/(?:s/[A-Za-z0-9_-]+(?:\?pwd=[A-Za-z0-9]{4}\b)?|(?:share|wap)/init\?surl=[A-Za-z0-9_-]+(?:&pwd=[A-Za-z0-9]{4}\b)?)`)
	panShareCode = regexp.MustCompile(`(?i)(?:提取码|密码|pwd)\s*[:=]?\s*([a-z0-9]{4})\b`)
	panCode      = regexp.MustCompile(`(?i)^[a-z0-9]{4}$`)
	panJobID     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	panAuthCode  = regexp.MustCompile(`^[A-Za-z0-9._~-]{8,512}$`)
)

func parsePanShare(text, explicit string) (string, string, error) {
	text, explicit = width.Fold.String(text), strings.TrimSpace(width.Fold.String(explicit))
	match := panShareLink.FindStringIndex(text)
	if match == nil || match[0] > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789./@_-", rune(text[match[0]-1])) {
		return "", "", errors.New("请粘贴百度网盘分享链接或分享文字")
	}
	link := text[match[0]:match[1]]
	if !strings.Contains(link, "://") {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil {
		return "", "", errors.New("百度网盘链接格式不正确")
	}
	code := explicit
	if code == "" {
		code = u.Query().Get("pwd")
	}
	if code == "" {
		if p := panShareCode.FindStringSubmatch(text); p != nil {
			code = p[1]
		}
	}
	if code != "" && !panCode.MatchString(code) {
		return "", "", errors.New("提取码应是 4 位英文字母或数字")
	}
	query := u.Query()
	query.Del("pwd")
	u.Scheme, u.Host, u.RawQuery = "https", "pan.baidu.com", query.Encode()
	return u.String(), code, nil
}

type netdiskDriver interface {
	authorized(context.Context) error
	transfer(context.Context, netdiskJob) (string, error)
	download(context.Context, netdiskJob, string) error
}

type netdiskLogin interface {
	authorizationURL(context.Context) (string, error)
	authorize(context.Context, string) error
}

type netdiskJob struct {
	ID       string          `json:"id"`
	Owner    string          `json:"owner"`
	Target   string          `json:"target"` // 分类树路径
	Base     string          `json:"base"`   // 入队时解析的分类，用来核对根目录和路径没有换过
	Name     string          `json:"name,omitempty"`
	Link     string          `json:"link,omitempty"`
	Code     string          `json:"code,omitempty"`
	Remote   string          `json:"remote,omitempty"`
	ShareKey string          `json:"shareKey,omitempty"`
	Task     json.RawMessage `json:"task,omitempty"`
	Stage    string          `json:"stage"`
	Status   string          `json:"status"`
	Error    string          `json:"error,omitempty"`
	Folder   string          `json:"folder,omitempty"` // 提交前先保存，重启后可认出已提交的文件夹
	Updated  int64           `json:"updated"`
}

type netdiskJobView struct {
	ID      string `json:"id"`
	Target  string `json:"target"`
	Name    string `json:"name,omitempty"`
	Stage   string `json:"stage"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
	Folder  string `json:"folder,omitempty"`
	Retry   bool   `json:"retry"`
	Updated int64  `json:"updated"`
}

type netdiskQueue struct {
	mu     sync.Mutex
	lib    *library
	driver netdiskDriver
	setup  *bdpanSetup
	jobs   map[string]netdiskJob
	wake   chan struct{}

	loginMu      sync.Mutex
	loginOwner   string
	loginExpires time.Time
}

type netdiskToolConfig struct {
	Provider  string `json:"provider"`
	Binary    string `json:"binary"`
	ConfigDir string `json:"configDir"`
	Profile   string `json:"profile"`
}

func (lib *library) startNetdiskQueue(ctx context.Context) {
	var cfg netdiskToolConfig
	data, configErr := os.ReadFile(lib.dataPath("netdisk-tool.json"))
	if configErr == nil {
		if json.Unmarshal(data, &cfg) != nil {
			return
		}
	}
	bin := os.Getenv("VRC_BDPAN_BIN")
	if bin != "" {
		cfg = netdiskToolConfig{Provider: "bdpan", Binary: bin, ConfigDir: os.Getenv("VRC_BDPAN_CONFIG_DIR")}
	}
	var driver netdiskDriver
	var setup *bdpanSetup
	if bin == "" && errors.Is(configErr, fs.ErrNotExist) {
		driver, setup = managedBDPan(lib.dataDir)
		if setup == nil {
			return
		}
	} else {
		if !filepath.IsAbs(cfg.Binary) || !filepath.IsAbs(cfg.ConfigDir) {
			return
		}
		switch cfg.Provider {
		case "", "bdpan":
			driver = bdpanDriver{bin: cfg.Binary, configDir: cfg.ConfigDir}
		case "fnos":
			if cfg.Profile == "" {
				return
			}
			driver = fnosNetdiskDriver{bin: cfg.Binary, configDir: cfg.ConfigDir, profile: cfg.Profile}
		default:
			return
		}
	}
	lib.netdisk = openNetdiskQueue(lib, driver)
	lib.netdisk.setup = setup
	go lib.netdisk.run(ctx)
}

func (q *netdiskQueue) enabled() bool {
	return q != nil && (q.setup == nil || q.setup.ready.Load())
}

func openNetdiskQueue(lib *library, driver netdiskDriver) *netdiskQueue {
	q := &netdiskQueue{lib: lib, driver: driver, jobs: map[string]netdiskJob{}, wake: make(chan struct{}, 1)}
	entries, _ := os.ReadDir(lib.dataPath("netdisk-jobs"))
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !strings.HasSuffix(entry.Name(), ".json") || !panJobID.MatchString(id) || !entry.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(q.jobFile(id))
		var job netdiskJob
		if err != nil || json.Unmarshal(data, &job) != nil || job.ID != id {
			continue
		}
		if job.Status == "running" {
			if job.Stage == "transfer" {
				job.Status, job.Error = "failed", "上次转存的结果未确认。请先在百度网盘核对，再手动导入或重新发起。"
				job.Link, job.Code = "", ""
				_ = q.saveLocked(job)
			} else {
				job.Status = "queued"
			}
		}
		q.jobs[id] = job
	}
	q.notify()
	return q
}

func (q *netdiskQueue) jobFile(id string) string {
	return filepath.Join(q.lib.dataPath("netdisk-jobs"), id+".json")
}

// 先保存磁盘，再发布到内存。调用方持有 q.mu。
func (q *netdiskQueue) saveLocked(job netdiskJob) error {
	job.Updated = time.Now().UnixMilli()
	if err := os.MkdirAll(filepath.Dir(q.jobFile(job.ID)), 0o700); err != nil {
		return err
	}
	if err := writeJSONAtomic(q.jobFile(job.ID), job); err != nil {
		return err
	}
	q.jobs[job.ID] = job
	return nil
}

func (q *netdiskQueue) save(job netdiskJob) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.saveLocked(job)
}

func (q *netdiskQueue) notify() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *netdiskQueue) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-q.wake:
		}
		for ctx.Err() == nil && q.enabled() {
			job, ok := q.claim()
			if !ok {
				break
			}
			if err := q.process(ctx, &job); err != nil {
				job.Status, job.Error = "failed", err.Error()
				var pending *netdiskPending
				if errors.As(err, &pending) {
					job.Status, job.Task = "pending", pending.task
				}
				if job.Stage == "transfer" {
					job.Link, job.Code = "", ""
				}
				// 在取消或错误后留下可恢复的检查点。转存结果不明时，由用户核对。
				if ctx.Err() != nil && job.Stage != "transfer" {
					job.Status, job.Error = "queued", ""
				}
				if e := q.save(job); e != nil {
					q.mu.Lock()
					q.jobs[job.ID] = job
					q.mu.Unlock()
					break
				}
			}
		}
	}
}

func (q *netdiskQueue) claim() (netdiskJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var next netdiskJob
	for _, job := range q.jobs {
		if job.Status == "queued" && (next.ID == "" || job.Updated < next.Updated) {
			next = job
		}
	}
	if next.ID == "" {
		return next, false
	}
	next.Status = "running"
	return next, q.saveLocked(next) == nil
}

func (lib *library) netdiskDestination(target string, user *account) (string, error) {
	lib.mu.RLock()
	idx, rel, err := lib.parseTreePath(target)
	if err != nil || target != treePath(idx, rel) || findNode(lib.treeFor(accountVisibility(user)), target) == nil || strings.ContainsAny(rel, "\\:") {
		lib.mu.RUnlock()
		return "", errors.New("入库分类不可用，请重新选择")
	}
	if lib.index != nil && slices.ContainsFunc(lib.index.ProductDirs, func(p string) bool { return underPath(target, p) }) {
		lib.mu.RUnlock()
		return "", errors.New("请选分类文件夹")
	}
	root := lib.rootPaths()[idx]
	lib.mu.RUnlock()
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", errors.New("素材库根目录不可用")
	}
	dest := filepath.Join(root, filepath.FromSlash(rel))
	actual, err := filepath.EvalSymlinks(dest)
	if err != nil || actual != dest {
		return "", errors.New("入库目录必须是授权范围内的实际分类")
	}
	return filepath.Abs(actual)
}

func (q *netdiskQueue) process(ctx context.Context, job *netdiskJob) error {
	user := q.lib.accounts.userByName(job.Owner)
	if user == nil || user.Disabled || user.Role != roleAdmin {
		return errors.New("执行此任务的素材库账号已停用或失去网盘权限")
	}
	base, err := q.lib.netdiskDestination(job.Target, user)
	if err != nil || base != job.Base {
		return errors.New("目标分类已变化，请重新添加任务")
	}
	stage := filepath.Join(base, ".vrc-netdisk-"+job.ID)
	if job.Stage != "commit" {
		if err := os.Mkdir(stage, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return errors.New("无法写入目标分类，请检查读写权限和磁盘空间")
		}
		if info, err := os.Lstat(stage); err != nil || !info.IsDir() {
			return errors.New("下载暂存目录不可用")
		}
	}
	if job.Stage == "transfer" {
		job.Remote, err = q.driver.transfer(ctx, *job)
		if err != nil {
			return err
		}
		job.Stage, job.Link, job.Code = "download", "", ""
		if err := q.save(*job); err != nil {
			return errors.New("无法保存转存结果，请检查应用数据目录")
		}
	}
	if job.Stage == "download" {
		if !exists(filepath.Join(stage, "payload")) {
			if err := q.driver.download(ctx, *job, stage); err != nil {
				return err
			}
		}
		job.Stage = "commit"
		if err := q.save(*job); err != nil {
			return errors.New("无法保存下载结果，请检查应用数据目录")
		}
	}
	return q.publish(job, stage)
}

func (q *netdiskQueue) publish(job *netdiskJob, stage string) error {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	user := q.lib.accounts.userByName(job.Owner)
	if user == nil || user.Disabled || user.Role != roleAdmin {
		return errors.New("执行此任务的素材库账号已停用或失去网盘权限")
	}
	base, err := q.lib.netdiskDestination(job.Target, user)
	if err != nil || base != job.Base {
		return errors.New("目标分类已变化，请重新添加任务")
	}
	// 若写完文件夹后正好重启，按已保存的唯一目录确认结果。
	payload := filepath.Join(stage, "payload")
	if info, err := os.Lstat(stage); err == nil && !info.IsDir() {
		return errors.New("下载暂存目录不可用")
	}
	if job.Folder != "" && validFolderName(job.Folder) == nil && !exists(payload) && exists(filepath.Join(base, job.Folder)) {
		job.Status, job.Error = "done", ""
		q.lib.rescanSoon()
		return q.save(*job)
	}
	first, err := netdiskPayload(payload)
	if err != nil {
		return err
	}
	if job.Folder == "" {
		name := job.Name
		if name == "" {
			name = first
		}
		if validFolderName(name) != nil {
			name = "百度网盘 " + job.ID[:8]
		}
		job.Folder, err = freeName(base, name)
		if err != nil || validFolderName(job.Folder) != nil {
			return errors.New("无法分配入库文件夹")
		}
		if err := q.save(*job); err != nil {
			return errors.New("无法保存入库位置，请检查应用数据目录")
		}
	}
	if validFolderName(job.Folder) != nil {
		return errors.New("入库文件夹无效")
	}
	if exists(filepath.Join(base, job.Folder)) {
		job.Folder = ""
		return errors.New("入库位置有同名文件，请重试以重新分配名称")
	}
	if err := os.Rename(payload, filepath.Join(base, job.Folder)); err != nil {
		return errors.New("文件已下载，移入分类失败。请检查写入权限后重试")
	}
	_ = os.Remove(stage)
	job.Status, job.Error = "done", ""
	q.lib.rescanSoon()
	return q.save(*job)
}

// 发布前拒绝链接和特殊文件，只把含有可识别素材的下载交给扫描器。
func netdiskPayload(stage string) (string, error) {
	if info, err := os.Lstat(stage); err != nil || !info.IsDir() {
		return "", errors.New("下载暂存目录不可用")
	}
	var first string
	err := filepath.WalkDir(stage, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("下载结果含有链接或特殊文件")
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if first == "" && !skipName(entry.Name()) && (archiveExts[ext] || imageExts[ext] || ext == ".prefab" || ext == ".fbx") {
			first = strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		}
		return nil
	})
	if err != nil || first == "" {
		return "", errors.New("下载目录里没有可入库的素材，或包含无法安全导入的文件")
	}
	return first, nil
}

func (lib *library) handleNetdisk(w http.ResponseWriter, r *http.Request) {
	user, q := currentUser(r), lib.netdisk
	admin := user != nil && user.Role == roleAdmin
	enabled := admin && q.enabled()
	setupAvailable := admin && q != nil && q.setup != nil && !enabled
	if r.Method == http.MethodGet {
		if enabled && r.URL.Query().Get("check") == "1" {
			if err := q.driver.authorized(r.Context()); err != nil {
				_, canAuthorize := q.driver.(netdiskLogin)
				writeJSON(w, 200, map[string]any{"enabled": true, "authorized": false, "canAuthorize": canAuthorize, "error": err.Error()})
			} else {
				writeJSON(w, 200, map[string]any{"enabled": true, "authorized": true})
			}
			return
		}
		jobs := []netdiskJobView{}
		if enabled {
			q.mu.Lock()
			for _, j := range q.jobs {
				if j.Owner == user.Name {
					jobs = append(jobs, netdiskJobView{j.ID, j.Target, j.Name, j.Stage, j.Status, j.Error, j.Folder, j.Status == "failed" && j.Stage != "transfer", j.Updated})
				}
			}
			q.mu.Unlock()
			slices.SortFunc(jobs, func(a, b netdiskJobView) int {
				if a.Updated > b.Updated {
					return -1
				}
				if a.Updated < b.Updated {
					return 1
				}
				return strings.Compare(b.ID, a.ID)
			})
		}
		writeJSON(w, 200, map[string]any{"enabled": enabled, "setupAvailable": setupAvailable, "jobs": jobs})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	var body struct {
		Text, Code, Name, Target, Retry, Action string
		Accept                                  bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	if body.Action == "open" {
		link, code, err := parsePanShare(body.Text, body.Code)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		u, _ := url.Parse(link)
		if code != "" {
			query := u.Query()
			query.Set("pwd", code)
			u.RawQuery = query.Encode()
		}
		writeJSON(w, 200, map[string]string{"url": u.String()})
		return
	}
	if body.Action == "setup" {
		if !admin || q == nil || q.setup == nil {
			writeJSON(w, 403, map[string]string{"error": "仅素材库管理员可以启用此服务的百度网盘自动导入"})
			return
		}
		if err := q.setup.install(r.Context()); err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		q.notify()
		writeJSON(w, 200, map[string]bool{"enabled": true})
		return
	}
	if enabled && (body.Action == "login" || body.Action == "exchange") {
		link, err := q.login(r.Context(), user.Name, body.Action, strings.TrimSpace(body.Code), body.Accept)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
		} else {
			writeJSON(w, 200, map[string]any{"url": link, "authorized": link == ""})
		}
		return
	}
	if body.Action != "" {
		writeJSON(w, 400, map[string]string{"error": "未知的网盘操作"})
		return
	}
	if !enabled {
		writeJSON(w, 403, map[string]string{"error": "自动下载需要在素材库服务端配置百度网盘"})
		return
	}
	id, err := q.enqueue(user, body.Text, body.Code, body.Name, body.Target, body.Retry)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 202, map[string]string{"id": id})
}

func (q *netdiskQueue) login(ctx context.Context, owner, action, code string, accept bool) (string, error) {
	driver, ok := q.driver.(netdiskLogin)
	if !ok {
		return "", errors.New("请在下载工具中完成授权")
	}
	q.loginMu.Lock()
	defer q.loginMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if action == "login" {
		if !accept {
			return "", errors.New("请先确认同意百度网盘命令行工具的使用声明")
		}
		if q.driver.authorized(ctx) == nil {
			return "", nil
		}
		if time.Now().Before(q.loginExpires) && q.loginOwner != owner {
			return "", errors.New("已有管理员正在授权")
		}
		link, err := driver.authorizationURL(ctx)
		if err == nil {
			q.loginOwner, q.loginExpires = owner, time.Now().Add(10*time.Minute)
		}
		return link, err
	}
	if q.loginOwner != owner || time.Now().After(q.loginExpires) {
		return "", errors.New("授权请求已过期，请重新生成授权链接")
	}
	if !panAuthCode.MatchString(code) {
		return "", errors.New("请粘贴百度页面显示的授权码")
	}
	if err := driver.authorize(ctx, code); err != nil {
		return "", err
	}
	q.loginOwner, q.loginExpires = "", time.Time{}
	return "", nil
}

func (q *netdiskQueue) enqueue(user *account, text, code, name, target, retry string) (string, error) {
	var job netdiskJob
	if retry == "" {
		link, pwd, err := parsePanShare(text, code)
		if err != nil {
			return "", err
		}
		name = strings.TrimSpace(name)
		if name != "" {
			if err := validFolderName(name); err != nil {
				return "", err
			}
		}
		base, err := q.lib.netdiskDestination(target, user)
		if err != nil {
			return "", err
		}
		shareKey := fmt.Sprintf("%x", sha256.Sum256([]byte(link+"\x00"+pwd)))
		job = netdiskJob{ID: randomHex(16), Owner: user.Name, Target: target, Base: base, Name: name, Link: link, Code: pwd, ShareKey: shareKey, Stage: "transfer"}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if retry != "" {
		job = q.jobs[retry]
		if job.Owner != user.Name || job.Status != "failed" || job.Stage == "transfer" {
			return "", errors.New("这个任务无法继续")
		}
	} else {
		for _, existing := range q.jobs {
			if existing.Owner == user.Name && existing.Target == target && existing.ShareKey == job.ShareKey &&
				(existing.Status == "queued" || existing.Status == "running" || existing.Status == "pending") {
				return existing.ID, nil
			}
		}
	}
	job.Status, job.Error = "queued", ""
	if err := q.saveLocked(job); err != nil {
		return "", errors.New("无法保存任务，请检查应用数据目录")
	}
	q.notify()
	return job.ID, nil
}
