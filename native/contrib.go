package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 贡献值：上传、整理归类、绑定商品来源、修正问题都能得分，所有账号（含管理员）都计分、上排行。
// 分数可以换「今天额外的下载额度」（只对有每日限量的账号有用，当天 0 点前有效）。
//   - 每次得分记一条，存在应用数据目录的 contrib.json；
//   - 同一个素材的同一类贡献只给一次分（整理是 7 天内只算一次，搬来搬去不会刷分）；
//   - 撤销移动 / 统一文件名 / 合并补全时，那一批得的分作废（扣回）。

// 每类操作的默认分数（每个素材）；管理员可以在「设置 → 贡献」里改（contribFile.Points），0 = 不计分
const (
	contribUpload      = 5  // 上传一个新压缩包 / 素材文件
	contribOrganize    = 1  // 移动一个素材到分类里（7 天内同一个素材只算一次）
	contribBind        = 3  // 绑定 Booth 号、确认其他平台来源
	contribNoSource    = 1  // 标为无公开来源（自制 / 未公开发售 / 商店已下架 / 来源未知）
	contribFix         = 1  // 统一文件名
	contribMerge       = 3  // 合并补全
	contribDefaultRate = 10 // 默认每 1 GB 额外下载额度要多少分
	organizeCooldown   = 7 * 24 * time.Hour
	contribSaveWait    = 2 * time.Second
)

// 显示用的分类（排行榜按这几类分开统计）
var contribKindLabel = map[string]string{"upload": "上传", "organize": "整理", "bind": "来源", "fix": "修正", "redeem": "兑换额度", "adjust": "管理员调整", "upkeep": "每日扣分", "welcome": "新成员赠送", "gift_out": "赠送积分", "gift_in": "收到积分", "shop_buy": "商店兑换", "shop_refund": "商店退款"}

type contribEntry struct {
	Time    int64    `json:"time"`
	User    string   `json:"user"`
	Kind    string   `json:"kind"` // upload organize bind fix redeem adjust
	Points  int      `json:"points"`
	Text    string   `json:"text"`
	Refs    []string `json:"refs,omitempty"` // 关联的移动批次（撤销时作废）
	Keys    []string `json:"keys,omitempty"` // 得分的素材标识（防重复得分）
	Revoked bool     `json:"revoked,omitempty"`
	GiftID  string   `json:"giftId,omitempty"`
	Peer    string   `json:"peer,omitempty"`
}

type contribFile struct {
	Shop    shopData       `json:"shop,omitempty"`
	Rate    int            `json:"rate,omitempty"`   // 每 1 GB 额外额度要多少分；0 = 默认
	Points  map[string]int `json:"points,omitempty"` // 管理员改过的得分：规则 → 分数（没改过的用默认）
	Entries []contribEntry `json:"entries"`
	Upkeep  *upkeepConfig  `json:"upkeep,omitempty"` // 账号维持：每日扣分、新成员赠送、未登录删除（upkeep.go）
}

// 得分规则（顺序就是页面上的顺序）：id、类别、默认分数、说明
type contribRule struct {
	ID, Kind string
	Default  int
	Text     string
}

var contribRules = []contribRule{
	{"upload", "upload", contribUpload, "上传一个新的压缩包 / 素材文件（同一个文件只算一次）"},
	{"organize", "organize", contribOrganize, "把一个素材移到分类里，含按建议整理（7 天内同一个素材只算一次；撤销移动会扣回）"},
	{"bind", "bind", contribBind, "给素材绑定 Booth 号、确认其他平台的商品来源（每个素材只算一次）"},
	{"nosource", "bind", contribNoSource, "把素材标为无公开来源（自制 / 未公开发售 / 商店已下架 / 来源未知）"},
	{"merge", "fix", contribMerge, "合并补全一组素材（撤销会扣回）"},
	{"fix", "fix", contribFix, "统一一个素材的文件名（撤销会扣回）"},
}

// pts：某条规则现在的分数（管理员改过就用改过的）。s 为 nil（测试里）时用默认。
func (s *contribStore) pts(id string) int {
	def := 0
	for _, r := range contribRules {
		if r.ID == id {
			def = r.Default
		}
	}
	if s == nil {
		return def
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.data.Points[id]; ok {
		return v
	}
	return def
}

type contribStore struct {
	mu        sync.Mutex
	path      string
	data      contribFile
	earned    map[string]time.Time // 用户 + 素材标识 → 得分时间（防重复得分）
	saveTimer *time.Timer
}

func loadContrib(path string) *contribStore {
	s := &contribStore{path: path}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s.data); err != nil {
			log.Printf("贡献记录读取失败：%v", err)
		}
	}
	s.rebuildLocked()
	return s
}

