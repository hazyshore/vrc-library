package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestProductLinkEnd(t *testing.T) {
	base, _ := url.Parse("https://artist.gumroad.com/l/demo")
	for _, tc := range []struct{ href, label, after, want, rest string }{
		{"http://discord.gg/hearts-hideout", "discord.gg/hearts-hideou", "<u>t</u>", "discord.gg/hearts-hideout", ""},
		{"https://vrcfury.com/download/", "https://vrcfury.com/download", "/ 后续", "https://vrcfury.com/download/", " 后续"},
		{"https://example.org/demo/", "https://example.org/demo", "<u>/</u>。", "https://example.org/demo/", "。"},
		{"https://example.org/item", "https://example.org/ite", `<a href="https://example.org/item"><strong>m</strong></a>`, "https://example.org/item", ""},
		{"https://example.org/demo", "example.org/demo", "<u>!</u>", "example.org/demo", "<u>!</u>"},
		{"https://example.org/demo", "example.org/dem", "x", "example.org/dem", "x"},
		{"https://example.org/demo", "example.org/dem", "other", "example.org/dem", "other"},
		{"https://example.org/demo", "Manual", "o", "Manual", "o"},
		{"https://example.org/demo", "example.org/dem", `<a href="https://other.org/">o</a>`, "example.org/dem", "[o](<https://other.org/>)"},
	} {
		var d productDetails
		d.readDescription(base, `<p><a href="`+tc.href+`">`+tc.label+`</a>`+tc.after+`</p>`)
		md := string(productMarkdown(sourceCandidate{URL: base.String(), Details: &d}, nil))
		want := "[" + tc.want + "](<" + tc.href + ">)" + tc.rest + "\n"
		if !strings.HasSuffix(md, want) {
			t.Errorf("want %q, got %q", want, md)
		}
		if tc.want == tc.href && !strings.HasPrefix(d.Desc, tc.href) {
			t.Errorf("重复或断开的纯文本链接 %q", d.Desc)
		}
	}
}

func TestProductLinkEndFromSavedBody(t *testing.T) {
	const saved = `{"nodes":[{"kind":"p","children":[{"kind":"a","link":"http://discord.gg/hearts-hideout","children":[{"kind":"text","text":"discord.gg/hearts-hideou"}]},{"kind":"u","children":[{"kind":"text","text":"t"}]}]}]}`
	var body productBody
	if err := json.Unmarshal([]byte(saved), &body); err != nil {
		t.Fatal(err)
	}
	nodes := body.Nodes[0].Children
	if len(nodes) != 1 || nodes[0].Kind != "a" || nodes[0].Link != "http://discord.gg/hearts-hideout" || nodes[0].Children[0].Text != "discord.gg/hearts-hideout" {
		t.Fatalf("旧商品资料的链接未合并 %+v", nodes)
	}
}
