package main

// 商品来源候选独立于确认结果；导入和搜索永远不会自动绑定。
import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type sourceCandidate struct {
	gone     bool            // 仅用于本次公开商品请求的 404/410 响应
	Linked   bool            `json:"linked,omitempty"`
	Details  *productDetails `json:"details,omitempty"`
	ID       string          `json:"id"`
	Platform string          `json:"platform"`
	URL      string          `json:"url"`
	Name     string          `json:"name"`
	Shop     string          `json:"shop,omitempty"`
	Thumb    string          `json:"thumb,omitempty"`
	Evidence string          `json:"evidence,omitempty"`
	Rejected bool            `json:"rejected,omitempty"`
	Preview  string          `json:"preview,omitempty"` // 内容哈希，仅由自动搜图生成
}

type sourceReview struct {
	Candidates []sourceCandidate `json:"candidates"`
	Confirmed  string            `json:"confirmed,omitempty"`
	Updated    int64             `json:"updated"`
}

// canonicalSource 不接受短链接、登录参数、任意协议或伪造的平台域名。
func canonicalSource(raw string) (string, string, error) {
	if bindPattern.MatchString(raw) {
		raw = "https://booth.pm/ja/items/" + strings.TrimSpace(raw)
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || len(raw) > 4096 || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", errors.New("请使用完整的 HTTPS 商品链接")
	}
	host := strings.ToLower(u.Hostname())
	if !validSourceHost(host) {
		return "", "", errors.New("请使用公开商店的商品链接，不能使用本机或内网地址")
	}
	p := strings.Trim(u.Path, "/")
	parts := strings.Split(p, "/")
	platform := host
	knownPayhipShop := host == "novapies.com" || host == "www.novapies.com"
	switch {
	case host == "booth.pm" || strings.HasSuffix(host, ".booth.pm"):
		if len(parts) == 3 && parts[1] == "items" {
			parts = parts[1:]
		}
		if len(parts) != 2 || parts[0] != "items" || !bindPattern.MatchString(parts[1]) {
			return "", "", errors.New("需要 BOOTH 商品页 /items/商品号")
		}
		return "booth", "https://booth.pm/ja/items/" + parts[1], nil
	case strings.HasSuffix(host, ".gumroad.com") || host == "gumroad.com":
		if len(parts) != 2 || parts[0] != "l" || parts[1] == "" {
			return "", "", errors.New("需要 Gumroad 商品页 /l/商品标识")
		}
		platform = "gumroad"
	case host == "jinxxy.com" || host == "www.jinxxy.com":
		platform = "jinxxy"
	case strings.HasSuffix(host, ".itch.io"):
		platform = "itch.io"
	case host == "payhip.com" || host == "www.payhip.com":
		if len(parts) != 2 || parts[0] != "b" || !payhipCode.MatchString(parts[1]) {
			return "", "", errors.New("需要 Payhip 商品页 /b/商品标识")
		}
		host, platform = "payhip.com", "payhip"
	case len(parts) == 2 && parts[0] == "b" && payhipCode.MatchString(parts[1]):
		// 独立店铺保留原域名。其他站点也可能使用 /b/，仅凭路径不能认作 Payhip。
		if knownPayhipShop || u.Query().Get("layout") == "mp" {
			platform = "payhip"
		}
	}
	if p == "" {
		return "", "", errors.New("请粘贴商品页，不能只填写商店首页")
	}
	u.Host = host
	if platform == "gumroad" || platform == "jinxxy" || platform == "itch.io" || platform == "payhip" {
		u.RawQuery = ""
		u.ForceQuery = false
		if platform == "payhip" && host != "payhip.com" && !knownPayhipShop {
			u.RawQuery = "layout=mp"
		}
	} else {
		query := u.Query()
		for key := range query {
			if strings.HasPrefix(strings.ToLower(key), "utm_") {
				query.Del(key)
			}
		}
		u.RawQuery = query.Encode()
	}
	u.Fragment = ""
	u.Path = "/" + p
	u.RawPath = ""
	return platform, u.String(), nil
}

