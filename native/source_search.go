package main

// 自动图搜只收集候选，不调用确认/绑定接口。浏览器组件独立部署。
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type sourceWorkerConfig struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}
type sourceAttempt struct {
	Refresh bool   `json:"refresh,omitempty"`
	Key     string `json:"key"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"` // pending / running / candidates / empty / failed / skipped
	Error   string `json:"error,omitempty"`
	Count   int    `json:"count"`
	Updated int64  `json:"updated"`
}
type sourceJobData struct {
	Engine   string                   `json:"engine"`
	Queue    []string                 `json:"queue"`
	Attempts map[string]sourceAttempt `json:"attempts"`
	Message  string                   `json:"message"`
	Updated  int64                    `json:"updated"`
}
type sourceSearchJob struct {
	mu      sync.Mutex
	once    sync.Once
	data    sourceJobData
	config  sourceWorkerConfig
	running bool
	cancel  context.CancelFunc
	loadErr error
}
type sourceSearchResult struct {
	Query      string                  `json:"query,omitempty"`
	Candidates []sourceSearchCandidate `json:"candidates"`
	Error      string                  `json:"error,omitempty"`
	Blocked    bool                    `json:"blocked,omitempty"`
	Complete   bool                    `json:"complete"`
	Skipped    bool                    `json:"skipped,omitempty"`
}
type sourceSearchCandidate struct {
	sourceCandidate
	Image string `json:"image,omitempty"`
}

var errSourceSkip = errors.New("素材已不存在、标识不唯一或已有来源，已跳过")

func (lib *library) initSourceSearch() {
	j := &lib.sourceSearch
	j.once.Do(func() {
		j.data.Attempts = map[string]sourceAttempt{}
		if b, err := os.ReadFile(lib.dataPath("source-search.json")); err == nil {
			j.loadErr = json.Unmarshal(b, &j.data)
		} else if !os.IsNotExist(err) {
			j.loadErr = err
		}
		if j.data.Attempts == nil {
			j.data.Attempts = map[string]sourceAttempt{}
		}
		for k, a := range j.data.Attempts {
			if a.Status == "running" {
				a.Status = "pending"
				j.data.Attempts[k] = a
				j.data.Message = "上次任务被中断，点击继续搜索"
			}
		}
		if b, err := os.ReadFile(lib.dataPath("source-worker.json")); err == nil {
			_ = json.Unmarshal(b, &j.config)
		}
	})
}
func (lib *library) saveSourceJobLocked() error {
	lib.sourceSearch.data.Updated = time.Now().UnixMilli()
	return writeJSONAtomic(lib.dataPath("source-search.json"), lib.sourceSearch.data)
}
func (lib *library) sourceJobSnapshot() map[string]any {
	lib.initSourceSearch()
	j := &lib.sourceSearch
	j.mu.Lock()
	defer j.mu.Unlock()
	counts := map[string]int{}
	current := ""
	failures := []sourceAttempt{}
	for _, key := range j.data.Queue {
		a := j.data.Attempts[key]
		counts[a.Status]++
		if a.Status == "running" {
			current = a.Title
		}
		if a.Status == "failed" && len(failures) < 50 {
			a.Key = ""
			failures = append(failures, a)
		}
	}
	message := j.data.Message
	if j.loadErr != nil {
		message = "任务记录读取失败，请检查应用数据目录"
	}
	return map[string]any{"running": j.running, "configured": j.config.URL != "" && j.config.Token != "", "engine": j.data.Engine, "total": len(j.data.Queue), "counts": counts, "current": current, "message": message, "failures": failures, "updated": j.data.Updated}
}
func validWorkerConfig(c sourceWorkerConfig) error {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("请填写浏览器组件的完整服务地址，不带路径或账号")
	}
	loopback := u.Hostname() == "localhost"
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		loopback = ip.IsLoopback()
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return errors.New("远程组件必须使用 HTTPS；同一台 NAS 可用 http://127.0.0.1:18892")
	}
	if len(c.Token) < 32 || len(c.Token) > 256 || strings.ContainsAny(c.Token, "\r\n") {
		return errors.New("组件密钥需要 32–256 个字符")
	}
	return nil
}

