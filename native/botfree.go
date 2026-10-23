package main

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// GET /api/coopanion/v1/freebies：BOOTH 上 VRChat 标签、价格为 0 的商品（复用「浏览免费鸡蛋」的列表和缓存）。
//   - 「今天」按日本时间（BOOTH 的限时免费都按日本时间写）；today 的意思是「今天检查时还免费」（available_checked_on_date），
//     不是今天新上架——列表里没有可靠的上架时间，publishedAt / endsAt 都给 null。
//   - latest 是最新列表，不代表今天；缓存跨了日本时间零点时 today 会重新读，不会拿昨天的结果冒充今天。
//   - 列表价格为 0（BOOTH 算价格时不算免费版本，标价 0 就是没有收费档位）记 free；不导出账号的 BOOTH 登录、已购清单。
//   - BOOTH 连不上时 503，不返回空列表。

var tokyo = time.FixedZone("JST", 9*3600) // 日本没有夏令时；NAS 上不一定有时区数据库

const botFreePerPage = 60 // BOOTH 列表每页 60 个

func (lib *library) botFreebies(w http.ResponseWriter, r *http.Request, c *botCaller) {
	q := r.URL.Query()
	period := q.Get("period")
	if period == "" {
		period = "latest"
	}
	query, category := strings.TrimSpace(q.Get("query")), strings.TrimSpace(q.Get("category"))
	limit := botLimit(q.Get("limit"), 6)
	if period != "today" && period != "latest" || utf8.RuneCountInString(query) > 100 || limit == 0 {
		botErr(w, 400, "bad_request", "参数无效：period=today|latest，query ≤100 字，limit 1～10")
		return
	}
	if category != "" && !containsString(freeCategories, category) {
		botErr(w, 400, "bad_request", "category 只能是 BOOTH 的 3D 分类之一："+strings.Join(freeCategories, "、"))
		return
	}
	cur, ok := decodeCursor(q.Get("cursor"), cursorFinger("freebies", c.tok.ID, period, query, category))
	if !ok {
		botErr(w, 400, "bad_cursor", "游标无效或筛选条件变了，请从第一页重新查")
		return
	}
	page := max(cur.P, 1)
	now := time.Now().In(tokyo)
	since := time.Time{}
	if period == "today" {
		since = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, tokyo)
	}
	var vis *visibility
	if c.acct.Role == roleGuest {
		vis = &visibility{blocked: c.acct.Blocked}
	}
	p, err := lib.browseFreeSince(c.acct.Name, vis, category, query, "new", "", page, since)
	if err != nil {
		var fe *boothFetchError
		if errors.As(err, &fe) {
			botErr(w, 503, "upstream_unavailable", "暂时连不上 BOOTH，请稍后再试")
		} else {
			botErr(w, 503, "upstream_unavailable", "读取 BOOTH 免费商品失败")
		}
		return
	}
	at := p.At
	if at.IsZero() {
		at = time.Now()
	}
	at = at.In(tokyo)
	if period == "today" && at.Before(since) {
		botErr(w, 503, "stale", "还没拿到今天的免费商品列表，请稍后再试")
		return
	}
	items := []map[string]any{}
	i := cur.O
	for ; i < len(p.Cards) && len(items) < limit; i++ {
		card := p.Cards[i]
		status, label := "free", "¥0"
		if card.Price != "" {
			status, label = "unknown", card.Price
		}
		items = append(items, map[string]any{"id": card.ID, "title": card.Name, "shop": card.Shop,
			"productUrl": "https://booth.pm/ja/items/" + card.ID, "freeStatus": status, "priceLabel": label,
			"publishedAt": nil, "endsAt": nil, "inLibrary": card.Have})
	}
	var next any
	switch {
	case i < len(p.Cards):
		next = encodeCursor(botCursor{O: i, P: page, F: cur.F})
	case page < p.Pages && len(p.Cards) > 0:
		next = encodeCursor(botCursor{O: 0, P: page + 1, F: cur.F})
	}
	meaning := "latest"
	if period == "today" {
		meaning = "available_checked_on_date"
	}
	var total any
	if p.Total > 0 {
		total = p.Total
	}
	writeJSON(w, 200, map[string]any{"period": period, "date": at.Format("2006-01-02"), "timezone": "Asia/Tokyo",
		"dateMeaning": meaning, "asOf": botTime(at), "items": items, "total": total, "nextCursor": next})
}
