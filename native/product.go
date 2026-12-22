package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

type productDetails struct {
	Gone        bool         `json:"gone,omitempty"`
	ChangedAt   int64        `json:"changedAt,omitempty"`
	ChangeNote  string       `json:"changeNote,omitempty"`
	Body        *productBody `json:"body,omitempty"`
	BodyVersion int          `json:"bodyVersion,omitempty"`
	Fetched     int64        `json:"fetched,omitempty"`
	ViaBrowser  bool         `json:"viaBrowser,omitempty"`
	Imported    bool         `json:"imported,omitempty"`
	Desc        string       `json:"desc,omitempty"`
	Price       string       `json:"price,omitempty"`
	Images      []string     `json:"images,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	GameID      string       `json:"gameId,omitempty"`
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func productURL(base *url.URL, raw string) string {
	if raw == "" {
		return ""
	}
	u, err := base.Parse(raw)
	if err != nil {
		return ""
	}
	if _, err := safeSourceURL(u.String()); err != nil {
		return ""
	}
	return u.String()
}

func productImage(raw string) string {
	if proxiedImageURL(raw) {
		return raw
	}
	return ""
}

func (p *productDetails) addImage(base *url.URL, raw string) {
	if len(p.Images) >= 12 {
		return
	}
	if img := productURL(base, raw); img != "" && !slices.Contains(p.Images, img) {
		p.Images = append(p.Images, img)
	}
}

func (p *productDetails) addTags(raw string) {
	for _, t := range strings.Split(raw, ",") {
		t = sourceGPTClip(t, 80)
		if t != "" && len(p.Tags) < 30 && !slices.Contains(p.Tags, t) {
			p.Tags = append(p.Tags, t)
		}
	}
}

type schemaProduct struct {
	Type              string          `json:"@type"`
	Graph             []schemaProduct `json:"@graph"`
	Name, Description string
	Keywords          any
	Image             any
	Brand             struct{ Name string }
	Offers            struct {
		Price         json.Number
		PriceCurrency string
		Seller        struct{ Name string }
	}
}

func (c *sourceCandidate) readSchema(base *url.URL, p schemaProduct) {
	if p.Type != "Product" {
		return
	}
	d := c.Details
	c.Name = firstNonEmpty(p.Name, c.Name)
	c.Shop = firstNonEmpty(p.Offers.Seller.Name, p.Brand.Name, c.Shop)
	d.Desc = firstNonEmpty(p.Description, d.Desc)
	if p.Offers.Price != "" {
		d.Price = strings.TrimSpace(p.Offers.PriceCurrency + " " + string(p.Offers.Price))
	}
	for _, value := range []struct {
		raw any
		add func(string)
	}{{p.Keywords, d.addTags}, {p.Image, func(img string) { d.addImage(base, img) }}} {
		switch v := value.raw.(type) {
		case string:
			value.add(v)
		case []any:
			for _, entry := range v {
				if s, ok := entry.(string); ok {
					value.add(s)
				}
			}
		}
	}
}

func parseProduct(page, raw string) sourceCandidate {
	c := parseSourceMeta(page, raw)
	base, err := safeSourceURL(raw)
	if err != nil {
		return c
	}
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return c
	}
	d := &productDetails{Fetched: time.Now().Unix(), BodyVersion: 1}
	c.Details = d
	d.addImage(base, c.Thumb)
	var amount, currency string
	host := storeHost(raw)
	platform, _, _ := canonicalSource(raw)
	var payhipName, payhipShop, payhipPrice string
	var gumroadPage string
	var description *html.Node
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if host == "gumroad.com" {
			if pageData := attr(n, "data-page"); len(pageData) > len(gumroadPage) {
				if n.Data == "script" && n.FirstChild != nil {
					gumroadPage = n.FirstChild.Data
				} else {
					gumroadPage = pageData
				}
			}
		}
		if host == "itch.io" && hasStoreClass(n, "formatted_description") {
			description = n
		}
		if platform == "payhip" {
			switch {
			case hasStoreClass(n, "product-description") || (description == nil && hasStoreClass(n, "product-description-wrapper")):
				description = n
			case payhipName == "" && (hasStoreClass(n, "product-name") || hasStoreClass(n, "product-title") || n.Data == "h1"):
				payhipName = nodeText(n)
			case payhipShop == "" && (hasStoreClass(n, "store-title") || hasStoreClass(n, "store-name") || hasStoreClass(n, "logo-link")):
				payhipShop = nodeText(n)
			case payhipPrice == "" && (hasStoreClass(n, "product-price") || hasStoreClass(n, "product-price-value")):
				payhipPrice = nodeText(n)
			case n.Data == "img":
				for parent := n.Parent; parent != nil; parent = parent.Parent {
					if hasStoreClass(parent, "product-gallery") || hasStoreClass(parent, "product-image") || hasStoreClass(parent, "product-images") || hasStoreClass(parent, "product-image-wrapper") {
						d.addImage(base, firstNonEmpty(attr(n, "data-src"), attr(n, "src")))
						break
					}
				}
			}
		}
		switch n.Data {
		case "meta":
			content := attr(n, "content")
			switch strings.ToLower(firstNonEmpty(attr(n, "property"), attr(n, "name"))) {
			case "og:description", "description":
				if d.Desc == "" {
					d.Desc = content
				}
			case "og:image":
				d.addImage(base, content)
			case "keywords", "product:tag", "article:tag":
				d.addTags(content)
			case "product:price:amount", "og:price:amount":
				amount = content
			case "product:price:currency", "og:price:currency":
				currency = content
			case "author":
				c.Shop = content
			case "itch:path":
				if id, ok := strings.CutPrefix(content, "games/"); ok && catalogDigits.MatchString(id) {
					d.GameID = id
				}
			}
		case "script":
			if attr(n, "type") != "application/ld+json" || n.FirstChild == nil {
				continue
			}
			var schema schemaProduct
			_ = json.Unmarshal([]byte(n.FirstChild.Data), &schema)
			c.readSchema(base, schema)
			for _, p := range schema.Graph {
				c.readSchema(base, p)
			}
		case "a":
			if attr(n, "rel") == "tag" || strings.HasPrefix(attr(n, "href"), "https://itch.io/game-assets/tag-") {
				d.addTags(nodeText(n))
			}
			if strings.Contains(attr(n, "class"), "screenshot") {
				d.addImage(base, attr(n, "href"))
			}
		}
	}
	if gumroadPage != "" {
		c.readGumroad(base, gumroadPage)
	}
	if description != nil {
		d.setBody(base, description)
	}
	if d.Price == "" && amount != "" {
		d.Price = strings.TrimSpace(currency + " " + amount)
	}
	if platform == "payhip" {
		c.Name = firstNonEmpty(payhipName, c.Name)
		if c.Shop == "" || strings.EqualFold(c.Shop, "Payhip") {
			c.Shop = payhipShop
		}
		d.Price = firstNonEmpty(d.Price, payhipPrice)
	}
	if c.Thumb == "" && len(d.Images) > 0 {
		c.Thumb = d.Images[0]
	}
	if strings.EqualFold(c.Shop, "gumroad") || strings.EqualFold(c.Shop, "itch.io") {
		c.Shop = strings.Split(base.Hostname(), ".")[0]
	}
	c.Name = sourceGPTClip(c.Name, 480)
	c.Shop = sourceGPTClip(c.Shop, 150)
	d.Price = sourceGPTClip(d.Price, 80)
	d.Desc = sourceGPTClip(d.Desc, 24000)
	return c
}

// 纯文本按原顺序输出相邻的文字，避免在拆开的网址中间再插入一次目标地址。
func splitProductURL(a *html.Node, target string) bool {
	if a == nil || a.Type != html.ElementNode || a.Data != "a" || attr(a, "href") != target || a.NextSibling == nil {
		return false
	}
	next := a.NextSibling
	if next.Type == html.ElementNode && next.Data == "a" && attr(next, "href") == target {
		if next.FirstChild == nil || next.FirstChild != next.LastChild {
			return false
		}
		next = next.FirstChild
	}
	for next.Type == html.ElementNode && productLinkStyle(next.Data) && next.FirstChild == next.LastChild && next.FirstChild != nil {
		next = next.FirstChild
	}
	return next.Type == html.TextNode && productLinkEnd(target, nodeText(a), next.Data) != ""
}

// 商品正文按段落转成纯文本，保留链接和列表，禁止原站 HTML 进入本地页面。
func productText(root *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(strings.ReplaceAll(n.Data, "\u00a0", " "))
			return
		}
		if n.Type != html.ElementNode && n.Type != html.DocumentNode {
			return
		}
		switch n.Data {
		case "script", "style", "noscript", "svg", "iframe", "template":
			return
		case "br":
			b.WriteByte('\n')
			return
		case "li":
			b.WriteString("\n• ")
		case "h1", "h2", "h3", "h4", "h5", "h6":
			b.WriteString("\n\n【" + nodeText(n) + "】\n")
			return
		}
		for child := range n.ChildNodes() {
			walk(child)
		}
		switch n.Data {
		case "p", "div", "section", "ol", "ul", "blockquote", "hr":
			b.WriteString("\n\n")
		case "a":
			target := strings.TrimSpace(attr(n, "href"))
			if _, err := safeSourceURL(target); err == nil && target != nodeText(n) &&
				!splitProductURL(n, target) && !splitProductURL(n.PrevSibling, target) {
				b.WriteString(" " + target + " ")
			}
		}
	}
	walk(root)
	var lines []string
	for _, line := range strings.Split(b.String(), "\n") {
		text := strings.Join(strings.Fields(line), " ")
		if text != "" || len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, text)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// Gumroad 的 JSON-LD description 常常只有一行摘要。优先使用公开商品数据中的正文及图集。
func (c *sourceCandidate) readGumroad(base *url.URL, raw string) {
	var page struct {
		Props struct {
			Product struct {
				Name        string
				Seller      struct{ Name string }
				Description string          `json:"description_html"`
				Currency    string          `json:"currency_code"`
				Cents       *int64          `json:"price_cents"`
				PWYW        json.RawMessage `json:"pwyw"`
				Covers      []struct{ Type, URL, Thumbnail string }
			}
		}
	}
	if json.Unmarshal([]byte(raw), &page) != nil {
		return
	}
	p := page.Props.Product
	c.Name = firstNonEmpty(p.Name, c.Name)
	c.Shop = firstNonEmpty(p.Seller.Name, c.Shop)
	d := c.Details
	d.readDescription(base, p.Description)
	if p.Cents != nil && *p.Cents >= 0 && len(p.Currency) == 3 {
		currency := strings.ToUpper(p.Currency)
		amount := fmt.Sprintf("%d.%02d", *p.Cents/100, *p.Cents%100)
		switch currency {
		case "JPY", "KRW", "VND", "CLP":
			amount = fmt.Sprint(*p.Cents)
		}
		d.Price = currency + " " + amount
		if string(p.PWYW) == "true" || len(p.PWYW) > 0 && p.PWYW[0] == '{' {
			d.Price += "+"
		}
	}
	for _, cover := range p.Covers {
		if cover.Type == "image" {
			d.addImage(base, cover.URL)
		}
	}
}