// 服务地址只由管理员配置。禁止跳转，避免把组件密钥传给其他站点；不使用系统代理访问回环服务。
var sourceWorkerHTTP = &http.Client{Timeout: 150 * time.Second, Transport: &http.Transport{TLSHandshakeTimeout: 10 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func callSourceWorker(ctx context.Context, c sourceWorkerConfig, path string, body any, out any) error {
	if err := validWorkerConfig(c); err != nil {
		return err
	}
	var data []byte
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := sourceWorkerHTTP.Do(req)
	if err != nil {
		return errors.New("浏览器组件无法连接或响应超时，请检查组件是否运行")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return errors.New("读取浏览器组件响应失败")
	}
	if res.StatusCode != 200 {
		if res.StatusCode == 401 {
			return errors.New("浏览器组件密钥不正确")
		}
		return fmt.Errorf("浏览器组件返回 HTTP %d", res.StatusCode)
	}
	if json.Unmarshal(b, out) != nil {
		return errors.New("浏览器组件返回格式错误")
	}
	return nil
}
func (lib *library) handleSourceWorker(w http.ResponseWriter, r *http.Request) {
	lib.initSourceSearch()
	j := &lib.sourceSearch
	if r.Method == http.MethodGet {
		j.mu.Lock()
		c := j.config
		j.mu.Unlock()
		writeJSON(w, 200, map[string]any{"url": c.URL, "hasToken": c.Token != ""})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var c sourceWorkerConfig
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&c) != nil {
		writeJSON(w, 400, map[string]string{"error": "配置格式错误"})
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		writeJSON(w, 409, map[string]string{"error": "请先暂停自动搜索"})
		return
	}
	c.URL = strings.TrimRight(strings.TrimSpace(c.URL), "/")
	if c.Token == "" && c.URL == j.config.URL {
		c.Token = j.config.Token
	}
	if err := validWorkerConfig(c); err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var health struct {
		Service string `json:"service"`
		Version int    `json:"version"`
	}
	if err := callSourceWorker(ctx, c, "/health", nil, &health); err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	if health.Service != "vrc-source-worker" || health.Version != 1 {
		writeJSON(w, 502, map[string]string{"error": "不是兼容的搜图组件"})
		return
	}
	if err := writeJSONAtomic(lib.dataPath("source-worker.json"), c); err != nil {
		writeJSON(w, 500, map[string]string{"error": "配置保存失败"})
		return
	}
	j.config = c
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func sourceAttemptKey(engine, key string) string { return engine + "\x00" + key }
func (lib *library) handleSourceSearch(w http.ResponseWriter, r *http.Request) {
	lib.initSourceSearch()
	j := &lib.sourceSearch
	if r.Method == http.MethodGet {
		writeJSON(w, 200, lib.sourceJobSnapshot())
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		Action, ID, Dir, Q, Engine string
		Consent                    bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&b) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	err := func() error {
		j.mu.Lock()
		defer j.mu.Unlock()
		if b.Action == "stop" {
			if j.cancel != nil {
				j.cancel()
			}
			j.data.Message = "正在暂停，已保存的候选不受影响"
			return nil
		}
		if j.loadErr != nil {
			return errors.New("任务记录读取失败，不能覆盖原记录")
		}
		if j.running {
			return errors.New("已有自动搜索任务正在运行")
		}
		if !b.Consent {
			return errors.New("开始前请勾选允许将封面缩略图发送到所选搜索引擎")
		}
		if err := validWorkerConfig(j.config); err != nil {
			return errors.New("请先连接浏览器搜图组件")
		}
		previous := j.data
		next := j.data
		next.Queue = append([]string{}, j.data.Queue...)
		next.Attempts = map[string]sourceAttempt{}
		for k, a := range j.data.Attempts {
			next.Attempts[k] = a
		}
		switch b.Action {
		case "start":
			for _, k := range next.Queue {
				if next.Attempts[k].Status == "pending" {
					return errors.New("当前任务还有未完成项，请先点击继续；不能覆盖断点队列")
				}
			}
			if b.Engine != "lens" && b.Engine != "bing" {
				return errors.New("请选择 Google Lens 或 Bing")
			}
			next.Engine = b.Engine
			next.Queue = nil
			lib.mu.RLock()
			items := []*Item{}
			for _, item := range lib.byID {
				p := treePath(item.Root, item.Dir)
				if !needsBooth(item) || (b.ID != "" && item.ID != b.ID) || (b.Dir != "" && p != b.Dir && !strings.HasPrefix(p, b.Dir+"/")) {
					continue
				}
				if b.Q != "" && !strings.Contains(strings.ToLower(item.Title+" "+p), strings.ToLower(b.Q)) {
					continue
				}
				key := sourceAttemptKey(b.Engine, bindKey(item))
				if b.ID == "" {
					if _, ok := next.Attempts[key]; ok {
						continue
					}
					if len(lib.settings.SourceReviews[bindKey(item)].Candidates) > 0 {
						continue
					}
				}
				items = append(items, item)
			}
			sort.Slice(items, func(i, k int) bool { return items[i].ID < items[k].ID })
			for _, item := range items {
				key := sourceAttemptKey(b.Engine, bindKey(item))
				if containsString(next.Queue, key) {
					continue
				}
				next.Queue = append(next.Queue, key)
				next.Attempts[key] = sourceAttempt{Key: bindKey(item), ID: item.ID, Title: item.Title, Status: "pending", Updated: time.Now().UnixMilli(), Refresh: b.ID != ""}
			}
			lib.mu.RUnlock()
		case "resume":
		case "retry":
			for _, key := range next.Queue {
				a := next.Attempts[key]
				if a.Status == "failed" {
					a.Status = "pending"
					a.Error = ""
					a.Refresh = true
					next.Attempts[key] = a
				}
			}
		default:
			return errors.New("未知操作")
		}
		pending := 0
		for _, key := range next.Queue {
			if next.Attempts[key].Status == "pending" {
				pending++
			}
		}
		if pending == 0 {
			return errors.New("没有待搜索项；已搜过的会跳过，可重试失败项或单独重搜当前素材")
		}
		next.Message = "正在自动搜索，候选需要人工核对"
		j.data = next
		if err := lib.saveSourceJobLocked(); err != nil {
			j.data = previous
			return errors.New("任务保存失败，未开始搜索")
		}
		ctx, cancel := context.WithCancel(context.Background())
		j.running = true
		j.cancel = cancel
		go lib.runSourceSearch(ctx, j.config, lib.searchSourceItem, 5*time.Second)
		return nil
	}()
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, lib.sourceJobSnapshot())
}

type sourceSearchFunc func(context.Context, sourceWorkerConfig, string, sourceAttempt) (sourceSearchResult, error)

func (lib *library) runSourceSearch(ctx context.Context, config sourceWorkerConfig, search sourceSearchFunc, interval time.Duration) {
	j := &lib.sourceSearch
	fails := 0
	defer func() {
		j.mu.Lock()
		j.running = false
		j.cancel = nil
		if err := lib.saveSourceJobLocked(); err != nil {
			j.data.Message = "任务进度保存失败，请检查磁盘空间"
		}
		j.mu.Unlock()
	}()
	for {
		j.mu.Lock()
		if ctx.Err() != nil {
			j.data.Message = "已暂停，点击继续搜索"
			j.mu.Unlock()
			return
		}
		key := ""
		var a sourceAttempt
		for _, k := range j.data.Queue {
			if j.data.Attempts[k].Status == "pending" {
				key = k
				a = j.data.Attempts[k]
				break
			}
		}
		if key == "" {
			hits, failed := 0, 0
			for _, k := range j.data.Queue {
				a := j.data.Attempts[k]
				if a.Status == "candidates" {
					hits++
				}
				if a.Status == "failed" {
					failed++
				}
			}
			j.data.Message = fmt.Sprintf("本轮结束：%d 项有候选，%d 项失败。", hits, failed)
			if hits > 0 {
				j.data.Message += "可切换到已有候选核对。"
			}
			if failed > 0 {
				j.data.Message += "失败项未算作无结果，可以重试。"
			}
			j.mu.Unlock()
			return
		}
		a.Status = "running"
		j.data.Attempts[key] = a
		engine := j.data.Engine
		if err := lib.saveSourceJobLocked(); err != nil {
			a.Status = "pending"
			j.data.Attempts[key] = a
			j.data.Message = "任务进度保存失败，已停止"
			j.mu.Unlock()
			return
		}
		j.mu.Unlock()
		res, err := search(ctx, config, engine, a)
		status, msg, count := "empty", "", 0
		if ctx.Err() != nil {
			status = "pending"
		} else if res.Skipped {
			status = "skipped"
			msg = res.Error
		} else if err != nil {
			status = "failed"
			msg = err.Error()
		} else if res.Error != "" {
			status = "failed"
			msg = res.Error
		} else if !res.Complete {
			status = "failed"
			msg = "搜索页面没有给出完整结果，请检查浏览器组件"
		} else {
			count, err = lib.storeAutoCandidates(a, res.Candidates)
			if errors.Is(err, errSourceSkip) {
				status = "skipped"
				msg = err.Error()
			} else if err != nil {
				status = "failed"
				msg = err.Error()
				res.Blocked = true
			} else if count > 0 {
				status = "candidates"
			}
		}
		j.mu.Lock()
		a.Status = status
		a.Error = msg
		a.Count = count
		a.Updated = time.Now().UnixMilli()
		j.data.Attempts[key] = a
		if status == "failed" {
			fails++
		} else {
			fails = 0
		}
		stop := res.Blocked || fails >= 3
		if stop {
			j.data.Message = "自动搜索已暂停：" + msg + "；处理后可重试失败项"
		}
		if err := lib.saveSourceJobLocked(); err != nil {
			j.data.Message = "任务进度保存失败，已停止"
			stop = true
		}
		j.mu.Unlock()
		if stop {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
}
func (lib *library) sourceItemForAttempt(a sourceAttempt) (Item, error) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	var found *Item
	for _, item := range lib.byID {
		if bindKey(item) == a.Key {
			if found != nil {
				return Item{}, errors.New("素材标识不唯一，请先核对重复素材")
			}
			found = item
		}
	}
	if found == nil {
		return Item{}, errors.New("素材已移动、改名或不存在，请刷新清单")
	}
	if !needsBooth(found) {
		return Item{}, errors.New("素材已有来源，已跳过")
	}
	item := *found
	return item, nil
}
func (lib *library) searchSourceItem(ctx context.Context, c sourceWorkerConfig, engine string, a sourceAttempt) (sourceSearchResult, error) {
	item, err := lib.sourceItemForAttempt(a)
	if err != nil {
		return sourceSearchResult{Skipped: true, Error: err.Error()}, nil
	}
	if item.Cover == "" {
		return sourceSearchResult{Skipped: true, Error: "没有可搜索的封面"}, nil
	}
	file, _, ok := lib.resolveFile(item.ID, item.Cover)
	if !ok {
		return sourceSearchResult{}, errors.New("封面已不存在")
	}
	dir, err := os.MkdirTemp(lib.dataDir, "source-search-")
	if err != nil {
		return sourceSearchResult{}, err
	}
	defer os.RemoveAll(dir)
	target := filepath.Join(dir, "cover.jpg")
	select {
	case thumbSlots <- struct{}{}:
	case <-ctx.Done():
		return sourceSearchResult{}, ctx.Err()
	}
	err = makeThumb(file, target, 720, 84)
	<-thumbSlots
	if err != nil {
		return sourceSearchResult{}, errors.New("封面无法解码")
	}
	image, err := os.ReadFile(target)
	if err != nil {
		return sourceSearchResult{}, err
	}
	var result sourceSearchResult
	err = callSourceWorker(ctx, c, "/search", map[string]any{"engine": engine, "image": base64.StdEncoding.EncodeToString(image), "refresh": a.Refresh}, &result)
	// Bing 有时把图片转成文字查询。明确记录这条较弱的证据，不伪称视觉一致。
	if err == nil && ctx.Err() == nil && engine == "bing" && result.Complete && !result.Blocked && result.Error == "" && len(result.Candidates) == 0 && strings.TrimSpace(result.Query) != "" && len(result.Query) <= 800 {
		found, searchErr := searchBooth(result.Query)
		if searchErr != nil {
			return sourceSearchResult{}, fmt.Errorf("Bing 已提取关键词，但 BOOTH 搜索失败：%w", searchErr)
		}
		for _, b := range found {
			result.Candidates = append(result.Candidates, sourceSearchCandidate{sourceCandidate: sourceCandidate{URL: b.URL, Name: b.Name, Shop: b.Shop, Thumb: b.Thumb, Evidence: "Bing 从封面提取关键词：" + result.Query + "；BOOTH 名称检索候选，未核对图片"}})
			if len(result.Candidates) >= 6 {
				break
			}
		}
		var wg sync.WaitGroup
		slots := make(chan struct{}, 2)
		for i := range result.Candidates {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				defer func() { <-slots }()
				result.Candidates[i].Image = autoBoothThumb(ctx, result.Candidates[i].Thumb)
			}(i)
		}
		wg.Wait()
	}
	return result, err
}

// 此入口只接收 BOOTH 搜索卡片解析器给出的官方 CDN 图。固定主机且验证 TLS，
// 使用系统网络栈兼容代理的 fake-IP；不改变任意用户链接的 DNS/IP 检查。
var autoBoothImageHTTP = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) > 2 || !autoBoothImageURL(r.URL.String()) {
		return errors.New("不支持的图片跳转")
	}
	return nil
}}