func contribUserKey(user, key string) string { return strings.ToLower(user) + "\x00" + key }

// rebuildLocked：按有效记录重建「谁的哪个素材已经得过分」。
func (s *contribStore) rebuildLocked() {
	s.earned = map[string]time.Time{}
	for _, e := range s.data.Entries {
		if e.Revoked {
			continue
		}
		for _, k := range e.Keys {
			s.earned[contribUserKey(e.User, k)] = time.Unix(e.Time, 0)
		}
	}
}

func (s *contribStore) saveLater() {
	if s.saveTimer == nil {
		s.saveTimer = time.AfterFunc(contribSaveWait, s.save)
	}
}

func (s *contribStore) save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveTimer = nil
	data, err := json.Marshal(s.data)
	if err == nil {
		err = writeBytesAtomic(s.path, data)
	}
	if err != nil {
		log.Printf("贡献记录保存失败：%v", err)
	}
}

func (s *contribStore) rate() int {
	if s.data.Rate > 0 {
		return s.data.Rate
	}
	return contribDefaultRate
}

// award：给 user 记一笔贡献。keys 是这次涉及的素材标识，已经得过分的跳过（organize 只看 7 天内）；
// keys 为空时按 per 记一次。返回实际得分。
func (s *contribStore) award(user, kind, text string, per int, keys, refs []string) int {
	if s == nil || user == "" || per == 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	kept := []string{}
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		if t, ok := s.earned[contribUserKey(user, k)]; ok && (kind != "organize" || now.Sub(t) < organizeCooldown) {
			continue
		}
		kept = append(kept, k)
	}
	points := per
	if keys != nil {
		points = per * len(kept)
	}
	if points == 0 {
		return 0
	}
	for _, k := range kept {
		s.earned[contribUserKey(user, k)] = now
	}
	s.data.Entries = append(s.data.Entries, contribEntry{Time: now.Unix(), User: user, Kind: kind, Points: points, Text: text, Refs: refs, Keys: kept})
	s.saveLater()
	return points
}

// revoke：撤销了这些移动批次，对应的得分作废。
func (s *contribStore) revoke(refs ...string) {
	if s == nil || len(refs) == 0 {
		return
	}
	want := map[string]bool{}
	for _, r := range refs {
		want[r] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range s.data.Entries {
		e := &s.data.Entries[i]
		if e.Revoked {
			continue
		}
		for _, r := range e.Refs {
			if want[r] {
				e.Revoked, changed = true, true
				break
			}
		}
	}
	if changed {
		s.rebuildLocked()
		s.saveLater()
	}
}

type contribStat struct {
	TitleStyle shopTitleStyle `json:"titleStyle,omitempty"`
	Title      string         `json:"title,omitempty"`
	User       string         `json:"user"`
	Balance    int            `json:"balance"` // 可用：得分 − 兑换
	Earned     int            `json:"earned"`  // 累计得分（含管理员调整，不扣兑换）
	Month      int            `json:"month"`   // 本月得分
	Today      int            `json:"today"`   // 今天得分
	Kinds      map[string]int `json:"kinds"`   // 按类别的累计得分
}

// statsLocked：每个账号的统计。
func (s *contribStore) statsLocked() map[string]*contribStat {
	month, today := time.Now().Format("2006-01"), time.Now().Format("2006-01-02")
	out := map[string]*contribStat{}
	for _, e := range s.data.Entries {
		if e.Revoked {
			continue
		}
		key := strings.ToLower(e.User)
		st := out[key]
		if st == nil {
			st = &contribStat{User: e.User, Kinds: map[string]int{}}
			out[key] = st
		}
		st.Balance += e.Points
		if balanceOnlyKind(e.Kind) { // 兑换、每日扣分、赠送：只动可用分，不算得分
			continue
		}
		st.Earned += e.Points
		st.Kinds[e.Kind] += e.Points
		day := time.Unix(e.Time, 0).Format("2006-01-02")
		if day[:7] == month {
			st.Month += e.Points
		}
		if day == today {
			st.Today += e.Points
		}
	}
	return out
}

type contribDay struct {
	Day    string         `json:"day"` // 2026-10-19
	Points int            `json:"points"`
	Kinds  map[string]int `json:"kinds,omitempty"`
	// K 线：这天开始、结束时的分数，和当天每一笔之后到过的最高、最低（不算这天开始时；没有记录的日子等于开盘）
	Open  int `json:"open"`
	High  int `json:"high"`
	Low   int `json:"low"`
	Close int `json:"close"`
	Prev  int `json:"prev"` // 前一天的增减（Close−Open），K 线按每天的增减画时当开盘
}

// dailyLocked：最近 days 天（30 或 90）每天得的分（不算兑换、撤销的），user 为空时是所有账号合计。没得分的日子也列出来（0）。
// balance 时 K 线按可用积分算，兑换、每日扣分、赠送也算进去（Kinds 里有，Points 里没有）；否则按累计得分算。
func (s *contribStore) dailyLocked(user string, days int, balance bool) []contribDay {
	if days != 90 {
		days = 30
	}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1))
	entries := make([]contribEntry, 0, len(s.data.Entries))
	for _, e := range s.data.Entries {
		if e.Revoked || !balance && balanceOnlyKind(e.Kind) || user != "" && !strings.EqualFold(e.User, user) {
			continue
		}
		// 内部赠送对所有账号的合计余额净影响为零，不把两条记账之间的瞬间当成低点。
		if user == "" && (e.Kind == "gift_out" || e.Kind == "gift_in") {
			continue
		}
		entries = append(entries, e)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Time < entries[j].Time })
	run, next, prev := 0, 0, 0
	for ; next < len(entries) && entries[next].Time < start.Unix(); next++ {
		run += entries[next].Points
		if entries[next].Time >= start.AddDate(0, 0, -1).Unix() {
			prev += entries[next].Points
		}
	}
	out := make([]contribDay, days)
	for i := range out {
		d := &out[i]
		d.Day = start.AddDate(0, 0, i).Format("2006-01-02")
		d.Open, d.High, d.Low, d.Prev = run, run, run, prev
		for end := start.AddDate(0, 0, i+1).Unix(); next < len(entries) && entries[next].Time < end; next++ {
			e := entries[next]
			run += e.Points
			if d.Kinds == nil { // 这天的第一笔
				d.High, d.Low = run, run
			}
			d.High, d.Low = max(d.High, run), min(d.Low, run)
			if !balanceOnlyKind(e.Kind) {
				d.Points += e.Points
			}
			if d.Kinds == nil {
				d.Kinds = map[string]int{}
			}
			d.Kinds[e.Kind] += e.Points
		}
		d.Close = run
		prev = d.Close - d.Open
	}
	return out
}

