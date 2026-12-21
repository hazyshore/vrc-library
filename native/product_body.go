package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// 只保存可展示的语义和公开链接。正文中的媒体保持原位，独立于商品头图列表。
type productBody struct {
	Nodes  []productNode `json:"nodes"`
	Images []string      `json:"images,omitempty"`
}

type productNode struct {
	Kind     string        `json:"kind"`
	Text     string        `json:"text,omitempty"`
	Link     string        `json:"link,omitempty"`
	Image    int           `json:"image,omitempty"`
	Size     int           `json:"size,omitempty"`
	Align    string        `json:"align,omitempty"`
	Children []productNode `json:"children,omitempty"`
}

// 旧缓存和离线清单也可能保留了原站拆开的链接。
func (b *productBody) UnmarshalJSON(data []byte) error {
	type body productBody
	if err := json.Unmarshal(data, (*body)(b)); err != nil {
		return err
	}
	b.Nodes = joinProductLinks(b.Nodes)
	return nil
}

// 部分商店编辑器把网址的最后一个字符留在链接外。只合并与实际地址
// 完全匹配的显示文本（允许省略协议），不猜测自定义标签或修改跳转地址。
func productLinkEnd(href, label, after string) string {
	if label == "" || after == "" {
		return ""
	}
	if !strings.HasPrefix(href, label) {
		_, href, _ = strings.Cut(href, "://")
	}
	end, ok := strings.CutPrefix(href, label)
	if !ok || utf8.RuneCountInString(end) != 1 || !strings.HasPrefix(after, end) {
		return ""
	}
	// 不从相邻单词中截取首字母。
	if r, _ := utf8.DecodeRuneInString(after[len(end):]); unicode.IsLetter(r) || unicode.IsDigit(r) {
		return ""
	}
	return end
}

func productLinkStyle(kind string) bool {
	switch kind {
	case "u", "span", "strong", "b", "em", "i":
		return true
	}
	return false
}

func productInlineText(n *productNode) *string {
	for n.Kind != "text" {
		if !productLinkStyle(n.Kind) || len(n.Children) != 1 {
			return nil
		}
		n = &n.Children[0]
	}
	return &n.Text
}

func joinProductLink(a, next *productNode) (consumed bool) {
	if a.Kind != "a" || len(a.Children) != 1 {
		return false
	}
	if next.Kind == "a" && next.Link == a.Link && len(next.Children) == 1 {
		next = &next.Children[0]
	}
	label, after := productInlineText(&a.Children[0]), productInlineText(next)
	if label == nil || after == nil {
		return false
	}
	end := productLinkEnd(a.Link, *label, *after)
	if end == "" {
		return false
	}
	*label += end
	*after = (*after)[len(end):]
	return *after == ""
}

func joinProductLinks(nodes []productNode) []productNode {
	out := nodes[:0]
	for _, n := range nodes {
		if len(n.Children) > 0 {
			n.Children = joinProductLinks(n.Children)
		}
		if len(out) > 0 && joinProductLink(&out[len(out)-1], &n) {
			continue
		}
		out = append(out, n)
	}
	clear(nodes[len(out):])
	return out
}

func productLink(base *url.URL, raw string) string {
	if raw == "" || len(raw) > 4096 {
		return ""
	}
	u, err := base.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Port() != "" || !validSourceHost(strings.ToLower(u.Hostname())) || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return u.String()
}

var youtubeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func productVideo(raw string) string {
	u, err := safeSourceURL(raw)
	if err != nil {
		return ""
	}
	var id string
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "www.youtube-nocookie.com", "youtube-nocookie.com", "m.youtube.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else {
			id, _ = strings.CutPrefix(u.Path, "/embed/")
		}
	case "youtu.be":
		id = strings.TrimPrefix(u.Path, "/")
	}
	if !youtubeID.MatchString(id) {
		return ""
	}
	return id
}