func normalizeSource(c sourceCandidate) (sourceCandidate, error) {
	platform, ref, err := canonicalSource(c.URL)
	if err != nil {
		return c, err
	}
	c.URL, c.Platform = ref, platform
	h := sha256.Sum256([]byte(ref))
	c.ID = hex.EncodeToString(h[:12])
	for _, v := range []string{c.Name, c.Shop, c.Evidence} {
		if len(v) > 2000 {
			return c, errors.New("候选文字过长（最多 2000 字节）")
		}
	}
	c.Name = strings.TrimSpace(c.Name)
	c.Shop = strings.TrimSpace(c.Shop)
	c.Evidence = strings.TrimSpace(c.Evidence)
	if c.Thumb != "" {
		if _, err := safeSourceURL(c.Thumb); err != nil {
			return c, errors.New("封面必须是公开 HTTPS 图片地址")
		}
	}
	// 外部导入不能声称已核对或提供可信相似度。
	c.Linked = false
	c.Details = nil
	c.Rejected = false
	c.Preview = ""
	return c, nil
}

// 旧版按独立域名保存的商品也要能刷新和解除。同商品不同查询参数合并后优先保留已确认的记录。
func (rev *sourceReview) normalizePayhipLinks() {
	var seen map[string]int
	confirmed := rev.Confirmed
	rows := rev.Candidates[:0]
	for _, c := range rev.Candidates {
		selected := c.ID == confirmed
		if c.Platform != "payhip" && strings.Contains(c.URL, "/b/") {
			if fresh, err := normalizeSource(sourceCandidate{URL: c.URL}); err == nil && fresh.Platform == "payhip" {
				if selected {
					rev.Confirmed = fresh.ID
				}
				if c.Name == c.URL {
					c.Name = fresh.URL
				}
				c.Platform, c.URL, c.ID = fresh.Platform, fresh.URL, fresh.ID
			}
		}
		if c.Platform == "payhip" {
			if seen == nil {
				seen = map[string]int{}
			}
			if i, ok := seen[c.ID]; ok {
				old := rows[i]
				if !selected && (rev.Confirmed == c.ID || c.Rejected || !old.Rejected && c.Details == nil) {
					old, c = c, old
				}
				if c.Details == nil && !old.Rejected {
					c.Details = old.Details
					c.Thumb = firstNonEmpty(c.Thumb, old.Thumb)
					c.Name = firstNonEmpty(c.Name, old.Name)
					c.Shop = firstNonEmpty(c.Shop, old.Shop)
				}
				c.Linked = c.Linked || old.Linked
				rows[i] = c
				continue
			}
			seen[c.ID] = len(rows)
		}
		rows = append(rows, c)
	}
	rev.Candidates = rows
}

// 旧版把再次粘贴的商品标为附加来源。没有独立 BOOTH 绑定时采用最后追加的
// 有效关联，其余保留为候选，不删除已经读到的资料，也不在解除后自动恢复。
func (s *settings) collapseProductLinks() {
	for key, rev := range s.SourceReviews {
		rev.normalizePayhipLinks()
		last := ""
		booth := s.BoothBinds[key] != "" || rev.Confirmed == ""
		for i, c := range rev.Candidates {
			if c.Platform == "booth" && c.ID == rev.Confirmed {
				booth = true
			}
			if c.Linked && !c.Rejected && c.Platform != "booth" {
				last = c.ID
			}
			rev.Candidates[i].Linked = false
		}
		if !booth && last != "" {
			rev.Confirmed = last
		}
		s.SourceReviews[key] = rev
	}
}

func (lib *library) confirmedSource(item *Item) *sourceCandidate {
	r := lib.settings.SourceReviews[bindKey(item)]
	for _, c := range r.Candidates {
		if c.ID == r.Confirmed && !c.Rejected {
			if item.Booth != "" && (c.Platform != "booth" || parseBoothRef(c.URL) != item.Booth) {
				return nil
			}
			return &c
		}
	}
	return nil
}

func (lib *library) applySources(items []*Item) {
	for _, item := range items {
		// 明确填写的来源优先于从文件名自动推断的商品号。
		key := bindKey(item)
		if item.Booth != "" && lib.settings.BoothBinds[key] == "" && !lib.importBindingLocked(item) {
			rev := lib.settings.SourceReviews[key]
			for _, c := range rev.Candidates {
				if c.ID == rev.Confirmed && !c.Rejected && c.Platform != "booth" {
					item.Booth = ""
					break
				}
			}
		}
		item.Source = lib.confirmedSource(item)
		item.NoSource = ""
		if item.Booth == "" && item.Source == nil {
			item.NoSource = lib.settings.NoSource[bindKey(item)]
		}
	}
}

