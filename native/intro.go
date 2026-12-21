package main

import (
	"bytes"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// 商品介绍有三个来源，按优先级：
//  1. RipperStore 插件写进下载说明末尾的「商品介绍（BOOTH 地址）：」段落；
//  2. 素材旁边保存的 BOOTH 网页（.htm / .html）；
//  3. BOOTH 补充时由 NAS 抓取并缓存在应用数据目录 intros/ 下（不改动 NAS 上的素材）。

type introBlock struct {
	Source string `json:"source"` // note | page | booth
	URL    string `json:"url,omitempty"`
	File   string `json:"file,omitempty"`
	Text   string `json:"text"`
}

const maxIntroLen = 20000

var (
	introHeader     = regexp.MustCompile(`(?m)^商品介绍（(https?://[^）\s]+)）：\s*$`)
	passwordHeader  = regexp.MustCompile(`(?m)^正文密码（也可能是压缩包密码）：\s*$`)
	boothMainIntro  = regexp.MustCompile(`class="js-market-item-detail-description[^"]*"[^>]*>\s*<p[^>]*>([\s\S]*?)</p>`)
	boothSection    = regexp.MustCompile(`<section class="shop__text">([\s\S]*?)</section>`)
	boothSectionH2  = regexp.MustCompile(`<h2[^>]*>([\s\S]*?)</h2>`)
	boothSectionP   = regexp.MustCompile(`<p[^>]*>([\s\S]*?)</p>`)
	htmlBreak       = regexp.MustCompile(`(?i)<br\s*/?>`)
	htmlTag         = regexp.MustCompile(`<[^>]+>`)
	trailingSpaces  = regexp.MustCompile(`[ \t]+\n`)
	extraBlankLines = regexp.MustCompile(`\n{3,}`)
	forumLink       = regexp.MustCompile(`(?i)(?:https?://)?(?:www\.)?forum\.ripper\.store(?:/[^\s<>"']*)?`)
)

func htmlText(fragment string) string {
	text := htmlBreak.ReplaceAllString(fragment, "\n")
	text = htmlTag.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = trailingSpaces.ReplaceAllString(text, "\n")
	return strings.TrimSpace(text)
}

// parseBoothPageIntro 与插件的 boothIntro 相同：主说明 + 各个「【标题】正文」区块。
func parseBoothPageIntro(page []byte) string {
	var out []string
	if m := boothMainIntro.FindSubmatch(page); m != nil {
		if t := htmlText(string(m[1])); t != "" {
			out = append(out, t)
		}
	}
	for _, m := range boothSection.FindAllSubmatch(page, -1) {
		body := boothSectionP.FindSubmatch(m[1])
		if body == nil {
			continue
		}
		text := htmlText(string(body[1]))
		if text == "" {
			continue
		}
		if head := boothSectionH2.FindSubmatch(m[1]); head != nil {
			text = "【" + htmlText(string(head[1])) + "】\n" + text
		}
		out = append(out, text)
	}
	return clipIntro(strings.Join(out, "\n\n"))
}

func clipIntro(text string) string {
	text = extraBlankLines.ReplaceAllString(strings.TrimSpace(text), "\n\n")
	text = forumLink.ReplaceAllString(text, "[链接已省略]")
	if r := []rune(text); len(r) > maxIntroLen {
		text = string(r[:maxIntroLen])
	}
	return text
}

// readNoteText 读取说明文件；插件写的是 UTF-8，旧的手写说明可能是 Shift_JIS。
func readNoteText(file string) string {
	handle, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer handle.Close()
	data, _ := io.ReadAll(io.LimitReader(handle, 2<<20))
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		if decoded, err := japanese.ShiftJIS.NewDecoder().Bytes(data); err == nil {
			data = decoded
		}
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// parseNoteIntros 取出说明末尾的各段商品介绍。
func parseNoteIntros(text string) []introBlock {
	headers := introHeader.FindAllStringSubmatchIndex(text, -1)
	var out []introBlock
	for i, h := range headers {
		end := len(text)
		if i+1 < len(headers) {
			end = headers[i+1][0]
		}
		body := clipIntro(text[h[1]:end])
		if body != "" {
			out = append(out, introBlock{Source: "note", URL: text[h[2]:h[3]], Text: body})
		}
	}
	return out
}

// parseNotePasswords 取「正文密码」下的各行，直到空行；「未识别到」不算。
func parseNotePasswords(text string) []string {
	loc := passwordHeader.FindStringIndex(text)
	if loc == nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(text[loc[1]:], "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(out) > 0 {
				break
			}
			continue
		}
		if line == "未识别到" || strings.HasSuffix(line, "：") {
			break
		}
		out = append(out, line)
	}
	return out
}

type itemExtras struct {
	Intros    []introBlock `json:"intros"`
	Passwords []string     `json:"passwords,omitempty"`
}

// collectExtras 读取素材的说明文件；BOOTH 缓存的介绍由调用方在没有其他来源时补上。
func collectExtras(base string, notes []string, boothID string) itemExtras {
	extras := itemExtras{Intros: []introBlock{}}
	seen := map[string]bool{}
	for _, name := range notes {
		ext := strings.ToLower(filepath.Ext(name))
		file := filepath.Join(base, name)
		switch ext {
		case ".txt", ".md":
			text := readNoteText(file)
			_, boothIntro, rest := parseBoothBlock(text)
			if boothIntro != "" && !seen[boothIntro] {
				seen[boothIntro] = true
				extras.Intros = append(extras.Intros, introBlock{Source: "note-booth", URL: "https://booth.pm/ja/items/" + boothID, File: name, Text: clipIntro(boothIntro)})
			}
			for _, section := range strings.Split(rest, folderNoteSection) {
				for _, block := range parseNoteIntros(section) {
					if !seen[block.Text] {
						seen[block.Text] = true
						block.File = name
						extras.Intros = append(extras.Intros, block)
					}
				}
				for _, p := range parseNotePasswords(section) {
					if !containsString(extras.Passwords, p) {
						extras.Passwords = append(extras.Passwords, p)
					}
				}
			}
		case ".htm", ".html":
			handle, err := os.Open(file)
			if err != nil {
				continue
			}
			page, _ := io.ReadAll(io.LimitReader(handle, 8<<20))
			handle.Close()
			if text := parseBoothPageIntro(page); text != "" && !seen[text] {
				seen[text] = true
				url := ""
				if m := boothOgURL.FindSubmatch(page); m != nil {
					url = "https://booth.pm/ja/items/" + string(m[1])
				}
				extras.Intros = append(extras.Intros, introBlock{Source: "page", URL: url, File: name, Text: text})
			}
		}
	}
	return extras
}
