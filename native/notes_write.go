package main

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// BOOTH 补充的资料写回素材自己的下载说明，跟着素材走：NAS 应用数据丢失或重装后，
// 扫描时从说明里读回，不必重新访问 BOOTH。区块格式（CRLF，与插件写的说明一致）：
//
//	========== BOOTH 资料（VRC 素材库补充 · 2026-10-08）==========
//	商品：…
//	店铺：… （https://xxx.booth.pm/）
//	分类：… / 价格：… / 发售：… / R18：是
//	标签：a、b、c
//	购买选项：
//	  【Airi】Noir Temptation ｜ ¥ 1,000
//	商品介绍（https://booth.pm/en/items/123）：      ← 说明里已有插件写的介绍时省略
//	…
//	========== BOOTH 资料结束 ==========
//
// 下架的商品只写「状态：BOOTH 商品已下架」，以后不再重试。

const (
	blockStartPrefix = "========== BOOTH 资料（"
	blockEnd         = "========== BOOTH 资料结束 =========="
	maxNoteSize      = 2 << 20
)

var (
	boothBlock     = regexp.MustCompile(`(?s)\n?=+ BOOTH 资料（[^\n]*\n(.*?)\n=+ BOOTH 资料结束 =+[ \t]*\n?`)
	optionLine     = regexp.MustCompile(`^\s+(.*?)(?:\s+｜\s+(?:¥\s*([\d,]+)|免费))?\s*$`)
	errNoteSkipped = errors.New("说明文件不是 UTF-8 或过大，未写入")
)

func formatBoothBlock(id string, info *boothInfo, intro string, includeIntro bool) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\r\n") }
	line(blockStartPrefix + "VRC 素材库补充 · " + time.Now().Format("2006-01-02") + "）==========")
	if info.Status == "gone" {
		line("状态：BOOTH 商品已下架")
	} else {
		line("商品：" + oneLine(info.Name))
		if info.Shop != "" {
			shop := "店铺：" + oneLine(info.Shop)
			if info.ShopURL != "" {
				shop += "（" + info.ShopURL + "）"
			}
			line(shop)
		}
		if info.Category != "" {
			line("分类：" + oneLine(info.Category))
		}
		if info.Price != "" {
			line("价格：" + oneLine(info.Price))
		}
		if len(info.Published) >= 10 {
			line("发售：" + info.Published[:10])
		}
		if info.Adult {
			line("R18：是")
		}
		if len(info.Tags) > 0 {
			tags := make([]string, len(info.Tags))
			for i, t := range info.Tags {
				tags[i] = oneLine(t)
			}
			line("标签：" + strings.Join(tags, "、"))
		}
		if len(info.Options) > 1 { // 只有一个购买选项时价格行已经够了
			line("购买选项：")
			for _, o := range info.Options {
				price := "免费"
				if o.Price > 0 {
					price = "¥ " + commaInt(o.Price)
				}
				line("  " + oneLine(o.Name) + " ｜ " + price)
			}
		}
		if includeIntro && strings.TrimSpace(intro) != "" {
			line("商品介绍（https://booth.pm/en/items/" + id + "）：")
			line(strings.ReplaceAll(strings.TrimSpace(intro), "\n", "\r\n"))
		}
	}
	b.WriteString(blockEnd + "\r\n")
	return b.String()
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "｜", "|")), " ")
}

