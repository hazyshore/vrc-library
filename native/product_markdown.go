package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 只使用已经解析过的节点，不把原站 HTML 或脚本直接写入文件。
var extraMarkdownBreaks = regexp.MustCompile(`\n([ \t]*\n){2,}`)
var markdownEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "\\\\", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "#", "\\#", "|", "\\|", "~", "\\~", "`", "\\`")

func markdownText(s string) string {
	return markdownEscaper.Replace(s)
}

func markdownLink(label, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || strings.ContainsAny(raw, "\r\n<>") {
		return label
	}
	return "[" + label + "](<" + strings.ReplaceAll(raw, " ", "%20") + ">)"
}

func productMarkdown(c sourceCandidate, files map[string]string) []byte {
	d := c.Details
	var out strings.Builder
	fmt.Fprintf(&out, "# %s\n\n", markdownText(firstNonEmpty(c.Name, c.URL)))
	platform := map[string]string{"gumroad": "Gumroad", "payhip": "Payhip", "jinxxy": "Jinxxy", "itch.io": "itch.io"}[c.Platform]
	fmt.Fprintf(&out, "- 商店　%s\n- 商品页　%s\n", platform, markdownLink("打开原站", c.URL))
	for _, line := range [][2]string{{"作者", c.Shop}, {"价格", d.Price}, {"标签", strings.Join(d.Tags, " · ")}} {
		if line[1] != "" {
			fmt.Fprintf(&out, "- %s　%s\n", line[0], markdownText(line[1]))
		}
	}
	if d.Fetched > 0 {
		fmt.Fprintf(&out, "- 资料时间　%s\n", time.Unix(d.Fetched, 0).Format("2006-01-02 15:04 MST"))
	}
	picture := func(raw, alt string) string {
		label := markdownText(strings.Join(strings.Fields(alt), " "))
		if name := files[raw]; name != "" {
			return "![" + label + "](images/" + name + ")"
		}
		return markdownLink(label+"（未保存，查看原图）", raw)
	}
	out.WriteString("\n## 商品介绍\n\n")
	if d.Body == nil || len(d.Body.Nodes) == 0 {
		out.WriteString(markdownText(d.Desc))
	} else {
		var render func([]productNode) string
		render = func(nodes []productNode) string {
			var b strings.Builder
			for _, n := range nodes {
				if n.Kind == "text" {
					b.WriteString(markdownText(n.Text))
					continue
				}
				if n.Kind == "ol" || n.Kind == "ul" {
					b.WriteString("\n\n")
					number := 1
					for _, li := range n.Children {
						if li.Kind != "li" {
							continue
						}
						prefix := "- "
						if n.Kind == "ol" {
							prefix = fmt.Sprintf("%d. ", number)
							number++
						}
						b.WriteString(prefix + strings.ReplaceAll(strings.TrimSpace(render(li.Children)), "\n", "\n"+strings.Repeat(" ", len(prefix))) + "\n")
					}
					b.WriteString("\n")
					continue
				}
				inner := render(n.Children)
				text := strings.TrimSpace(inner)
				if text == "" && len(n.Children) > 0 && !strings.Contains(inner, "\n") {
					b.WriteString(inner)
					continue
				}
				switch n.Kind {
				case "h1", "h2", "h3", "h4", "h5", "h6":
					inner = "\n\n" + strings.Repeat("#", int(n.Kind[1]-'0')) + " " + text + "\n\n"
				case "p", "div", "figure", "figcaption":
					inner = "\n\n" + text + "\n\n"
				case "br":
					inner = "  \n"
				case "hr":
					inner = "\n\n---\n\n"
				case "strong", "b":
					inner = "**" + text + "**"
				case "em", "i":
					inner = "*" + text + "*"
				case "s", "del":
					inner = "~~" + text + "~~"
				case "u", "mark", "sup", "sub", "small", "code", "pre", "table", "thead", "tbody", "tr", "th", "td":
					inner = "<" + n.Kind + ">" + inner + "</" + n.Kind + ">"
				case "blockquote":
					inner = "\n\n> " + strings.ReplaceAll(text, "\n", "\n> ") + "\n\n"
				case "li":
					inner = "\n- " + strings.ReplaceAll(text, "\n", "\n  ") + "\n"
				case "a":
					inner = markdownLink(text, n.Link)
				case "youtube":
					if youtubeID.MatchString(n.Link) {
						inner = "\n\n" + markdownLink(markdownText(firstNonEmpty(n.Text, "在 YouTube 观看")), "https://www.youtube.com/watch?v="+n.Link) + "\n\n"
					}
				case "img":
					if n.Image >= 0 && n.Image < len(d.Body.Images) {
						inner = picture(d.Body.Images[n.Image], firstNonEmpty(n.Text, "商品介绍图"))
					}
				}
				var styles []string
				if n.Size >= 11 && n.Size <= 40 {
					styles = append(styles, fmt.Sprintf("font-size:%dpx", n.Size))
				}
				switch n.Align {
				case "left", "right", "center", "justify":
					styles = append(styles, "display:block;text-align:"+n.Align)
				}
				if len(styles) > 0 {
					inner = "<span style=\"" + strings.Join(styles, ";") + "\">" + inner + "</span>"
				}
				b.WriteString(inner)
			}
			return b.String()
		}
		out.WriteString(strings.TrimSpace(render(d.Body.Nodes)))
	}
	gallery := d.Images
	if len(gallery) == 0 && c.Thumb != "" {
		gallery = []string{c.Thumb}
	}
	if len(gallery) > 0 {
		out.WriteString("\n\n## 商品图集\n")
		for i, src := range gallery {
			fmt.Fprintf(&out, "\n%s\n", picture(src, fmt.Sprintf("商品图 %d", i+1)))
		}
	}
	return []byte(extraMarkdownBreaks.ReplaceAllString(strings.TrimSpace(out.String()), "\n\n") + "\n")
}