func autoBoothImageURL(raw string) bool {
	u, err := safeSourceURL(raw)
	return err == nil && u.Host == "booth.pximg.net"
}
func autoBoothThumb(ctx context.Context, ref string) string {
	if !autoBoothImageURL(ref) {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", boothUserAgent)
	res, err := autoBoothImageHTTP.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 80001))
	if err != nil || len(b) > 80000 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}
func (lib *library) storeAutoCandidates(a sourceAttempt, candidates []sourceSearchCandidate) (int, error) {
	clean := []sourceCandidate{}
	seen := map[string]bool{}
	for _, raw := range candidates {
		c, err := normalizeSource(raw.sourceCandidate)
		if err != nil || seen[c.ID] {
			continue
		}
		if c.Platform != "booth" && c.Platform != "gumroad" && c.Platform != "jinxxy" && c.Platform != "itch.io" && c.Platform != "payhip" {
			continue
		}
		seen[c.ID] = true
		if raw.Image != "" && len(raw.Image) < 110000 {
			data, err := base64.StdEncoding.DecodeString(raw.Image)
			if err == nil {
				cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
				if e == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width*cfg.Height <= 2_000_000 && (format == "jpeg" || format == "png" || format == "webp") {
					hash := fmt.Sprintf("%x", sha256.Sum256(data))
					dir := lib.dataPath("source-previews")
					if os.MkdirAll(dir, 0700) == nil && writeBytesAtomic(filepath.Join(dir, hash), data) == nil {
						c.Preview = hash
					}
				}
			}
		}
		clean = append(clean, c)
		if len(clean) >= 6 {
			break
		}
	}
	count := 0
	if len(clean) == 0 {
		return 0, nil
	}
	err := lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		var found *Item
		for _, item := range lib.byID {
			if bindKey(item) == a.Key {
				if found != nil {
					return errSourceSkip
				}
				found = item
			}
		}
		if found == nil || !needsBooth(found) {
			return errSourceSkip
		}
		for _, c := range clean {
			rev := rows[a.Key]
			exists := false
			for i, old := range rev.Candidates {
				if old.ID != c.ID {
					continue
				}
				exists = true
				if old.Preview == "" {
					old.Preview = c.Preview
				}
				if old.Thumb == "" {
					old.Thumb = c.Thumb
				}
				if old.Name == "" {
					old.Name = c.Name
				}
				rev.Candidates[i] = old
				rev.Updated = time.Now().UnixMilli()
				rows[a.Key] = rev
				break
			}
			if exists {
				count++
				continue
			}
			if len(rows[a.Key].Candidates) >= 30 {
				break
			}
			if err := addSourceCandidate(rows, a.Key, c); err != nil {
				return err
			}
			count++
			if count >= 6 {
				break
			}
		}
		return nil
	})
	return count, err
}
