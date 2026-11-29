package main

// BOOTH 愿望单（スキ！リスト）：用这个账号在「BOOTH 已购」里填的登录读 accounts.booth.pm/wish_list_name_items.json
// （BOOTH 自己的「スキ！」页面用的接口，每页 {items: [{id, name, price: "¥ 3,000~", shop: {name}, thumbnail_image_urls}],
// pagination: {next_page, total_count}}）。每次读完和上次比价格，便宜了就记下降价前的价格和发现的时间。
// 按素材库账号分开存在 booth-wish/，Cookie 不回传页面。读取只在打开商店时做：超过 12 小时没读过就在后台读一次，
// 「重新读取」时立刻读。
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	wishMaxPages   = 100
	wishStale      = 12 * time.Hour
	wishRetryAfter = 30 * time.Minute // 读失败后多久再自动试
	wishDropDays   = 14               // 降价标记保留几天
)

type wishItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Shop   string `json:"shop,omitempty"`
	Thumb  string `json:"thumb,omitempty"`
	Price  string `json:"price,omitempty"` // BOOTH 上写的（「¥ 3,000~」）
	Yen    int    `json:"yen"`             // 读出来的最低价，-1 = 读不出
	From   int    `json:"from,omitempty"`  // 降价前的价格
	DropAt int64  `json:"dropAt,omitempty"`
}

type wishSaved struct {
	Synced int64      `json:"synced"`
	Items  []wishItem `json:"items"`
}

type wishUserState struct {
	loaded  bool
	saved   wishSaved
	running bool
	tried   time.Time
	err     string
}

var wishState = struct {
	sync.Mutex
	users map[string]*wishUserState
}{users: map[string]*wishUserState{}}

// wishOf：调用方持有 wishState 锁。
func (lib *library) wishOf(user string) *wishUserState {
	st := wishState.users[user]
	if st == nil {
		st = &wishUserState{}
		wishState.users[user] = st
	}
	if !st.loaded {
		st.loaded = true
		if data, err := os.ReadFile(lib.wishPath(user)); err == nil {
			json.Unmarshal(data, &st.saved)
		}
	}
	return st
}

func (lib *library) wishPath(user string) string {
	sum := sha256.Sum256([]byte(user))
	return filepath.Join(lib.dataPath("booth-wish"), hex.EncodeToString(sum[:8])+".json")
}

var wishYen = regexp.MustCompile(`[\d,]+`)

// parseWishYen：「¥ 3,000~」→ 3000，「¥ 0」→ 0，读不出 → -1
func parseWishYen(price string) int {
	m := wishYen.FindString(price)
	if m == "" {
		return -1
	}
	n, err := strconv.Atoi(strings.ReplaceAll(m, ",", ""))
	if err != nil {
		return -1
	}
	return n
}

// wishDropped：现在还算降价（比降价前便宜，且在 wishDropDays 天内发现）
func (it wishItem) dropped(now time.Time) bool {
	return it.DropAt > 0 && it.Yen >= 0 && it.Yen < it.From && now.Sub(time.Unix(it.DropAt, 0)) < wishDropDays*24*time.Hour
}

// mergeWish：新读到的清单（BOOTH 上的顺序）和上次的比价格
func mergeWish(old, fresh []wishItem, now time.Time) []wishItem {
	before := map[string]wishItem{}
	for _, it := range old {
		before[it.ID] = it
	}
	for i := range fresh {
		it := &fresh[i]
		prev, ok := before[it.ID]
		switch {
		case !ok:
		case prev.Yen >= 0 && it.Yen >= 0 && it.Yen < prev.Yen:
			it.From, it.DropAt = prev.Yen, now.Unix()
			if prev.dropped(now) && prev.From > it.From { // 连着降：从最早那个价格算起
				it.From = prev.From
			}
		case prev.dropped(now) && it.Yen >= 0 && it.Yen < prev.From:
			it.From, it.DropAt = prev.From, prev.DropAt
		}
	}
	return fresh
}

type wishPage struct {
	Items []struct {
		ID    json.Number `json:"id"`
		Name  string      `json:"name"`
		Price string      `json:"price"`
		Shop  struct {
			Name string `json:"name"`
		} `json:"shop"`
		Thumbs []string `json:"thumbnail_image_urls"`
	} `json:"items"`
	Pagination *struct {
		NextPage *int `json:"next_page"`
	} `json:"pagination"`
}

var errWishFormat = errors.New("BOOTH 愿望单的格式无法识别")

// fetchWish：一页页读完整个愿望单
func (lib *library) fetchWish(ctx context.Context, user string) ([]wishItem, error) {
	items := []wishItem{}
	seen := map[string]bool{}
	for page := 1; page <= wishMaxPages; page++ {
		body, err := lib.boothAccountGet(ctx, user, ownedAccountsBase+"/wish_list_name_items.json?page="+strconv.Itoa(page))
		if errors.Is(err, errOwnedNoPage) && page > 1 {
			break
		}
		if err != nil {
			return nil, err
		}
		var p wishPage
		if json.Unmarshal(body, &p) != nil || p.Pagination == nil {
			return nil, errWishFormat
		}
		for _, x := range p.Items {
			id := x.ID.String()
			if !catalogDigits.MatchString(id) || len(id) > 12 || seen[id] {
				continue
			}
			seen[id] = true
			it := wishItem{ID: id, Name: sourceGPTClip(strings.TrimSpace(x.Name), 500), Shop: sourceGPTClip(strings.TrimSpace(x.Shop.Name), 150), Price: sourceGPTClip(strings.TrimSpace(x.Price), 80)}
			it.Yen = parseWishYen(it.Price)
			if len(x.Thumbs) > 0 {
				it.Thumb = catalogImage(x.Thumbs[0])
			}
			items = append(items, it)
		}
		if p.Pagination.NextPage == nil || *p.Pagination.NextPage <= page || len(items) >= 5000 {
			break
		}
	}
	return items, nil
}

