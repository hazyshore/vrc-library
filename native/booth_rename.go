package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// 绑定 BOOTH 商品时「顺便改名」：把素材的文件改成「商品号 商品名」，在文件管理里也一眼认得。
//   - 同名配对：压缩包、预览图（含「名字 [BOOTH-02].jpg」这类商品图）、下载说明里以原名开头的都改；
//     素材文件夹 / 解压文件夹 / 图片包：改文件夹名，里面的文件不动；
//   - 文件名里不能用的字符换成全角，太长的截短（ext4 单个文件名最多 255 字节，日文一个字 3 字节）；
//   - 目标名字已被占用时加「 (2)」；整个素材一起改，有一个改不了就整个跳过；
//   - 记进移动记录（「统一文件名」），可以撤销；入库时间、收藏、BOOTH 绑定、压缩包读取缓存都跟着新名字走。

const maxStemBytes = 180 // 给扩展名、「 (2)」「 [BOOTH-02]」「-下载说明」留出余量

var fileNameReplacer = strings.NewReplacer(
	"/", "／", "\\", "＼", ":", "：", "*", "＊", "?", "？", "\"", "＂", "<", "＜", ">", "＞", "|", "｜",
)

// boothFileStem：「商品号 商品名」，去掉不能用的字符并控制长度。
func boothFileStem(id, name, localName string) string {
	name = fileNameReplacer.Replace(name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	stem := strings.TrimSpace(id + " " + name)
	suffix := ""
	localName = chromeCopySuffix.ReplaceAllString(localName, "")
	if local := boothVersionLocation(localName); local != nil {
		version := localName[local[0]:local[1]]
		if loc := boothVersionLocation(stem); loc != nil && (strings.EqualFold(stem[loc[0]:loc[1]], version) || strings.Trim(stem[loc[1]:], " )]）】") == "") {
			stem = stem[:loc[0]] + version + stem[loc[1]:]
			if len(stem) <= maxStemBytes {
				return strings.TrimRight(stem, " .")
			}
			stem = stem[:loc[0]] + stem[loc[0]+len(version):]
		}
		suffix = " " + version
	}
	for len(stem)+len(suffix) > maxStemBytes {
		_, size := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-size]
	}
	stem = strings.TrimRight(stem, " .")
	if stem == "" || skipName(stem) {
		stem = id
	}
	return stem + suffix
}

// An explicit v/ver may appear before variant text. Bare dotted or underscored
// versions are only recognized at the end, to avoid mistaking a product ID for a version.
const boothVersionNumber = `[0-9]{1,4}(?:[._][0-9]{1,4}){0,4}(?:[-.]?(?:alpha|beta|rc)[._-]?[0-9]{0,3}|[a-z])?`
const boothVersionLabel = `(?:version|ver|v)[._-]?[ 　]?` + boothVersionNumber

var boothMarkedVersion = regexp.MustCompile(`(?i)(?:^|[\s　_.(（【\[\-])(` + boothVersionLabel + `)(?:$|[\s　_)）】\]\-])`)
var boothEndingVersion = regexp.MustCompile(`(?i)(?:^|[\s　_(（【\[\-])(` + boothVersionLabel + `|[0-9]{1,3}(?:[._][0-9]{1,3}){1,4})[)）】\]]?$`)
var boothJoinedVersion = regexp.MustCompile(`(?i)((?:version|ver|v)\.?[0-9]{1,4}(?:\.[0-9]{1,4}){1,4})(?:$|[\s_)）】\]\-])`)

func boothVersionLocation(s string) []int {
	for _, re := range []*regexp.Regexp{boothEndingVersion, boothMarkedVersion, boothJoinedVersion} {
		if m := re.FindStringSubmatchIndex(s); m != nil {
			return m[2:4]
		}
	}
	return nil
}

type boothRenameReq struct {
	item  *Item
	booth string
	name  string // BOOTH 商品名
}

func (lib *library) boothNameForRename(id string) (string, error) {
	cached := func() string {
		lib.mu.RLock()
		defer lib.mu.RUnlock()
		if info := lib.boothCache[id]; info != nil && info.Status == "ok" {
			return strings.TrimSpace(info.Name)
		}
		return ""
	}
	if name := cached(); name != "" {
		return name, nil
	}
	if err := lib.fetchAndStore(id); err != nil {
		return "", fmt.Errorf("读取 BOOTH 商品名失败：%w", err)
	}
	if name := cached(); name != "" {
		return name, nil
	}
	return "", errors.New("BOOTH 没有返回商品名，请核对商品号")
}