func commaInt(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// parseBoothBlock 从说明里取出 BOOTH 资料区块；rest 是去掉区块后的说明（插件写的介绍从这里解析）。
func parseBoothBlock(text string) (info *boothInfo, intro string, rest string) {
	m := boothBlock.FindStringSubmatchIndex(text)
	if m == nil {
		return nil, "", text
	}
	rest = text[:m[0]] + "\n" + text[m[1]:]
	body := text[m[2]:m[3]]
	info = &boothInfo{Status: "ok", Fetched: time.Now().Unix(), IntroVer: boothIntroVer, NoteDone: true}
	if loc := introHeader.FindStringIndex(body); loc != nil {
		intro = strings.TrimSpace(body[loc[1]:])
		body = body[:loc[0]]
	}
	inOptions := false
	for _, raw := range strings.Split(body, "\n") {
		if inOptions && (strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")) {
			if om := optionLine.FindStringSubmatch(raw); om != nil && om[1] != "" {
				price, _ := strconv.Atoi(strings.ReplaceAll(om[2], ",", ""))
				info.Options = append(info.Options, boothOption{Name: om[1], Price: price})
				info.Variations = append(info.Variations, om[1])
			}
			continue
		}
		inOptions = false
		key, value, ok := strings.Cut(strings.TrimSpace(raw), "：")
		if !ok {
			continue
		}
		switch key {
		case "状态":
			if strings.Contains(value, "下架") {
				info.Status = "gone"
			}
		case "商品":
			info.Name = value
		case "店铺":
			if i := strings.LastIndex(value, "（http"); i >= 0 && strings.HasSuffix(value, "）") {
				info.ShopURL = strings.TrimSuffix(value[i+len("（"):], "）")
				value = value[:i]
			}
			info.Shop = value
		case "分类":
			info.Category = value
		case "价格":
			info.Price = value
		case "发售":
			info.Published = value
		case "R18":
			info.Adult = value == "是"
		case "标签":
			if value != "" {
				info.Tags = strings.Split(value, "、")
			}
		case "购买选项":
			inOptions = true
		}
	}
	return info, intro, rest
}

// noteTarget 选写入的说明：已有的插件说明（含「BOOTH：」或文件名带「下载说明」）优先，
// 否则新建——同名配对用「包名-下载说明.txt」，素材文件夹用「下载说明.txt」。
func noteTarget(item *Item) (name string, create bool) {
	var fallback string
	for _, n := range item.Notes {
		if strings.ToLower(filepath.Ext(n)) != ".txt" {
			continue
		}
		if strings.Contains(n, "下载说明") {
			return n, false
		}
		if fallback == "" {
			fallback = n
		}
	}
	if fallback != "" {
		return fallback, false
	}
	if item.Kind != "pair" && item.Kind != "image" { // 素材文件夹、解压文件夹、图片包
		return "下载说明.txt", true
	}
	stem := item.Title
	if len(item.Files) > 0 {
		stem = pairStem(item.Files[0].Name, strings.ToLower(filepath.Ext(item.Files[0].Name)))
	}
	return stem + "-下载说明.txt", true
}

// writeBoothNote 把区块追加到说明末尾（已有区块则跳过）。先写同目录临时文件再改名，不会留下写了一半的说明。
func writeBoothNote(base string, item *Item, id string, info *boothInfo, intro string) (string, bool, error) {
	name, create := noteTarget(item)
	file := filepath.Join(base, name)
	var existing []byte
	if data, err := os.ReadFile(file); err == nil {
		create = false
		if len(data) > maxNoteSize || !utf8.Valid(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))) {
			return name, false, errNoteSkipped
		}
		existing = data
	} else if !errors.Is(err, fs.ErrNotExist) {
		return name, false, err
	}
	text := strings.ReplaceAll(string(existing), "\r\n", "\n")
	if strings.Contains(text, blockStartPrefix) {
		return name, false, nil
	}
	_, _, rest := parseBoothBlock(text)
	includeIntro := len(parseNoteIntros(rest)) == 0
	var out bytes.Buffer
	if len(existing) == 0 {
		out.WriteString(oneLine(item.Title) + "\r\n\r\nBOOTH：\r\nhttps://booth.pm/ja/items/" + id + "\r\n\r\n")
	} else {
		out.Write(bytes.TrimRight(existing, "\r\n \t"))
		out.WriteString("\r\n\r\n")
	}
	out.WriteString(formatBoothBlock(id, info, intro, includeIntro))

	mode := fs.FileMode(0o664)
	if st, err := os.Stat(file); err == nil {
		mode = st.Mode().Perm()
	}
	temporary, err := os.CreateTemp(base, ".vrclib-note-*.tmp")
	if err != nil {
		return name, false, err
	}
	tmpName := temporary.Name()
	defer os.Remove(tmpName)
	if _, err = temporary.Write(out.Bytes()); err == nil {
		err = temporary.Sync()
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return name, false, err
	}
	_ = os.Chmod(tmpName, mode)
	if err = os.Rename(tmpName, file); err != nil {
		return name, false, err
	}
	return name, create, nil
}

func isPermissionError(err error) bool {
	return errors.Is(err, fs.ErrPermission) || isReadOnlyFilesystem(err)
}

// writeNotesFor 给使用这个商品号的每个素材写说明。返回是否全部处理完。
func (lib *library) writeNotesFor(id string) bool {
	lib.mu.RLock()
	info := lib.boothCache[id]
	blocked := lib.settings.NoNoteWrite
	type target struct {
		item *Item
		base string
	}
	var targets []target
	pending := false
	now := time.Now()
	if info != nil && lib.index != nil && !blocked {
		for _, item := range lib.index.Items {
			if item.Booth == id && !lib.keepImportOriginalLocked(item) && item.Kind != "image" && item.Root < len(lib.rootPaths()) {
				if lib.renameHeldLocked(item.ID) || lib.boothWriteDelayedLocked(boothWriteNote, item, now) {
					pending = true
					continue
				}
				targets = append(targets, target{item, displayPath(lib.rootPaths()[item.Root], item.Base)})
			}
		}
	}
	lib.mu.RUnlock()
	if info == nil || blocked {
		return false
	}
	intro := lib.readBoothIntro(id)
	for _, t := range targets {
		beginOwnWrite()
		name, created, err := writeBoothNote(t.base, t.item, id, info, intro)
		lib.touchWatch(t.item.Root, t.item.Base)
		endOwnWrite()
		lib.mu.Lock()
		switch {
		case err == nil:
			delete(lib.boothWriteIssues, boothWriteKey(boothWriteNote, t.item))
			if created {
				for _, it := range lib.currentItems(t.item) {
					if !containsString(it.Notes, name) {
						it.Notes = append(it.Notes, name)
					}
				}
			}
		case errors.Is(err, errNoteSkipped):
			delete(lib.boothWriteIssues, boothWriteKey(boothWriteNote, t.item))
			log.Printf("跳过说明 %s：%v", filepath.Join(t.base, name), err)
		default:
			pending = true
			if cached := lib.boothCache[id]; cached != nil {
				cached.NoteDone = false
			}
			lib.recordBoothWriteIssueLocked(boothWriteNote, t.item, name, err)
		}
		lib.mu.Unlock()
	}
	if !pending {
		lib.mu.Lock()
		if cached := lib.boothCache[id]; cached != nil {
			cached.NoteDone = true
		}
		lib.noteWritten += len(targets)
		lib.mu.Unlock()
	}
	return !pending
}

