package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

// 焦糖可可（Loliice）的 BOOTH Daily 只提供公开索引。下载时仍由 free-download 向 BOOTH 读取免费档位。
const dailyBase = "https://loliice.github.io/booth-daily/"

var dailyClient = &http.Client{
	Transport:     boothNet,
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type dailyIssue struct {
	Date   string         `json:"date"`
	Dates  []string       `json:"dates,omitempty"`
	Counts map[string]int `json:"counts"`
	groups map[string][]freeCard
	at     time.Time
}

var dailyCache = struct {
	sync.Mutex
	issues map[string]*dailyIssue
}{issues: make(map[string]*dailyIssue)}

func dailyDocument(ctx context.Context, path string) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dailyBase+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := dailyClient.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 BOOTH Daily，请稍后重试")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("BOOTH Daily 返回 %d，请稍后重试", res.StatusCode)
	}
	const limit = 8 << 20
	reader := &io.LimitedReader{R: res.Body, N: limit + 1}
	doc, err := html.Parse(reader)
	if err != nil || reader.N == 0 {
		return nil, errors.New("每日鸡蛋页面读取失败")
	}
	return doc, nil
}

func dailyDates(doc *html.Node) []string {
	var dates []string
	seen := map[string]bool{}
	for n := range doc.Descendants() {
		if n.Data != "a" {
			continue
		}
		date, ok := strings.CutSuffix(attr(n, "href"), ".html")
		if !ok || seen[date] {
			continue
		}
		if _, err := time.Parse(time.DateOnly, date); err == nil {
			seen[date] = true
			dates = append(dates, date)
		}
	}
	return dates
}

func parseDailyCard(a *html.Node) freeCard {
	link := attr(a, "href")
	id := parseBoothRef(catalogURL(link))
	if id == "" {
		return freeCard{}
	}
	u, _ := url.Parse(link)
	c := freeCard{ID: id, Shop: strings.TrimSuffix(u.Hostname(), ".booth.pm")}
	paid := hasStoreClass(a, "paid")
	for n := range a.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch {
		case n.Data == "img" && hasStoreClass(n, "hero-img"):
			for _, key := range []string{"data-fb", "data-src", "src"} {
				if c.Thumb = catalogImage(attr(n, key)); c.Thumb != "" {
					break
				}
			}
		case hasStoreClass(n, "name"):
			c.Name, c.ZH = nodeText(n), strings.TrimSpace(attr(n, "data-zh"))
		case hasStoreClass(n, "warn"):
			c.Note = strings.TrimPrefix(nodeText(n), "部分免费 · ")
		case paid && hasStoreClass(n, "jpy"):
			c.Price = nodeText(n)
		}
	}
	if paid && c.Price == "" {
		c.Price = "付费"
	}
	return c
}

func parseDailyIssue(doc *html.Node) (*dailyIssue, error) {
	issue := &dailyIssue{groups: make(map[string][]freeCard), Counts: map[string]int{"free": 0, "partial": 0, "hot": 0}}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if hasStoreClass(n, "cur") {
			date := nodeText(n)
			if _, err := time.Parse(time.DateOnly, date); err == nil {
				issue.Date = date
			}
		}
		group := attr(n, "id")
		if _, ok := issue.Counts[group]; !ok || n.Data != "section" {
			continue
		}
		seen := map[string]bool{}
		for a := range n.Descendants() {
			if a.Data != "a" || !hasStoreClass(a, "card") {
				continue
			}
			card := parseDailyCard(a)
			if card.ID == "" || seen[card.ID] {
				continue
			}
			seen[card.ID] = true
			issue.groups[group] = append(issue.groups[group], card)
		}
		issue.Counts[group] = len(issue.groups[group])
	}
	if issue.Date == "" || len(issue.groups) == 0 {
		return nil, errors.New("未找到日报商品，请查看 BOOTH Daily 原站")
	}
	return issue, nil
}

func loadDailyIssue(ctx context.Context, date string) (*dailyIssue, error) {
	path := ""
	if date != "" {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			return nil, errors.New("无效的日报日期")
		}
		path = date + ".html"
	}
	dailyCache.Lock()
	cached := dailyCache.issues[date]
	dailyCache.Unlock()
	if cached != nil && time.Since(cached.at) < 30*time.Minute {
		return cached, nil
	}
	doc, err := dailyDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	issue, err := parseDailyIssue(doc)
	if err != nil {
		return nil, err
	}
	if date == "" {
		// 归档页不可用时，首页导航仍有最近几期。
		archiveCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		if archive, err := dailyDocument(archiveCtx, "archive.html"); err == nil {
			issue.Dates = dailyDates(archive)
		}
		if len(issue.Dates) == 0 {
			issue.Dates = dailyDates(doc)
		}
	} else if issue.Date != date {
		return nil, errors.New("日报日期不匹配，请重新选择")
	}
	issue.at = time.Now()
	dailyCache.Lock()
	if len(dailyCache.issues) >= 16 {
		clear(dailyCache.issues)
	}
	dailyCache.issues[date] = issue
	dailyCache.Unlock()
	return issue, nil
}

func (lib *library) browseDaily(ctx context.Context, user string, vis *visibility, date, group string, page int) (freePage, *dailyIssue, error) {
	if group != "free" && group != "partial" && group != "hot" {
		return freePage{}, nil, errors.New("未知日报栏目")
	}
	issue, err := loadDailyIssue(ctx, date)
	if err != nil {
		return freePage{}, nil, err
	}
	cards := issue.groups[group]
	const size = 60
	pages := max(1, (len(cards)+size-1)/size)
	start := (min(max(1, page), pages) - 1) * size
	out := freePage{Cards: cards[start:min(start+size, len(cards))], Total: len(cards), Pages: pages, At: issue.at}
	return lib.markFreePage(user, vis, out), issue, nil
}