// syncWish：读一次并存下。同一个账号同时只读一次。
func (lib *library) syncWish(ctx context.Context, user string) error {
	wishState.Lock()
	st := lib.wishOf(user)
	if st.running {
		wishState.Unlock()
		return nil
	}
	st.running, st.tried = true, time.Now()
	wishState.Unlock()
	items, err := lib.fetchWish(ctx, user)
	wishState.Lock()
	defer wishState.Unlock()
	st.running = false
	if err != nil {
		st.err = err.Error()
		if errors.Is(err, errBoothLoggedOut) {
			st.err = "BOOTH 登录已失效，请到「BOOTH 已购」重新填写"
		}
		return err
	}
	now := time.Now()
	st.err = ""
	st.saved = wishSaved{Synced: now.Unix(), Items: mergeWish(st.saved.Items, items, now)}
	data, _ := json.Marshal(st.saved)
	os.MkdirAll(filepath.Dir(lib.wishPath(user)), 0o755)
	return writeBytesAtomic(lib.wishPath(user), data)
}

// wishRefreshIfStale：打开商店时调用，超过 12 小时没读过就在后台读一次（失败后半小时内不再自动试）
func (lib *library) wishRefreshIfStale(user string) {
	if lib.boothAccount(user).Cookie == "" {
		return
	}
	wishState.Lock()
	st := lib.wishOf(user)
	stale := !st.running && time.Since(time.Unix(st.saved.Synced, 0)) > wishStale && time.Since(st.tried) > wishRetryAfter
	wishState.Unlock()
	if stale {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			lib.syncWish(ctx, user)
		}()
	}
}

// wishDrops：现在有几件降价（商店左边和「愿望单」按钮上显示）
func (lib *library) wishDrops(user string) int {
	wishState.Lock()
	defer wishState.Unlock()
	n, now := 0, time.Now()
	for _, it := range lib.wishOf(user).saved.Items {
		if it.dropped(now) {
			n++
		}
	}
	return n
}

// catalogWish：愿望单当成商品列表给商店（降价的在前，其余按 BOOTH 上的顺序），每页 60 件。
// refresh 时先读一次；从没读过时也先读。
func (lib *library) catalogWish(ctx context.Context, user string, page int, refresh bool) (catalogResult, error) {
	out := catalogResult{Status: "ok", URL: ownedAccountsBase + "/wish_lists", Page: page, Cards: []catalogCard{}}
	if lib.boothAccount(user).Cookie == "" {
		out.Status, out.Notice = "need_login", "在「BOOTH 已购」里填好 BOOTH 登录后，这里会显示你在 BOOTH 点过「スキ！」的商品，降价会标出来"
		return out, nil
	}
	wishState.Lock()
	never := lib.wishOf(user).saved.Synced == 0
	wishState.Unlock()
	if refresh || never {
		if err := lib.syncWish(ctx, user); errors.Is(err, errBoothLoggedOut) {
			out.Status, out.Notice = "need_login", "BOOTH 登录已失效，请到「BOOTH 已购」重新填写登录 Cookie"
			return out, nil
		} else if err != nil && never {
			return out, err
		}
	} else {
		lib.wishRefreshIfStale(user)
	}
	wishState.Lock()
	st := lib.wishOf(user)
	items := append([]wishItem(nil), st.saved.Items...)
	synced, failed := st.saved.Synced, st.err
	wishState.Unlock()
	now := time.Now()
	sort.SliceStable(items, func(i, j int) bool {
		di, dj := items[i].dropped(now), items[j].dropped(now)
		if di != dj {
			return di
		}
		return di && items[i].DropAt > items[j].DropAt
	})
	total := len(items)
	out.Total = &total
	from := (page - 1) * 60
	for i := from; i < len(items) && i < from+60; i++ {
		it := items[i]
		c := catalogCard{ID: it.ID, Name: it.Name, URL: "https://booth.pm/ja/items/" + it.ID, Thumb: it.Thumb, Shop: it.Shop, Price: it.Price}
		if it.dropped(now) {
			c.Drop = &catalogDrop{From: it.From, To: it.Yen, At: it.DropAt}
		}
		out.Cards = append(out.Cards, c)
	}
	out.More = from+60 < len(items)
	out.Wish = &catalogWishInfo{Synced: synced, Drops: 0, Error: failed}
	for _, it := range items {
		if it.dropped(now) {
			out.Wish.Drops++
		}
	}
	if total == 0 {
		out.Notice = "愿望单是空的：在 BOOTH 商品页点「スキ！」就会出现在这里"
	}
	return out, nil
}