// 字号和对齐只接受有限的数值与枚举，不复制店铺的 CSS、类名或事件属性。
func productStyle(n *html.Node, out *productNode) {
	for _, rule := range strings.Split(attr(n, "style"), ";") {
		key, value, ok := strings.Cut(rule, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(strings.ToLower(value))
		switch strings.TrimSpace(strings.ToLower(key)) {
		case "text-align":
			switch value {
			case "left", "center", "right", "justify":
				out.Align = value
			}
		case "font-size":
			for _, unit := range []string{"px", "pt", "rem", "em", "%"} {
				num, match := strings.CutSuffix(value, unit)
				if !match {
					continue
				}
				size, err := strconv.ParseFloat(num, 64)
				if err != nil || !(size > 0 && size < 1000) {
					break
				}
				switch unit {
				case "pt":
					size *= 4.0 / 3
				case "em", "rem":
					size *= 16
				case "%":
					size *= 0.16
				}
				out.Size = max(11, min(40, int(size+0.5)))
				break
			}
		}
	}
}

func parseProductBody(root *html.Node, base *url.URL) *productBody {
	body := new(productBody)
	remaining := 4096
	budget := 128 << 10
	var collect func(*html.Node, int) []productNode
	collect = func(parent *html.Node, depth int) []productNode {
		var nodes []productNode
		if depth > 40 {
			return nil
		}
		for n := range parent.ChildNodes() {
			if remaining <= 0 || budget <= 0 {
				break
			}
			remaining--
			if n.Type == html.TextNode {
				if len(n.Data) > budget {
					budget = 0
					break
				}
				budget -= len(n.Data)
				nodes = append(nodes, productNode{Kind: "text", Text: n.Data})
				continue
			}
			if n.Type != html.ElementNode || n.Namespace != "" {
				continue
			}
			el := productNode{Kind: n.Data}
			switch n.Data {
			case "script", "style", "template", "noscript", "object", "embed", "form", "button", "textarea", "head", "audio", "video":
				continue
			case "iframe":
				el.Kind = "youtube"
				el.Link = productVideo(attr(n, "src"))
				if el.Link == "" {
					continue
				}
				el.Text = sourceGPTClip(attr(n, "title"), 150)
			case "img":
				raw := productImage(productURL(base, firstNonEmpty(attr(n, "src"), attr(n, "data-src"))))
				if raw == "" || len(body.Images) >= 80 {
					continue
				}
				idx := slices.Index(body.Images, raw)
				if idx < 0 {
					idx = len(body.Images)
					body.Images = append(body.Images, raw)
					budget -= len(raw)
				}
				el.Image = idx
				el.Text = sourceGPTClip(attr(n, "alt"), 200)
			case "a":
				el.Link = productLink(base, attr(n, "href"))
				if el.Link == "" {
					el.Kind = "span"
				}
			case "div":
				if id := productVideo(attr(n, "data-url")); id != "" {
					el.Kind = "youtube"
					el.Link = id
					el.Text = sourceGPTClip(attr(n, "data-title"), 150)
				}
			case "h1", "h2", "h3", "h4", "h5", "h6", "p", "blockquote", "strong", "b", "em", "i", "u", "s", "del", "sup", "sub", "small", "mark", "br", "hr", "code", "pre", "ol", "ul", "li", "figure", "figcaption", "span", "table", "thead", "tbody", "tr", "td", "th":
				if n.Data == "p" && hasStoreClass(n, "figcaption") {
					el.Kind = "figcaption"
				}
			default:
				nodes = append(nodes, collect(n, depth+1)...)
				continue
			}
			budget -= len(el.Link) + len(el.Text)
			switch el.Kind {
			case "img", "br", "hr", "youtube":
			default:
				productStyle(n, &el)
				el.Children = collect(n, depth+1)
				if len(el.Children) == 0 {
					continue
				}
			}
			nodes = append(nodes, el)
		}
		return nodes
	}
	body.Nodes = joinProductLinks(collect(root, 0))
	if len(body.Nodes) == 0 || budget < 0 || remaining <= 0 {
		return nil
	}
	return body
}

func (d *productDetails) setBody(base *url.URL, root *html.Node) {
	d.Desc = firstNonEmpty(productText(root), d.Desc)
	d.Body = parseProductBody(root, base)
}

func (d *productDetails) readDescription(base *url.URL, markup string) {
	if markup == "" || len(markup) > 256<<10 {
		return
	}
	doc, err := html.Parse(strings.NewReader(markup))
	if err == nil {
		d.setBody(base, doc)
	}
}