// nextNoteBackfill：已抓到但还没写进说明的商品（例如旧版本只存在应用里的资料）。
func (lib *library) nextNoteBackfill() string {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if lib.index == nil || lib.settings.NoNoteWrite {
		return ""
	}
	now := time.Now()
	// 同一 BOOTH 商品的其它文件夹已经在这一轮处理过，等失败的那份到期再重选商品。
	cooling := map[string]bool{}
	for job, issue := range lib.boothWriteIssues {
		if job.kind == boothWriteNote && now.Before(issue.retryAt) {
			cooling[job.booth] = true
		}
	}
	for _, item := range lib.order {
		if item.Booth == "" || lib.keepImportOriginalLocked(item) || cooling[item.Booth] || item.Kind == "image" || item.Root >= len(lib.rootPaths()) ||
			lib.renameHeldLocked(item.ID) {
			continue
		}
		if info := lib.boothCache[item.Booth]; boothDone(info) && !info.NoteDone {
			return item.Booth
		}
	}
	return ""
}

// importNoteBooth：应用缓存里没有、但说明里已写有 BOOTH 资料的商品，从说明读回。
func (lib *library) importNoteBooth() int {
	lib.mu.RLock()
	type job struct {
		id    string
		files []string
	}
	var jobs []job
	if lib.index != nil {
		seen := map[string]bool{}
		for _, item := range lib.index.Items {
			if item.Booth == "" || seen[item.Booth] || lib.boothCache[item.Booth] != nil || item.Root >= len(lib.rootPaths()) {
				continue
			}
			var files []string
			for _, n := range item.Notes {
				if strings.ToLower(filepath.Ext(n)) == ".txt" {
					files = append(files, filepath.Join(displayPath(lib.rootPaths()[item.Root], item.Base), n))
				}
			}
			if len(files) > 0 {
				seen[item.Booth] = true
				jobs = append(jobs, job{item.Booth, files})
			}
		}
	}
	lib.mu.RUnlock()
	imported := 0
	for _, j := range jobs {
		for _, f := range j.files {
			text := readNoteText(f)
			if !strings.Contains(text, blockStartPrefix) {
				continue
			}
			info, intro, rest := parseBoothBlock(text)
			if info == nil {
				continue
			}
			if intro == "" {
				if intros := parseNoteIntros(rest); len(intros) > 0 {
					intro = intros[0].Text
				}
			}
			info.Desc = intro
			// 介绍同时存一份工作缓存，同一商品号的其他素材（说明里没有介绍的）也能显示。
			if intro != "" {
				if err := os.MkdirAll(filepath.Dir(lib.introPath(j.id)), 0o700); err == nil {
					_ = os.WriteFile(lib.introPath(j.id), []byte(clipIntro(intro)), 0o600)
				}
			}
			if r := []rune(info.Desc); len(r) > boothMaxDescLen {
				info.Desc = string(r[:boothMaxDescLen])
			}
			lib.mu.Lock()
			if lib.boothCache[j.id] == nil {
				lib.boothCache[j.id] = info
				imported++
			}
			lib.mu.Unlock()
			break
		}
	}
	if imported > 0 {
		lib.saveBooth()
		log.Printf("从下载说明读回 %d 个商品的 BOOTH 资料", imported)
	}
	return imported
}

func (lib *library) notePendingCount() int {
	if lib.index == nil {
		return 0
	}
	seen := map[string]bool{}
	n := 0
	for _, item := range lib.index.Items {
		if item.Booth == "" || item.Kind == "image" || seen[item.Booth] {
			continue
		}
		seen[item.Booth] = true
		if info := lib.boothCache[item.Booth]; boothDone(info) && !info.NoteDone {
			n++
		}
	}
	return n
}