type boothRenameDone struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	NewName string `json:"newName"`
	batch   string // 记在哪一批移动记录里
	oldKey  string
	newKey  string
}

// planBoothRename：这个素材要改的文件（相对授权根目录）。返回新的主名字。
func planBoothRename(rootDir string, item *Item, stem string) ([]moveEntry, string, error) {
	if len(item.Parts) > 0 {
		return nil, "", errors.New("散放的工程文件不改名")
	}
	switch item.Kind {
	case "folder", "extracted", "pack":
		// 改文件夹名
		parent := path.Dir(item.Base)
		if parent == "." {
			parent = ""
		}
		if path.Base(item.Base) == stem {
			return nil, stem, nil
		}
		target := stem
		for n := 2; exists(displayPath(rootDir, path.Join(parent, target))); n++ {
			if path.Base(item.Base) == target {
				return nil, target, nil
			}
			target = fmt.Sprintf("%s (%d)", stem, n)
		}
		return []moveEntry{{From: item.Base, To: path.Join(parent, target)}}, target, nil
	}
	old := item.Title
	if old == stem {
		return nil, stem, nil
	}
	var names []string
	for _, f := range item.Files {
		names = append(names, f.Name)
	}
	names = append(names, item.Images...)
	names = append(names, item.Notes...)
	for n := 1; ; n++ {
		target := stem
		if n > 1 {
			target = fmt.Sprintf("%s (%d)", stem, n)
		}
		var entries []moveEntry
		taken := false
		seen := map[string]bool{}
		for _, name := range names {
			if seen[name] || !strings.HasPrefix(name, old) {
				continue // 不以原名开头的（如 Booth-商品号-01.jpg）不动
			}
			seen[name] = true
			to := target + name[len(old):]
			if exists(displayPath(rootDir, path.Join(item.Base, to))) {
				taken = true
				break
			}
			entries = append(entries, moveEntry{From: path.Join(item.Base, name), To: path.Join(item.Base, to)})
		}
		if !taken {
			if len(entries) == 0 {
				return nil, "", errors.New("没有可以改名的文件")
			}
			return entries, target, nil
		}
		if n > 20 {
			return nil, "", errors.New("同名文件太多")
		}
	}
}

// 改名后，按新的「第一个压缩包名 + 大小」也认得原来的素材（入库时间沿用）；撤销后反过来。
var renameAliases = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

func addRenameAlias(a, b string) {
	if a == "" || b == "" || a == b {
		return
	}
	renameAliases.Lock()
	renameAliases.m[a], renameAliases.m[b] = b, a
	renameAliases.Unlock()
}

func renameAlias(key string) string {
	renameAliases.Lock()
	defer renameAliases.Unlock()
	return renameAliases.m[key]
}

// renamedKey：改名后第一个压缩包的识别键。
func renamedKey(item *Item, entries []moveEntry) string {
	if len(item.Files) == 0 {
		return ""
	}
	first := path.Join(item.Base, item.Files[0].Name)
	for _, e := range entries {
		switch {
		case e.From == first:
			return strings.ToLower(path.Base(e.To)) + "\x00" + strconv.FormatInt(item.Files[0].Size, 10)
		case strings.HasPrefix(first, e.From+"/"): // 改的是文件夹
			return contentKey(item)
		}
	}
	return contentKey(item)
}

