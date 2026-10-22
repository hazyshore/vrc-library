package main

import (
	"regexp"
	"strings"
)

// 下载前预选分类：按 BOOTH 商品名、标签、类别推荐放到哪个分类。
//   1. 商品名里只认出一个模型（「【クマリ専用】」「for Kumaly」），而且不是「N アバター対応」：
//      去「单模型适配 / 这个模型」，再按资源种类挑子文件夹（テクスチャ / makeup → 贴图，髪型 → 发型…）。
//   2. 否则在其他分类（不含单模型适配）里按分类名关键词挑最贴切的（水着 → 泳装，メイド → 女仆…），越深越具体。
//   3. 都没有：不推荐，页面从上次的位置打开。
// 只是预选，下载前照样可以改。

type dirSuggestion struct {
	Path string   `json:"path"`
	Name string   `json:"name"`
	Why  []string `json:"why,omitempty"`
}

// 「10アバター対応」「3 Avatars」「多アバター」：适配好几个模型的商品不进单模型
var multiAvatar = regexp.MustCompile(`(?i)(\d+)\s*(?:アバター|体|avatars?)|複数アバター|多アバター|マルチアバター`)

func (lib *library) suggestDownloadDir(title string, tags []string, category string) *dirSuggestion {
	m := lib.queryMatcher()
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.tree == nil {
		return nil
	}
	feat := suggestFeatures(&Item{Title: title}, &boothInfo{Status: "ok", Tags: tags, Category: category}, "")
	// 节点下最贴切的文件夹：整棵子树都看（名字不含关键词的上级下面也可能有「泳装」这种），命中词多的优先，同样多时越深越具体
	var best func(node *treeNode, depth int, skip string) (*treeNode, int, []string)
	best = func(node *treeNode, depth int, skip string) (*treeNode, int, []string) {
		var out *treeNode
		score := 0
		var why []string
		for _, c := range node.Children {
			if c.Path == skip {
				continue
			}
			var words []string
			for _, t := range dictTerms(c.Name) {
				if termHit(feat, t) {
					words = append(words, t)
				}
			}
			if len(words) > 0 {
				if s := len(words)*10 + depth; s > score {
					out, score, why = c, s, []string{strings.Join(words, "、") + " → " + c.Name}
				}
			}
			if depth < 4 {
				if deeper, ds, dw := best(c, depth+1, skip); deeper != nil && ds > score {
					out, score, why = deeper, ds, dw
				}
			}
		}
		return out, score, why
	}

	singlePath := ""
	if lib.singleDir != "" {
		singlePath = treePath(lib.singleRoot, lib.singleDir)
	}
	// 1. 单模型专用
	if singlePath != "" && !multiAvatar.MatchString(title) {
		found := map[string]bool{}
		m.find(title, found)
		configured := parseAliasText(lib.aliasText())
		folded := foldText(title)
		for _, name := range lib.singleNames {
			if ja := japaneseName(name, configured); ja != "" && strings.Contains(folded, foldText(ja)) {
				found[name] = true
			}
		}
		if len(found) == 1 {
			var avatar string
			for a := range found {
				avatar = a
			}
			if node := findNode(lib.tree, singlePath+"/"+avatar); node != nil {
				why := []string{"商品名里是 " + avatar + " 专用"}
				if sub, _, w := best(node, 1, ""); sub != nil {
					return &dirSuggestion{Path: sub.Path, Name: sub.Name, Why: append(why, w...)}
				}
				return &dirSuggestion{Path: node.Path, Name: node.Name, Why: why}
			}
		}
	}
	// 2. 其他分类按关键词
	if node, _, why := best(lib.tree, 0, singlePath); node != nil {
		return &dirSuggestion{Path: node.Path, Name: node.Name, Why: why}
	}
	return nil
}
