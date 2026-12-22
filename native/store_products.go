package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const payhipCatalogURL = "https://payhip.com/marketplace/3d"

func storeBrowseURL(platform, query string, page int) string {
	params := url.Values{}
	var raw string
	switch platform {
	case "gumroad":
		raw = "https://gumroad.com/3d/vrchat"
		if query != "" {
			raw = "https://gumroad.com/discover"
			params.Set("query", query)
		}
		if page > 1 {
			params.Set("from", strconv.Itoa((page-1)*45))
		}
	case "itch.io":
		raw = "https://itch.io/game-assets/tag-vrchat"
		if query != "" {
			raw = "https://itch.io/search"
			params.Set("q", query)
		}
		if page > 1 {
			params.Set("page", strconv.Itoa(page))
		}
	case "jinxxy":
		raw = "https://jinxxy.com/market/browse"
	case "payhip":
		raw = payhipCatalogURL
	default:
		return ""
	}
	if len(params) > 0 {
		raw += "?" + params.Encode()
	}
	return raw
}

func storeProductURL(platform, raw string) string {
	p, ref, err := canonicalSource(raw)
	if err != nil || p != platform || storeBrowseURL(p, "", 1) == "" {
		return ""
	}
	u, _ := url.Parse(ref)
	path := strings.Trim(u.Path, "/")
	switch p {
	case "jinxxy":
		if strings.Count(path, "/") != 1 || strings.HasPrefix(path, "market/") {
			return ""
		}
	case "itch.io":
		if strings.Contains(path, "/") {
			return ""
		}
	}
	return ref
}

func productCard(c sourceCandidate) catalogCard {
	card := catalogCard{ID: c.ID, URL: c.URL, Name: firstNonEmpty(c.Name, c.URL), Shop: c.Shop, Thumb: c.Thumb}
	if d := c.Details; d != nil {
		card.Desc, card.Price, card.Tags, card.Images = d.Desc, d.Price, d.Tags, d.Images
		card.Body = d.Body
	}
	return card
}

func catalogProducts(ctx context.Context, platform, query, detail string, page int) catalogResult {
	out := catalogResult{Status: "ok", Page: page, URL: storeBrowseURL(platform, query, page), Cards: []catalogCard{}}
	if detail != "" {
		out.URL = detail
		c, notice, err := resolveProduct(ctx, detail, "")
		if err == nil {
			out.Cards = append(out.Cards, productCard(c))
		}
		if c.Details == nil {
			out.Notice = firstNonEmpty(notice, "暂时无法读取商品资料，可打开原站核对。")
		}
		return out
	}
	body, final, err := fetchStorePage(ctx, out.URL, 5<<20)
	if err == nil {
		parseStoreListing(&out, platform, string(body), final)
	}
	if len(out.Cards) == 0 {
		out.Status = "unavailable"
		out.Notice = "未读到商品，请在原站查看，或直接粘贴商品链接。"
		return out
	}
	if platform == "jinxxy" || platform == "payhip" {
		out.filterListing(query)
	}
	return out
}

func (out *catalogResult) filterListing(query string) {
	out.Status = "ok"
	out.Notice = "仅筛选当前公开目录，可粘贴商品链接查找指定商品。"
	query = strings.ToLower(query)
	matches := make([]catalogCard, 0, len(out.Cards))
	for _, row := range out.Cards {
		if strings.Contains(strings.ToLower(row.Name+" "+row.Shop), query) {
			matches = append(matches, row)
		}
	}
	out.Cards = matches
}

// 仅接收公开目录字段。扩展返回的绑定状态、正文、购买信息等一律不采信。
func payhipCatalogCards(rows []catalogCard) []catalogCard {
	seen := make(map[string]bool)
	var cards []catalogCard
	for _, row := range rows {
		ref := storeProductURL("payhip", row.URL)
		name := strings.TrimSpace(row.Name)
		if ref == "" || seen[ref] || name == "" || blockedProductName(name) {
			continue
		}
		seen[ref] = true
		cards = append(cards, catalogCard{ID: ref, URL: ref, Name: name, Shop: row.Shop, Price: row.Price, Thumb: productImage(row.Thumb)})
		if len(cards) == 60 {
			break
		}
	}
	return cards
}

