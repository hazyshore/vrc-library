package main

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// These are BOOTH's public search parameters, not local filtering of one page.
// Keep this allowlist separate from other stores and never accept a fetch URL.
func catalogBoothURL(query string, page int, in url.Values) (string, error) {
	category := in.Get("category")
	if category != "" && category != "3Dモデル" && !containsString(freeCategories, category) {
		return "", errors.New("不支持的 BOOTH 分类")
	}
	// tag 可以有好几个（左边各组标签加上自己填的），BOOTH 上是「同时带这些标签」
	tags := []string{}
	for _, raw := range in["tag"] {
		tag := strings.TrimSpace(raw)
		if !utf8.ValidString(tag) || utf8.RuneCountInString(tag) > 80 {
			return "", errors.New("标签最多 80 字")
		}
		if tag == "" || containsString(tags, tag) || tag == "VRChat" && in.Get("vrchat") == "1" {
			continue
		}
		tags = append(tags, tag)
	}
	if len(tags) > 6 {
		return "", errors.New("标签最多选 6 个")
	}
	v := url.Values{}
	sort := in.Get("sort")
	if sort != "" && sort != "popularity" && sort != "new" && sort != "wish_lists" && sort != "price_asc" && sort != "price_desc" {
		return "", errors.New("不支持的 BOOTH 排序")
	}
	if sort != "" && sort != "popularity" {
		v.Set("sort", sort)
	}
	for _, key := range []string{"adult", "in_stock", "vrchat", "type"} {
		allowed := map[string]string{"adult": "include", "in_stock": "true", "vrchat": "1", "type": "digital"}[key]
		if value := in.Get(key); value != "" {
			if value != allowed {
				return "", errors.New("BOOTH 筛选参数无效")
			}
			if key == "vrchat" {
				v.Add("tags[]", "VRChat")
			} else {
				v.Set(key, value)
			}
		}
	}
	for _, tag := range tags {
		v.Add("tags[]", tag)
	}
	prices := map[string]int{}
	for _, key := range []string{"min_price", "max_price"} {
		if raw := in.Get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > 10000000 || !catalogDigits.MatchString(raw) {
				return "", errors.New("价格必须是 0 至 10000000 的整数（日元）")
			}
			prices[key] = n
			v.Set(key, strconv.Itoa(n))
		}
	}
	if min, ok := prices["min_price"]; ok {
		if max, exists := prices["max_price"]; exists && min > max {
			return "", errors.New("最低价格不能高于最高价格")
		}
	}
	base := "https://booth.pm/ja/items"
	if category != "" {
		base = "https://booth.pm/ja/browse/" + url.PathEscape(category)
		if query != "" {
			v.Set("q", query)
		}
	} else if query != "" {
		// /items?q= redirects and may discard pagination. Use the canonical path.
		base = "https://booth.pm/ja/search/" + url.PathEscape(query)
	}
	v.Set("page", strconv.Itoa(page))
	return base + "?" + v.Encode(), nil
}

var catalogNext = regexp.MustCompile(`(?i)rel\s*=\s*["']next["']`)

// Only use the result counter, never the SEO title (which can describe a much
// broader category than the active filters). Unknown counts stay absent.
func catalogBoothCount(page string) *int {
	if m := freeTotal.FindStringSubmatch(page); m != nil {
		n := atoiSafe(strings.ReplaceAll(m[1], ",", ""))
		return &n
	}
	return nil
}