func (s *contribStore) balance(user string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.statsLocked()[strings.ToLower(user)]; st != nil {
		return st.Balance
	}
	return 0
}

// contrib：给当前账号记一笔贡献（没登录时——只在测试里——不记）。
// 这次请求得的分会加进响应头 X-VRC-Points，页面在操作的位置飘出「+N」。
func (lib *library) contrib(r *http.Request, kind, text string, per int, keys, refs []string) {
	n := lib.contribs.award(currentUserName(r), kind, text, per, keys, refs)
	if p, ok := r.Context().Value(pointsKey{}).(*atomic.Int64); ok && n > 0 {
		p.Add(int64(n))
	}
}

type pointsKey struct{}

// pointsWriter：在写出响应头之前，把这次请求得的分放进 X-VRC-Points。
type pointsWriter struct {
	http.ResponseWriter
	pts   *atomic.Int64
	wrote bool
}

func (p *pointsWriter) WriteHeader(code int) {
	if !p.wrote {
		p.wrote = true
		if n := p.pts.Load(); n > 0 {
			p.Header().Set("X-VRC-Points", strconv.FormatInt(n, 10))
		}
	}
	p.ResponseWriter.WriteHeader(code)
}

func (p *pointsWriter) Write(b []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	return p.ResponseWriter.Write(b)
}