// renameForBooth：按 BOOTH 商品名给一批素材改名，记一批移动记录（可撤销）。
func (lib *library) renameForBooth(reqs []boothRenameReq) ([]boothRenameDone, []string, error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	scanning := lib.scanning
	roots := lib.rootPaths()
	lib.mu.RUnlock()
	if scanning {
		return nil, nil, errors.New("正在扫描资源库，这次没有改名（绑定照常），扫描完成后可以重新绑定来改名")
	}
	var done []boothRenameDone
	var skipped []string
	byRoot := map[int]*moveBatch{}
	var order []*moveBatch
	for _, req := range reqs {
		item := req.item
		if item.Root >= len(roots) || strings.TrimSpace(req.name) == "" {
			continue
		}
		rootDir := roots[item.Root]
		stem := boothFileStem(req.booth, req.name, item.Title)
		entries, newName, err := planBoothRename(rootDir, item, stem)
		if err != nil {
			skipped = append(skipped, item.Title+"："+err.Error())
			continue
		}
		if len(entries) == 0 {
			continue // 已经是这个名字
		}
		var moved []moveEntry
		var failure error
		beginOwnWrite()
		for _, e := range entries {
			if err := os.Rename(displayPath(rootDir, e.From), displayPath(rootDir, e.To)); err != nil {
				failure = describeRenameError(err, item.Title)
				break
			}
			moved = append(moved, e)
		}
		if failure != nil {
			// 整个素材一起改：改了一半的改回去
			for i := len(moved) - 1; i >= 0; i-- {
				_ = os.Rename(displayPath(rootDir, moved[i].To), displayPath(rootDir, moved[i].From))
			}
			endOwnWrite()
			skipped = append(skipped, item.Title+"："+failure.Error())
			continue
		}
		endOwnWrite()
		b := byRoot[item.Root]
		if b == nil {
			b = &moveBatch{ID: newBatchID(), Time: time.Now(), Root: item.Root, Kind: "rename"}
			byRoot[item.Root] = b
			order = append(order, b)
		}
		rec := moveItemRecord{Title: item.Title, Entries: moved}
		b.Items = append(b.Items, rec)
		lib.migrateListings(rootDir, []moveItemRecord{rec}, false)
		d := boothRenameDone{ID: item.ID, Title: item.Title, NewName: newName, batch: b.ID, oldKey: bindKey(item), newKey: renamedKey(item, moved)}
		addRenameAlias(d.oldKey, d.newKey)
		done = append(done, d)
	}
	if len(order) > 0 {
		for _, b := range order {
			b.Target = path.Dir(b.Items[0].Entries[0].To)
			if b.Target == "." {
				b.Target = ""
			}
		}
		if err := lib.saveMoves(append(lib.loadMoves(), order...)); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
		log.Printf("按 BOOTH 商品名改名：%d 个素材", len(done))
	}
	return done, skipped, nil
}

// carryKeys：改名后，BOOTH 绑定、成人标记和各人的收藏、咒语解锁也认新名字（旧的保留，撤销改名后照样认得）。
func (lib *library) carryKeys(done []boothRenameDone, booth map[string]string) {
	lib.mu.Lock()
	if lib.settings.BoothBinds == nil {
		lib.settings.BoothBinds = map[string]string{}
	}
	for _, d := range done {
		if review, ok := lib.settings.SourceReviews[d.oldKey]; ok && d.newKey != "" {
			lib.settings.SourceReviews[d.newKey] = review
		}
		if reason := lib.settings.NoSource[d.oldKey]; reason != "" && d.newKey != "" {
			lib.settings.NoSource[d.newKey] = reason // 有原因说明 map 已存在
		}
		if mark := lib.settings.AdultMarks[d.oldKey]; mark != "" && d.newKey != "" {
			lib.settings.AdultMarks[d.newKey] = mark // 手动标的成人素材换了名字也不能露给访客
		}
		if name := lib.settings.ItemNames[d.oldKey]; name != "" && d.newKey != "" {
			lib.settings.ItemNames[d.newKey] = name
		}
		if id := booth[d.ID]; id != "" {
			lib.settings.BoothBinds[d.oldKey] = id
			if d.newKey != "" {
				lib.settings.BoothBinds[d.newKey] = id
			}
		}
	}
	lib.mu.Unlock()
	_ = lib.saveSettings()
	if lib.accounts == nil {
		return
	}
	s := lib.accounts
	s.mu.Lock()
	changed := false
	for _, a := range s.Accounts {
		for _, d := range done {
			if d.newKey != "" && containsString(a.Favorites, d.oldKey) && !containsString(a.Favorites, d.newKey) {
				a.Favorites = append(a.Favorites, d.newKey)
				changed = true
			}
			if until, ok := a.Unlocks[d.oldKey]; ok && d.newKey != "" {
				a.Unlocks[d.newKey] = until
				changed = true
			}
		}
	}
	if changed {
		_ = s.saveLocked()
	}
	s.mu.Unlock()
}

// canOrganize：能不能改文件（「整理」权限）；没有账号系统时（只在测试里）不限。
func (lib *library) canOrganize(r *http.Request) bool {
	return lib.accounts == nil || currentUser(r).can(permOrganize)
}

// batchIDs：改名记在哪些移动记录里。
func renameBatchIDs(done []boothRenameDone) []string {
	var ids []string
	for _, d := range done {
		if len(ids) == 0 || ids[len(ids)-1] != d.batch {
			ids = append(ids, d.batch)
		}
	}
	return ids
}