func parseStoreListing(out *catalogResult, platform, page, raw string) {
	root, err := html.Parse(strings.NewReader(page))
	base, bad := safeSourceURL(raw)
	if err != nil || bad != nil {
		return
	}
	seen := map[string]bool{}
	add := func(c catalogCard) {
		c.URL = storeProductURL(platform, c.URL)
		if c.URL == "" || seen[c.URL] || c.Name == "" || len(out.Cards) >= 60 {
			return
		}
		seen[c.URL] = true
		c.ID = c.URL
		out.Cards = append(out.Cards, c)
	}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if platform == "gumroad" && attr(n, "data-page") != "" {
			var state struct {
				Props struct {
					Results struct {
						Total    int
						Products []struct {
							URL, Name string
							Thumb     string `json:"thumbnail_url"`
							Currency  string `json:"currency_code"`
							Price     *int   `json:"price_cents"`
							Seller    struct{ Name string }
						}
					} `json:"search_results"`
				}
			}
			if json.Unmarshal([]byte(attr(n, "data-page")), &state) != nil {
				continue
			}
			results := state.Props.Results
			for _, p := range results.Products {
				row := catalogCard{Name: p.Name, URL: p.URL, Thumb: p.Thumb, Shop: p.Seller.Name}
				if p.Price != nil && p.Currency != "" {
					row.Price = fmt.Sprintf("%s %.2f", strings.ToUpper(p.Currency), float64(*p.Price)/100)
				}
				add(row)
			}
			out.Total = &results.Total
			out.More = results.Total > (out.Page-1)*45+len(results.Products)
			return
		}
		if platform == "itch.io" {
			if !hasStoreClass(n, "game_cell") {
				continue
			}
			var row catalogCard
			for child := range n.Descendants() {
				switch {
				case child.Data == "img" && row.Thumb == "":
					row.Thumb = productURL(base, firstNonEmpty(attr(child, "data-lazy_src"), attr(child, "src")))
				case hasStoreClass(child, "title") && child.Data == "a":
					row.URL = attr(child, "href")
					row.Name = nodeText(child)
				case hasStoreClass(child, "game_author"):
					row.Shop = nodeText(child)
				case hasStoreClass(child, "price_value"):
					row.Price = nodeText(child)
				}
			}
			add(row)
			continue
		}
		if n.Data != "a" || platform == "gumroad" {
			continue
		}
		link := storeProductURL(platform, productURL(base, attr(n, "href")))
		if link == "" || seen[link] {
			continue
		}
		row := catalogCard{URL: link}
		if platform == "payhip" {
			for child := range n.Descendants() {
				switch {
				case child.Data == "img" && row.Thumb == "":
					row.Thumb = productURL(base, firstNonEmpty(attr(child, "data-src"), attr(child, "src")))
					row.Name = firstNonEmpty(row.Name, attr(child, "alt"))
				case hasStoreClass(child, "product-name") || hasStoreClass(child, "product-title"):
					row.Name = nodeText(child)
				case hasStoreClass(child, "store-name") || hasStoreClass(child, "seller-name"):
					row.Shop = nodeText(child)
				case hasStoreClass(child, "product-price") || hasStoreClass(child, "price"):
					row.Price = nodeText(child)
				}
			}
			row.Name = firstNonEmpty(row.Name, nodeText(n), attr(n, "title"))
			add(row)
			continue
		}
		for child := range n.Descendants() {
			if child.Data != "img" {
				continue
			}
			row.Thumb = productURL(base, firstNonEmpty(attr(child, "data-src"), attr(child, "src")))
			row.Name = firstNonEmpty(attr(child, "alt"), nodeText(n))
			if platform == "jinxxy" {
				row.Shop = strings.Split(strings.TrimPrefix(link, "https://jinxxy.com/"), "/")[0]
			}
			add(row)
			break
		}
	}
	if platform == "itch.io" {
		out.More = len(out.Cards) >= 30
	}
}

func hasStoreClass(n *html.Node, class string) bool {
	for _, v := range strings.Fields(attr(n, "class")) {
		if v == class {
			return true
		}
	}
	return false
}

// 只有固定商店域名的公开目录和商品页可经商店代理。任意来源仍须走公网 IP 校验。
func storeHost(raw string) string {
	u, err := safeSourceURL(raw)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"gumroad.com", "payhip.com", "itch.io", "jinxxy.com"} {
		if host == domain || host == "www."+domain {
			return domain
		}
		if (domain == "gumroad.com" || domain == "itch.io") && strings.Count(host, ".") == 2 && strings.HasSuffix(host, "."+domain) {
			return domain
		}
	}
	return ""
}

var storeHTTP = &http.Client{Timeout: 18 * time.Second, Transport: publicStoreTransport{boothNet}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) >= 4 || storeHost(r.URL.String()) != storeHost(via[0].URL.String()) {
		return errors.New("商品页跳转到了其他站点")
	}
	return nil
}}

func fetchStorePage(ctx context.Context, raw string, limit int64) ([]byte, string, error) {
	if storeHost(raw) == "" {
		return fetchSource(ctx, raw, limit)
	}
	return fetchSourceWith(ctx, storeHTTP, raw, limit)
}