func (p *pointsWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// withPoints：改动类请求用 pointsWriter 包一层，contrib 记的分能回到响应头里。
func withPoints(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, *http.Request) {
	p := &pointsWriter{ResponseWriter: w, pts: new(atomic.Int64)}
	return p, r.WithContext(context.WithValue(r.Context(), pointsKey{}, p.pts))
}

// batchTitles：移动批次里各素材的标识（整理按「标题」防重复）。
func batchTitles(prefix string, b *moveBatch) []string {
	keys := make([]string, 0, len(b.Items))
	for _, it := range b.Items {
		keys = append(keys, prefix+it.Title)
	}
	return keys
}

// handleContrib：GET /api/contrib?user=&trend=&days= 看排行、趋势和记录；POST {action: redeem | adjust | rate}。
// 排行和趋势所有人（包括访客）都能看，trend 选谁的趋势（空 = 所有账号合计；不传时跟 user 一样）；
// 记录带素材名，成员只看自己的，访客没有。
// 兑换：成员都能用自己的分换今天的额外下载额度（只对有每日限量的账号有意义）；调整分数和兑换比例只有管理员。
func (lib *library) handleContrib(w http.ResponseWriter, r *http.Request) {
	s := lib.contribs
	me := currentUserName(r)
	guest := currentUser(r) != nil && currentUser(r).Role == roleGuest
	if r.Method == http.MethodPost {
		if guest {
			writeJSON(w, 403, map[string]string{"error": "访客只能看贡献排行和趋势"})
			return
		}
		var b struct {
			Action string         `json:"action"`
			GiftID string         `json:"giftId"`
			GB     int            `json:"gb"`
			User   string         `json:"user"`
			Points int            `json:"points"`
			Reason string         `json:"reason"`
			Rate   int            `json:"rate"`
			Rules  map[string]int `json:"rules"` // action=points：规则 → 分数
			// action=upkeep：每天扣几分、新成员送几分、从没登录的账号几天后删除
			Daily   int `json:"daily"`
			Welcome int `json:"welcome"`
			Expire  int `json:"expire"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		var err error
		switch b.Action {
		case "gift":
			err = lib.giftContrib(me, b.User, b.Points, b.GiftID)
			if err == nil {
				lib.restoreIfFunded(strings.TrimSpace(b.User))
			}
		case "redeem":
			err = lib.redeemContrib(me, b.GB)
		case "adjust", "rate", "points", "upkeep":
			if !isAdmin(r) {
				writeJSON(w, 403, map[string]string{"error": "只有管理员可以调整"})
				return
			}
			if b.Action == "upkeep" {
				err = s.setUpkeep(b.Daily, b.Welcome, b.Expire)
				if err == nil {
					lib.note(r, "account", fmt.Sprintf("修改账号维持规则：成员每天扣 %d 分、新成员送 %d 分、从没登录的账号 %d 天后删除", b.Daily, b.Welcome, b.Expire))
				}
			} else if b.Action == "points" {
				err = lib.setContribPoints(b.Rules)
				if err == nil {
					lib.note(r, "account", "修改贡献得分规则")
				}
			} else if b.Action == "rate" {
				if b.Rate < 1 || b.Rate > 10000 {
					err = errors.New("兑换比例需要在 1～10000 分 / GB 之间")
				} else {
					s.mu.Lock()
					s.data.Rate = b.Rate
					s.saveLater()
					s.mu.Unlock()
				}
			} else {
				reason := strings.TrimSpace(b.Reason)
				switch {
				case b.Points == 0 || b.Points > 100000 || b.Points < -100000:
					err = errors.New("调整的分数需要在 ±100000 之内，且不能是 0")
				case lib.accounts != nil && lib.accounts.userByName(b.User) == nil:
					err = errors.New("账号不存在")
				case reason == "":
					err = errors.New("请写一下调整原因")
				default:
					s.award(b.User, "adjust", "管理员 "+me+"："+reason, b.Points, nil, nil)
					lib.note(r, "account", fmt.Sprintf("调整 %s 的贡献值 %+d（%s）", b.User, b.Points, reason))
					lib.restoreIfFunded(b.User) // 因为扣光被停用的，加够了就恢复
				}
			}
		default:
			err = errors.New("未知操作")
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
	}

	// 记录：成员只看自己的；管理员不选账号时看所有人的
	who := r.URL.Query().Get("user")
	if !isAdmin(r) && lib.accounts != nil {
		who = me
	}
	trend := who
	if q := r.URL.Query(); q.Has("trend") {
		trend = q.Get("trend")
	}
	// 访客不会得分，不进排行；已注销的账号也不进排行（得分记录保留，合计趋势不变）
	onBoard := map[string]bool{}
	var names []string
	recipients := []string{}
	if lib.accounts != nil {
		for _, name := range lib.accounts.names() {
			if a := lib.accounts.userByName(name); a == nil || a.Role != roleGuest {
				onBoard[strings.ToLower(name)] = true
				names = append(names, name)
				if a != nil && !guest && !strings.EqualFold(name, me) {
					recipients = append(recipients, name)
				}
			}
		}
	}
	s.mu.Lock()
	stats := s.statsLocked()
	board := []*contribStat{}
	for k, st := range stats {
		if lib.accounts == nil || onBoard[k] {
			board = append(board, st)
		}
	}
	// 还没得过分的账号也列出来（0 分）
	for _, name := range names {
		if stats[strings.ToLower(name)] == nil {
			board = append(board, &contribStat{User: name, Kinds: map[string]int{}})
		}
	}
	sort.SliceStable(board, func(i, j int) bool {
		if board[i].Earned != board[j].Earned {
			return board[i].Earned > board[j].Earned
		}
		return board[i].User < board[j].User
	})
	recent := []contribEntry{}
	for i := len(s.data.Entries) - 1; i >= 0 && len(recent) < 60 && !guest; i-- {
		e := s.data.Entries[i]
		if who != "" && !strings.EqualFold(e.User, who) {
			continue
		}
		e.Keys, e.Refs = nil, nil
		recent = append(recent, e)
	}
	mine := stats[strings.ToLower(me)]
	if mine == nil {
		mine = &contribStat{User: me, Kinds: map[string]int{}}
	}
	rank := 0
	for i, st := range board {
		equipped := s.shopEquippedTitleLocked(st.User, time.Now().Unix())
		st.Title, st.TitleStyle = equipped.Title, equipped.Style
		if strings.EqualFold(st.User, me) {
			rank = i + 1
		}
		if !isAdmin(r) { // 别人的可用积分只给管理员看；复制一份，mine 还要用自己的
			hidden := *st
			hidden.Balance = 0
			board[i] = &hidden
		}
	}
	rate := s.rate()
	rules := []map[string]any{}
	for _, rl := range contribRules {
		p, ok := s.data.Points[rl.ID]
		if !ok {
			p = rl.Default
		}
		rules = append(rules, map[string]any{"id": rl.ID, "kind": rl.Kind, "points": p, "default": rl.Default, "text": rl.Text})
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	// K 线：管理员看谁都按可用积分，成员只有看自己时才是；别人的和合计按累计得分（可用积分不给别人看）
	balance := r.URL.Query().Get("metric") != "earned" && (isAdmin(r) || lib.accounts == nil || !guest && trend != "" && strings.EqualFold(trend, me))
	daily := s.dailyLocked(trend, days, balance)
	s.mu.Unlock()
	kline := "earned"
	if balance {
		kline = "balance"
	}
	out := map[string]any{"me": mine, "rank": rank, "board": board, "recent": recent, "who": who, "trend": trend, "rate": rate, "daily": daily, "kline": kline,
		"labels": contribKindLabel,
		"rules":  rules,
		"upkeep": lib.contribs.upkeepSettings()}
	out["recipients"] = recipients
	if lib.accounts != nil && !guest {
		out["quota"] = lib.accounts.quota(me)
	}
	writeJSON(w, 200, out)
}

// setContribPoints：管理员改得分规则；和默认一样的不单独记（以后默认变了跟着变）。
func (lib *library) setContribPoints(rules map[string]int) error {
	known := map[string]int{}
	for _, r := range contribRules {
		known[r.ID] = r.Default
	}
	for id, v := range rules {
		if _, ok := known[id]; !ok {
			return fmt.Errorf("未知规则：%s", id)
		}
		if v < 0 || v > 1000 {
			return errors.New("每项分数需要在 0～1000 之间（0 = 不计分）")
		}
	}
	s := lib.contribs
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Points == nil {
		s.data.Points = map[string]int{}
	}
	for id, v := range rules {
		if v == known[id] {
			delete(s.data.Points, id)
		} else {
			s.data.Points[id] = v
		}
	}
	s.saveLater()
	return nil
}

// redeemContrib：用 gb × 比例 分换今天额外的 gb 下载额度。
func (lib *library) redeemContrib(user string, gb int) error {
	if lib.accounts == nil || user == "" {
		return errors.New("需要登录")
	}
	if gb < 1 || gb > 100 {
		return errors.New("一次可以换 1～100 GB")
	}
	if !lib.accounts.limitedUser(user) {
		return errors.New("这个账号没有每日下载限量，不需要兑换")
	}
	s := lib.contribs
	s.mu.Lock()
	defer s.mu.Unlock()
	cost := gb * s.rate()
	balance := 0
	if st := s.statsLocked()[strings.ToLower(user)]; st != nil {
		balance = st.Balance
	}
	if balance < cost {
		return fmt.Errorf("需要 %d 分，现在可用 %d 分", cost, balance)
	}
	if err := lib.accounts.addBonus(user, int64(gb)<<30); err != nil {
		return err
	}
	s.data.Entries = append(s.data.Entries, contribEntry{Time: time.Now().Unix(), User: user, Kind: "redeem", Points: -cost, Text: fmt.Sprintf("兑换今天额外 %d GB 下载额度", gb)})
	s.saveLater()
	lib.activity.add(user, "account", fmt.Sprintf("用 %d 分兑换今天额外 %d GB 下载额度", cost, gb))
	return nil
}
