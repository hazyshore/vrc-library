package main

import "regexp"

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

var youtubeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)