// 无公开来源的原因：自己做的、别人做的但没在商店卖、找不到来源
var noSourceReasons = map[string]string{"self": "自制", "private": "未公开发售", "delisted": "商店已下架", "unknown": "来源未知"}

// handleNoSource：POST /api/no-source {ids, reason}。把素材标为无公开来源（reason 为空 = 撤销）。
// 标过的不算「没有商品来源」，批量找 Booth 号、自动搜图、候选清单都跳过；已有 BOOTH 号或已确认来源的不改。
func (lib *library) handleNoSource(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		IDs    []string `json:"ids"`
		Reason string   `json:"reason"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b) != nil || len(b.IDs) == 0 || len(b.IDs) > 20000 {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	if b.Reason != "" && noSourceReasons[b.Reason] == "" {
		writeJSON(w, 400, map[string]string{"error": "未知原因"})
		return
	}
	changed, skipped := 0, 0
	var keys []string // 这次新标的素材（计贡献）
	err := lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		for _, id := range b.IDs {
			item := lib.item(id)
			if item == nil {
				continue
			}
			key := bindKey(item)
			if b.Reason != "" && (item.Booth != "" || lib.confirmedSource(item) != nil) {
				skipped++
				continue
			}
			if s.NoSource[key] == b.Reason {
				continue
			}
			if b.Reason == "" {
				delete(s.NoSource, key)
			} else {
				s.NoSource[key] = b.Reason
				keys = append(keys, "nosrc:"+key)
			}
			changed++
		}
		return nil
	})
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if changed > 0 {
		text := fmt.Sprintf("撤销 %d 个素材的「无公开来源」", changed)
		if b.Reason != "" {
			text = fmt.Sprintf("把 %d 个素材标为无公开来源（%s）", changed, noSourceReasons[b.Reason])
		}
		lib.note(r, "bind", text)
		if len(keys) > 0 {
			lib.contrib(r, "bind", text, lib.contribs.pts("nosource"), keys, nil)
		}
	}
	writeJSON(w, 200, map[string]int{"changed": changed, "skipped": skipped})
}

// 修改候选时复制记录，持锁先写盘后发布，保存失败不产生半确认状态。
func (lib *library) updateSources(change func(map[string]sourceReview, *settings) error) error {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	next := lib.settings
	next.SourceReviews = make(map[string]sourceReview, len(lib.settings.SourceReviews))
	for k, r := range lib.settings.SourceReviews {
		r.Candidates = append([]sourceCandidate{}, r.Candidates...)
		next.SourceReviews[k] = r
	}
	next.BoothBinds = make(map[string]string, len(lib.settings.BoothBinds))
	for k, v := range lib.settings.BoothBinds {
		next.BoothBinds[k] = v
	}
	next.NoSource = make(map[string]string, len(lib.settings.NoSource))
	for k, v := range lib.settings.NoSource {
		next.NoSource[k] = v
	}
	if err := change(next.SourceReviews, &next); err != nil {
		return err
	}
	if err := writeJSONAtomic(lib.dataPath("settings.json"), next); err != nil {
		return fmt.Errorf("保存失败：%w", err)
	}
	lib.settings = next
	lib.catalogRevision.Add(1)
	if lib.index != nil {
		lib.applyBinds(lib.index.Items)
		lib.applySources(lib.index.Items)
	}
	return nil
}

func addSourceCandidate(rows map[string]sourceReview, key string, c sourceCandidate) error {
	r := rows[key]
	for _, old := range r.Candidates {
		if old.ID == c.ID {
			return nil
		}
	}
	if len(r.Candidates) >= 30 {
		return errors.New("每个素材最多保存 30 个候选")
	}
	r.Candidates = append(r.Candidates, c)
	r.Updated = time.Now().UnixMilli()
	rows[key] = r
	return nil
}

type sourceQueueRow struct {
	Item   itemView       `json:"item"`
	Key    string         `json:"key"`
	Review sourceReview   `json:"review"`
	Search *sourceAttempt `json:"search,omitempty"`
}

func (lib *library) handleSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "需要 GET"})
		return
	}
	q := r.URL.Query()
	dir := strings.Trim(q.Get("dir"), "/")
	filter := q.Get("status")
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(0, offset)
	limit := 50
	lib.initSourceSearch()
	lib.sourceSearch.mu.Lock()
	attempts := map[string]sourceAttempt{}
	for _, a := range lib.sourceSearch.data.Attempts {
		if old, ok := attempts[a.Key]; !ok || a.Updated >= old.Updated {
			attempts[a.Key] = a
		}
	}
	lib.sourceSearch.mu.Unlock()
	if q.Get("export") == "1" {
		limit = 100000
		offset = 0
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	vis := lib.visibilityFor(r)
	var tree *treeNode
	if vis != nil && vis.streamer {
		tree = lib.treeFor(vis)
	}
	rows := []sourceQueueRow{}
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if !vis.allows(lib, item) {
				continue
			}
			if id := q.Get("id"); id != "" && item.ID != id {
				continue
			}
			p := treePath(item.Root, item.Dir)
			if dir != "" && p != dir && !strings.HasPrefix(p, dir+"/") {
				continue
			}
			key := bindKey(item)
			attempt, searched := attempts[key]
			rev := lib.settings.SourceReviews[key]
			if vis != nil && vis.streamer {
				rev.Candidates = slices.DeleteFunc(slices.Clone(rev.Candidates), func(c sourceCandidate) bool {
					return !vis.streamBoothVisible(lib, parseBoothRef(c.URL), c.Name+" "+c.Evidence)
				})
			}
			source := lib.confirmedSource(item)
			pending := 0
			for _, c := range rev.Candidates {
				if !c.Rejected {
					pending++
				}
			}
			if q.Get("id") == "" {
				switch filter {
				case "failed":
					if !searched || attempt.Status != "failed" || !needsBooth(item) {
						continue
					}
				case "unsearched":
					if searched || !needsBooth(item) {
						continue
					}
				case "confirmed":
					if source == nil && item.Booth == "" {
						continue
					}
				case "candidates":
					if source != nil || item.Booth != "" || pending == 0 {
						continue
					}
				case "all":
				default:
					if !needsBooth(item) {
						continue
					}
				}
			}
			if term := strings.ToLower(strings.TrimSpace(q.Get("q"))); term != "" && !strings.Contains(strings.ToLower(item.Title+" "+p), term) {
				continue
			}
			if rev.Candidates == nil {
				rev.Candidates = []sourceCandidate{}
			}
			row := sourceQueueRow{Item: lib.view(item), Key: key, Review: rev}
			lib.filterStreamLinks(&row.Item, vis, func(p string) bool { return findNode(tree, p) != nil })
			if searched {
				row.Search = &attempt
			}
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Review.Updated != rows[j].Review.Updated {
			return rows[i].Review.Updated > rows[j].Review.Updated
		}
		return rows[i].Item.ID < rows[j].Item.ID
	})
	total := len(rows)
	offset = min(offset, total)
	rows = rows[offset:min(total, offset+limit)]
	if q.Get("export") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="source-candidates.json"`)
	}
	writeJSON(w, 200, map[string]any{"version": 1, "total": total, "offset": offset, "rows": rows})
}

func (lib *library) handleSourceReview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		ID          string          `json:"id"`
		Action      string          `json:"action"`
		Candidate   sourceCandidate `json:"candidate"`
		CandidateID string          `json:"candidateId"`
		Reviewed    bool            `json:"reviewed"`
		Expected    string          `json:"expected"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&b) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	var err error
	if b.Action == "add" {
		b.Candidate, err = normalizeSource(b.Candidate)
	}
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	err = lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		item := lib.item(b.ID)
		if item == nil {
			return errors.New("素材已不存在，请刷新")
		}
		key := bindKey(item)
		for id, other := range lib.byID {
			if id != item.ID && bindKey(other) == key {
				return errors.New("存在同名同大小的素材，无法唯一关联；请先核对重复素材")
			}
		}
		rev := rows[key]
		if b.Action == "add" {
			return addSourceCandidate(rows, key, b.Candidate)
		}
		if rev.Confirmed != b.Expected {
			return errors.New("来源已被其他操作修改，请刷新后重新核对")
		}
		if b.Action == "unconfirm" {
			if item.Booth != "" {
				return errors.New("BOOTH 已绑定，请使用详情里的更换商品号功能")
			}
			rev.Confirmed = ""
		} else {
			at := -1
			for i, c := range rev.Candidates {
				if c.ID == b.CandidateID {
					at = i
					break
				}
			}
			if at < 0 {
				return errors.New("候选已不存在")
			}
			c := &rev.Candidates[at]
			switch b.Action {
			case "confirm":
				if !b.Reviewed || c.Rejected {
					return errors.New("请先核对封面、作者与适配版本，排除的候选需要先恢复")
				}
				booth := ""
				if c.Platform == "booth" {
					booth = parseBoothRef(c.URL)
				}
				if item.Booth != "" && booth != item.Booth {
					return errors.New("已有 BOOTH 绑定，请先在详情中更换商品号")
				}
				rev.Confirmed = c.ID
				delete(s.NoSource, key)
				if booth != "" {
					s.BoothBinds[key] = booth
				}
			case "reject":
				if c.ID == rev.Confirmed {
					return errors.New("不能排除已确认的来源，请先撤销确认")
				}
				c.Rejected = true
			case "restore":
				c.Rejected = false
			default:
				return errors.New("未知操作")
			}
		}
		rev.Updated = time.Now().UnixMilli()
		rows[key] = rev
		return nil
	})
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	lib.note(r, "bind", "商品来源核对："+b.Action+" · "+b.ID)
	if b.Action == "confirm" {
		lib.mu.RLock()
		item := lib.item(b.ID)
		key, title := "", ""
		if item != nil {
			key, title = bindKey(item), item.Title
		}
		lib.mu.RUnlock()
		if key != "" {
			lib.contrib(r, "bind", "确认「"+title+"」的商品来源", lib.contribs.pts("bind"), []string{"bind:" + key}, nil)
			lib.touchMatch(key)
		}
	}
	if b.Action == "confirm" || b.Action == "unconfirm" {
		lib.products.scheduleClean()
		if b.Expected != "" {
			lib.detachProductArchive(b.ID, b.Expected)
		}
		if b.Action == "confirm" {
			lib.queueProduct(b.ID, false)
		}
		// 重新分析整个库要好几秒（素材多时更久），放后台做，确认马上返回
		go func() {
			lib.rematch()
			select {
			case lib.boothWake <- struct{}{}:
			default:
			}
		}()
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// 批量导入按导出的 key 或当前素材 ID 定位，不用文件名模糊匹配，也不导入确认状态。
func (lib *library) handleSourceImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var b struct {
		Rows []struct {
			Key        string            `json:"key"`
			ID         string            `json:"id"`
			Candidates []sourceCandidate `json:"candidates"`
			Review     sourceReview      `json:"review"`
		} `json:"rows"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&b) != nil || len(b.Rows) == 0 || len(b.Rows) > 10000 {
		writeJSON(w, 400, map[string]string{"error": "请导入包含 rows 数组的 JSON，最多 10000 个素材、8 MB"})
		return
	}
	added := 0
	err := lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		byKey := map[string][]*Item{}
		for _, item := range lib.byID {
			key := bindKey(item)
			byKey[key] = append(byKey[key], item)
		}
		for i, row := range b.Rows {
			candidates := row.Candidates
			if candidates == nil {
				candidates = row.Review.Candidates
			}
			if len(candidates) == 0 {
				continue
			}
			key := row.Key
			if row.ID != "" {
				item := lib.item(row.ID)
				if item == nil {
					return fmt.Errorf("第 %d 行素材不存在", i+1)
				}
				if key != "" && key != bindKey(item) {
					return fmt.Errorf("第 %d 行 ID 与 key 不符", i+1)
				}
				key = bindKey(item)
			}
			if len(byKey[key]) != 1 {
				return fmt.Errorf("第 %d 行无法唯一定位素材，请使用当前清单重新导出", i+1)
			}
			for _, candidate := range candidates {
				c, err := normalizeSource(candidate)
				if err != nil {
					return fmt.Errorf("第 %d 行：%w", i+1, err)
				}
				before := len(rows[key].Candidates)
				if err := addSourceCandidate(rows, key, c); err != nil {
					return err
				}
				added += len(rows[key].Candidates) - before
			}
		}
		return nil
	})
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	lib.note(r, "bind", fmt.Sprintf("导入 %d 个商品来源候选（未绑定）", added))
	writeJSON(w, 200, map[string]any{"ok": true, "added": added})
}
