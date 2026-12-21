package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// BOOTH 已购：每个账号粘贴自己 BOOTH 的登录 Cookie，NAS 读「已购资料库」「礼物」「免费下载」三个列表，
// 按下载文件名对上库里的压缩包（一键绑定 BOOTH 号），库里没有的可以直接下载到 NAS 入库。
//   - 按素材库账号隔离：Cookie、清单、下载位置、下载记录各管各的。素材卡片仅显示汇总的成员已购状态。
//     Cookie 存在数据目录 booth-accounts.json，不进备份、不回传页面。访客不能用。
//   - 看自己的已购：管理员和成员都行；绑定 BOOTH 号要「BOOTH 绑定」权限，下载到 NAS 要「上传」权限。
//   - 访问 accounts.booth.pm / booth.pm 都走「访问 BOOTH 的代理」（boothNet），和其他 BOOTH 请求共用每 3 秒一次的节奏。
//   - 下载跳转到文件服务器时 Go 会自动去掉 Cookie 头（跨域名），登录 Cookie 只发给 booth.pm。

const boothSessionName = "_plaza_session_nktz7u"

// 测试里换成假服务器
var (
	ownedAccountsBase = "https://accounts.booth.pm"
	ownedDownloadBase = "https://booth.pm"
	// 绑定后补资料、下载后入库扫描（测试里换掉，不联网、不等扫描）
	ownedFill   = func(lib *library, items []*Item) { lib.fillBound(items) }
	ownedRescan = func(lib *library) { lib.scheduleUploadRescan() }
)

var (
	errOwnedNoPage     = errors.New("BOOTH 没有这一页")
	errBoothLoggedOut  = errors.New("BOOTH 登录已失效（或 Cookie 不对），请在浏览器里重新登录 BOOTH，再把新的 Cookie 粘贴过来")
	boothSessionValue  = regexp.MustCompile(`^[A-Za-z0-9%._~+/=\-]+$`) // 长度另外查（20–4096）
	boothSessionInLine = regexp.MustCompile(regexp.QuoteMeta(boothSessionName) + `=([^;\s]+)`)
)

/* ---------- 登录 Cookie 与下载位置 ---------- */

type boothAccount struct {
	AutoSync  bool   `json:"autoSync,omitempty"`
	AutoOwner int64  `json:"autoOwner,omitempty"`
	Cookie    string `json:"cookie,omitempty"`
	Target    string `json:"target,omitempty"` // 下载到哪个文件夹（树路径，如 0/未整理）
	Checked   int64  `json:"checked,omitempty"`
	OK        bool   `json:"ok,omitempty"`
	Error     string `json:"error,omitempty"`
}

// 素材库账号名 → 这个账号的 BOOTH 登录和下载位置
var boothAcct = struct {
	sync.Mutex
	loaded bool
	all    map[string]boothAccount
}{}

func (lib *library) loadBoothAccounts() error {
	if boothAcct.loaded {
		return nil
	}
	all := map[string]boothAccount{}
	if err := lib.readStoreConfig("booth-accounts.json", &all); err != nil && !os.IsNotExist(err) {
		return errStoreKey
	}
	boothAcct.loaded, boothAcct.all = true, all
	return nil
}

func (lib *library) boothAccount(user string) boothAccount {
	boothAcct.Lock()
	defer boothAcct.Unlock()
	lib.loadBoothAccounts()
	return boothAcct.all[user]
}

func (lib *library) setBoothAccount(user string, change func(*boothAccount)) error {
	boothAcct.Lock()
	defer boothAcct.Unlock()
	if err := lib.loadBoothAccounts(); err != nil {
		return err
	}
	next := map[string]boothAccount{}
	for k, v := range boothAcct.all {
		next[k] = v
	}
	a := next[user]
	change(&a)
	if a == (boothAccount{}) {
		delete(next, user) // 断开且没设下载位置：整条删掉
	} else {
		next[user] = a
	}
	if err := lib.writeStoreConfig("booth-accounts.json", next); err != nil {
		return err
	}
	boothAcct.all = next
	return nil
}

// claimLegacyOwned：0.72.0–0.72.1 只有一份（只有管理员能用）。升级后第一个打开的管理员接过来，改成按账号存。
func (lib *library) claimLegacyOwned(user string) {
	legacy := lib.dataPath("booth-account.json")
	var a boothAccount
	if err := lib.readStoreConfig("booth-account.json", &a); err != nil {
		return
	}
	if lib.boothAccount(user) == (boothAccount{}) {
		if lib.setBoothAccount(user, func(x *boothAccount) { *x = a }) != nil {
			return
		}
		if old := lib.dataPath("booth-owned.json"); fileExistsPath(old) {
			os.MkdirAll(lib.dataPath("booth-owned"), 0o700)
			boothOwnedState.Lock()
			if os.Rename(old, lib.ownedPath(user)) == nil {
				ownedState(user).loaded = false
				lib.catalogRevision.Add(1)
			}
			boothOwnedState.Unlock()
		}
		log.Printf("BOOTH 已购：原来的登录和清单归到账号 %s", user)
	}
	os.Remove(legacy)
}

func fileExistsPath(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ownedPath：每个账号一份清单。文件名用账号名的摘要，账号名里有什么字符都不怕。
func (lib *library) ownedPath(user string) string {
	sum := sha256.Sum256([]byte(user))
	return filepath.Join(lib.dataPath("booth-owned"), hex.EncodeToString(sum[:8])+".json")
}

// parseBoothSession：接受 Cookie 的值，或者整段「名=值; 名=值」（从开发者工具复制的请求头）。
func parseBoothSession(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "Cookie:")
	raw = strings.TrimSpace(raw)
	if m := boothSessionInLine.FindStringSubmatch(raw); m != nil {
		raw = m[1]
	}
	if len(raw) < 20 || len(raw) > 4096 || !boothSessionValue.MatchString(raw) {
		return "", errors.New("认不出 Cookie：请粘贴 " + boothSessionName + " 的值（开发者工具 → 应用 / 存储 → Cookie → booth.pm）")
	}
	return raw, nil
}

/* ---------- 带登录访问 BOOTH ---------- */

var boothAccountClient = &http.Client{Timeout: 35 * time.Second, Transport: boothNet,
	// 不自动跟随：没登录时 BOOTH 会跳到登录页，要能认出来
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// boothAccountGet：带登录 Cookie 取一页（已购列表等）。跳到登录页时返回 errBoothLoggedOut。
func (lib *library) boothAccountGet(ctx context.Context, user, url string) ([]byte, error) {
	cookie := lib.boothAccount(user).Cookie
	if cookie == "" {
		return nil, errors.New("还没有填 BOOTH 登录 Cookie")
	}
	boothWait()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", boothUserAgent)
	req.Header.Set("Cookie", boothSessionName+"="+cookie)
	res, err := boothAccountClient.Do(req)
	if err != nil {
		return nil, &boothFetchError{pause: 5 * time.Minute, msg: "无法连接 BOOTH：" + err.Error()}
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		if strings.Contains(res.Header.Get("Location"), "sign_in") {
			return nil, errBoothLoggedOut
		}
		return nil, fmt.Errorf("BOOTH 跳转到了 %s", res.Header.Get("Location"))
	}
	if res.StatusCode == http.StatusUnauthorized {
		return nil, errBoothLoggedOut
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, errOwnedNoPage
	}
	if res.StatusCode != http.StatusOK {
		return nil, statusError(res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(body), `action="https://accounts.booth.pm/users/sign_in"`) || strings.Contains(string(body), "/users/sign_in\" method=\"post\"") {
		return nil, errBoothLoggedOut
	}
	return body, nil
}

/* ---------- 解析已购 / 礼物 / 免费下载列表 ---------- */

type boothOwnedFile struct {
	Change    string `json:"change,omitempty"`
	SavedName string `json:"savedName,omitempty"`
	ID        string `json:"id"` // downloadables 编号
	Name      string `json:"name"`
	Size      string `json:"size,omitempty"`      // BOOTH 上写的大小（「44.5 MB」），只有免费商品读得到
	Variation string `json:"variation,omitempty"` // 免费商品还没领过时，下载链接要带上版本号
}

type boothOwned struct {
	ID    string           `json:"id"` // 商品号
	Title string           `json:"title"`
	Shop  string           `json:"shop,omitempty"`
	Thumb string           `json:"thumb,omitempty"`
	Kinds []string         `json:"kinds"` // purchase / gift / free
	Files []boothOwnedFile `json:"files"`
}

var (
	ownedBlock = regexp.MustCompile(`<div class="bg-white p-16`)
	ownedItem  = regexp.MustCompile(`href="https://(?:[\w-]+\.)?booth\.pm/(?:[\w-]+/)?items/(\d{1,12})"`)
	ownedTitle = regexp.MustCompile(`font-bold text-16[^"]*">([^<]*)<`)
	ownedShop  = regexp.MustCompile(`text-14 text-text-gray600 break-all">([^<]*)<`)
	ownedThumb = regexp.MustCompile(`class="l-library-item-thumbnail" src="(https://booth\.pximg\.net/[^"]+)"`)
	ownedFile  = regexp.MustCompile(`(?s)<div class="text-14">([^<]*)</div>.*?data-href="https://booth\.pm/downloadables/(\d{1,12})"`)
	// 分页链接：完整网址或相对写法（/library?page=2、/library/gifts?page=2）都认
	ownedPage = regexp.MustCompile(`href="(?:https://accounts\.booth\.pm)?/library(/gifts|/free_downloads)?\?(?:[^"]*&amp;|[^"]*&)?page=(\d{1,4})[^"]*"`)
)

// parseBoothOwned：一页里的商品，以及这个列表的最大页码（看分页链接）。
func parseBoothOwned(page, kind, path string) ([]boothOwned, int) {
	var out []boothOwned
	chunks := ownedBlock.Split(page, -1)
	for _, b := range chunks[1:] {
		m := ownedItem.FindStringSubmatch(b)
		if m == nil {
			continue
		}
		o := boothOwned{ID: m[1], Kinds: []string{kind}, Files: []boothOwnedFile{}}
		if t := ownedTitle.FindStringSubmatch(b); t != nil {
			o.Title = strings.TrimSpace(html.UnescapeString(t[1]))
		}
		if s := ownedShop.FindStringSubmatch(b); s != nil {
			o.Shop = strings.TrimSpace(html.UnescapeString(s[1]))
		}
		if t := ownedThumb.FindStringSubmatch(b); t != nil {
			o.Thumb = t[1]
		}
		for _, f := range ownedFile.FindAllStringSubmatch(b, -1) {
			o.Files = append(o.Files, boothOwnedFile{ID: f[2], Name: strings.TrimSpace(html.UnescapeString(f[1]))})
		}
		out = append(out, o)
	}
	maxPage := 1
	for _, p := range ownedPage.FindAllStringSubmatch(page, -1) {
		if p[1] == path {
			if n, _ := strconv.Atoi(p[2]); n > maxPage {
				maxPage = n
			}
		}
	}
	return out, maxPage
}

/* ---------- 同步：三个列表逐页读完，每个账号存一份 booth-owned/<摘要>.json ---------- */

type boothOwnedSaved struct {
	Synced int64        `json:"synced"`
	Items  []boothOwned `json:"items"`
}

type ownedUserState struct {
	loaded    bool
	saved     boothOwnedSaved
	purchases map[string]bool
	running   bool
	message   string
	cancel    context.CancelFunc
	free      *boothFreeItem // 最近读的免费商品（boothfree.go）
	freeAt    time.Time
}

var boothOwnedState = struct {
	sync.Mutex
	users map[string]*ownedUserState
}{users: map[string]*ownedUserState{}}

// ownedState：这个账号的读取状态。调用方持有 boothOwnedState 锁。
func ownedState(user string) *ownedUserState {
	st := boothOwnedState.users[user]
	if st == nil {
		st = &ownedUserState{}
		boothOwnedState.users[user] = st
	}
	return st
}

func (lib *library) boothOwnedItems(user string) boothOwnedSaved {
	boothOwnedState.Lock()
	defer boothOwnedState.Unlock()
	return lib.loadOwnedStateLocked(user).saved
}

func (lib *library) loadOwnedStateLocked(user string) *ownedUserState {
	st := ownedState(user)
	if !st.loaded {
		st.loaded = true
		var saved boothOwnedSaved
		if data, err := os.ReadFile(lib.ownedPath(user)); err == nil {
			json.Unmarshal(data, &saved)
		}
		st.setSaved(saved)
	}
	return st
}

func (st *ownedUserState) setSaved(saved boothOwnedSaved) {
	purchases := map[string]bool{}
	for _, item := range saved.Items {
		if item.ID != "" && (containsString(item.Kinds, "purchase") || containsString(item.Kinds, "gift")) {
			purchases[item.ID] = true
		}
	}
	st.saved, st.purchases = saved, purchases
}

var boothOwnedLists = []struct{ kind, url, path string }{
	{"purchase", "/library", ""},
	{"gift", "/library/gifts", "/gifts"},
	{"free", "/library/free_downloads", "/free_downloads"},
}

const boothOwnedMaxPages = 300

func (lib *library) startBoothOwnedSync(user string) {
	lib.boothOwnedItems(user)
	boothOwnedState.Lock()
	defer boothOwnedState.Unlock()
	st := ownedState(user)
	if st.running {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.running, st.cancel, st.message = true, cancel, "正在读取已购列表…"
	go lib.runBoothOwnedSync(ctx, user)
}

func (lib *library) runBoothOwnedSync(ctx context.Context, user string) {
	cookie := lib.boothAccount(user).Cookie
	setMsg := func(s string) {
		boothOwnedState.Lock()
		ownedState(user).message = s
		boothOwnedState.Unlock()
	}
	byID := map[string]*boothOwned{}
	var order []string
	var failed error
	for _, list := range boothOwnedLists {
		// 一页一页往后读，读到没有商品的一页为止（分页链接只用来显示总页数，写法变了也不会漏页）
		last, prevFirst := 1, ""
		for page := 1; page <= boothOwnedMaxPages; page++ {
			total := ""
			if last > page {
				total = fmt.Sprintf(" / %d", last)
			}
			setMsg(fmt.Sprintf("正在读取%s第 %d%s 页…", boothOwnedKindName[list.kind], page, total))
			body, err := lib.boothAccountGet(ctx, user, fmt.Sprintf("%s%s?page=%d", ownedAccountsBase, list.url, page))
			if errors.Is(err, errOwnedNoPage) && page > 1 {
				break // 翻过了最后一页
			}
			if err != nil {
				failed = err
				break
			}
			items, maxPage := parseBoothOwned(string(body), list.kind, list.path)
			if maxPage > last {
				last = maxPage
			}
			if page == boothOwnedMaxPages && (last > page || len(items) > 0 && items[0].ID != prevFirst) {
				failed = errors.New("已购列表超出读取上限，保留上一次清单")
				break
			}
			if len(items) == 0 || items[0].ID == prevFirst {
				break // 没有商品了；或者页码超出后 BOOTH 一直给最后一页
			}
			prevFirst = items[0].ID
			for _, it := range items {
				if old := byID[it.ID]; old != nil {
					// 同一个商品既买过又收到过礼物等：合并来源和文件
					if !containsString(old.Kinds, list.kind) {
						old.Kinds = append(old.Kinds, list.kind)
					}
					for _, f := range it.Files {
						dup := false
						for _, g := range old.Files {
							dup = dup || g.ID == f.ID
						}
						if !dup {
							old.Files = append(old.Files, f)
						}
					}
					continue
				}
				it := it
				byID[it.ID] = &it
				order = append(order, it.ID)
			}
		}
		if failed != nil {
			break
		}
	}
	if ctx.Err() != nil || lib.boothAccount(user).Cookie != cookie {
		failed = context.Canceled
	} else if cookie != "" {
		lib.setBoothAccount(user, func(a *boothAccount) {
			if a.Cookie != cookie {
				return
			}
			a.Checked, a.OK, a.Error = time.Now().Unix(), failed == nil, ""
			if failed != nil {
				a.Error = failed.Error()
			}
		})
	}
	boothOwnedState.Lock()
	defer boothOwnedState.Unlock()
	st := ownedState(user)
	st.running, st.cancel = false, nil
	if failed != nil {
		// 读到一半失败：保留上次完整的清单，不用半份覆盖
		st.message = "读取失败：" + failed.Error()
		return
	}
	saved := boothOwnedSaved{Synced: time.Now().Unix(), Items: make([]boothOwned, 0, len(order))}
	for _, id := range order {
		saved.Items = append(saved.Items, *byID[id])
	}
	if ctx.Err() != nil || lib.boothAccount(user).Cookie != cookie {
		st.message = "已取消读取"
		return
	}
	compareBoothFiles(st.saved, saved.Items)
	os.MkdirAll(lib.dataPath("booth-owned"), 0o700)
	if err := writeJSONAtomic(lib.ownedPath(user), saved); err != nil {
		st.message = "保存失败：" + err.Error()
		return
	}
	st.setSaved(saved)
	lib.catalogRevision.Add(1)
	files := 0
	for _, it := range saved.Items {
		files += len(it.Files)
	}
	st.message = fmt.Sprintf("已读取 %d 个商品、%d 个文件", len(saved.Items), files)
	log.Printf("BOOTH 已购：%s 读取 %d 个商品、%d 个文件", user, len(saved.Items), files)
}

var boothOwnedKindName = map[string]string{"purchase": "已购", "gift": "礼物", "free": "免费下载"}

/* ---------- 对上库里的素材 ---------- */

type boothOwnedLocal struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
	Booth string `json:"booth,omitempty"`
}

type boothOwnedView struct {
	boothOwned
	DownloadDir string `json:"downloadDir,omitempty"` // 唯一已绑定商品文件夹，可直接补下文件
	Status      string `json:"status"`                // bound：库里已有素材绑着这个商品；match：文件名对上了、还没绑；other：对上的素材绑着别的商品；missing：库里没有
	Files       []struct {
		boothOwnedFile
		Have bool `json:"have"` // 库里有同名文件
	} `json:"files"`
	Local []boothOwnedLocal `json:"local,omitempty"` // 绑着这个商品，或文件名对上的素材
}

// ownedFileKey：比较文件名用（不分大小写、全半角）。
func ownedFileKey(name string) string { return foldText(filepath.Base(name)) }

// 只由这些词（加上模型名、版本号）组成的文件名太常见，别的商品里也会有同名文件
var ownedGenericWords = map[string]bool{"texture": true, "textures": true, "material": true, "materials": true, "body": true,
	"hair": true, "fbx": true, "prefab": true, "full": true, "fullset": true, "set": true, "pack": true, "package": true,
	"psd": true, "png": true, "unitypackage": true, "data": true, "files": true, "file": true, "main": true, "assets": true,
	"for": true, "ver": true, "v": true, "sample": true, "readme": true, "manual": true, "option": true, "options": true,
	// 说明类：很多店每个商品都附一个同名的说明包（「SetUpIntroduction.zip」）
	"setup": true, "up": true, "introduction": true, "intro": true, "guide": true, "instruction": true, "instructions": true,
	"howto": true, "how": true, "to": true, "license": true, "terms": true, "notice": true, "document": true, "documents": true,
	"説明書": true, "説明": true, "導入説明書": true, "導入": true, "利用規約": true, "はじめに": true, "说明": true, "使用说明": true, "导入说明": true}

var camelBoundary = regexp.MustCompile(`([a-z])([A-Z])`)

// ownedGenericName：文件名光凭自己认不出是哪个商品（「Manuka.zip」「Texture_v2.zip」这种）。
func ownedGenericName(name string, m *matcher) bool {
	stem := filepath.Base(name)
	for ext := strings.ToLower(filepath.Ext(stem)); ownedArchiveExt[ext] || len(ext) == 4 && isAllDigitsWord(ext[1:]); ext = strings.ToLower(filepath.Ext(stem)) {
		stem = stem[:len(stem)-len(ext)] // .zip、.unitypackage，以及 .7z.001 这种分卷；「_1.0.3」里的 .3 不算扩展名
	}
	stem = trailingVersion.ReplaceAllString(versionWord.ReplaceAllString(stem, " "), " ")
	stem = camelBoundary.ReplaceAllString(stem, "$1 $2") // SetUpIntroduction → Set Up Introduction
	words := strings.Fields(plainQuery(stem))
	letters := 0
	generic := true
	for _, w := range words {
		lw := strings.ToLower(w)
		if !ownedGenericWords[lw] && !isAvatarWord(m, w) && !isAllDigitsWord(lw) {
			generic = false
		}
		letters += len(titleKey(w))
	}
	return generic || letters < 5
}

var ownedArchiveExt = map[string]bool{".zip": true, ".rar": true, ".7z": true, ".unitypackage": true, ".gz": true, ".tgz": true, ".tar": true, ".xz": true}

func isAllDigitsWord(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// ownedTitleLike：库里素材和商品名是不是同一个东西（去掉促销、适配人数等再比）。
// 文件夹里只有一个压缩包时素材标题就是压缩包名（「Kikyo」），商品名在文件夹名里，所以上两层文件夹名也比。
func ownedTitleLike(product string, item *Item) bool {
	names := []string{item.Title}
	dir := item.Dir
	for i := 0; i < 2 && dir != "" && dir != "."; i++ {
		names = append(names, path.Base(dir))
		dir = path.Dir(dir)
	}
	cleaned := cleanTitle(product)
	for _, local := range names {
		if titleScore(cleanTitle(local), product) >= 0.6 || titleScore(cleaned, local) >= 0.6 {
			return true
		}
	}
	return false
}

// 同一个文件名在库里出现在超过这么多个素材里，就不能光凭文件名认
const ownedMaxNameHits = 3

// boothOwnedViews：按下载文件名找库里的素材。调用方持有 lib.mu 读锁；m 要在拿锁之前取（queryMatcher 自己会拿读锁）。
// 光文件名同名不够：文件名太常见（只是模型名等）或者库里很多素材都有时，还要标题像才算。
// vis：这个账号能看到的范围（nil 表示全部）；看不到的素材不列出、也不算「库里有」。
func (lib *library) boothOwnedViews(items []boothOwned, m *matcher, vis *visibility) []boothOwnedView {
	byFile := map[string][]*Item{}
	byBooth := map[string][]*Item{}
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if vis != nil && !vis.allows(lib, item) {
				continue
			}
			if item.Booth != "" {
				byBooth[item.Booth] = append(byBooth[item.Booth], item)
			}
			for _, f := range item.Files {
				if listableOrArchive(f.Name) {
					k := ownedFileKey(f.Name)
					byFile[k] = append(byFile[k], item)
				}
			}
		}
	}
	local := func(item *Item) boothOwnedLocal {
		return boothOwnedLocal{ID: item.ID, Title: item.Title, Path: treePath(item.Root, item.Dir), Booth: item.Booth}
	}
	out := make([]boothOwnedView, 0, len(items))
	for _, it := range items {
		if !vis.streamBoothVisible(lib, it.ID, it.Title) {
			continue
		}
		v := boothOwnedView{boothOwned: it}
		v.DownloadDir = ownedProductDir(byBooth[it.ID])
		v.Files = []struct {
			boothOwnedFile
			Have bool `json:"have"`
		}{} // 没有文件的商品（外部链接等）也给空数组，页面上不会出错
		seen := map[string]bool{}
		for _, item := range byBooth[it.ID] {
			seen[item.ID] = true
			v.Local = append(v.Local, local(item))
		}
		matched, other := 0, 0
		for _, f := range it.Files {
			hits := byFile[ownedFileKey(firstNonEmpty(f.SavedName, f.Name))]
			plain := !ownedGenericName(f.Name, m) && len(hits) <= ownedMaxNameHits
			have := false
			for _, item := range byBooth[it.ID] {
				if containsString(item.BoothImageIDs, f.ID) {
					have = true
					break
				}
			}
			for _, item := range hits {
				if item.Booth != it.ID && (!plain || item.Booth != "") && !ownedTitleLike(it.Title, item) {
					// 文件名太常见、标题也对不上：多半是别的商品里的同名文件；
					// 已经绑着别的商品、标题也不像：是那个商品自己的文件（同一家店每个商品都附的说明包等），不算这个商品「库里有」
					continue
				}
				have = true
				if seen[item.ID] {
					continue
				}
				seen[item.ID] = true
				v.Local = append(v.Local, local(item))
				if item.Booth == "" {
					matched++
				} else if item.Booth != it.ID {
					other++
				}
			}
			if f.Change == "updated" {
				have = false
			}
			if !have && f.Change == "" && len(byBooth[it.ID]) > 0 && listableOrArchive(f.Name) {
				f.Change = "missing"
			}
			v.Files = append(v.Files, struct {
				boothOwnedFile
				Have bool `json:"have"`
			}{f, have})
		}
		switch {
		case len(byBooth[it.ID]) > 0:
			v.Status = "bound"
		case matched > 0:
			v.Status = "match"
		case other > 0:
			v.Status = "other"
		default:
			v.Status = "missing"
		}
		out = append(out, v)
	}
	return out
}

// bindOwned：把文件名对上、还没有商品号的素材绑到对应商品。返回绑上的素材。
func (lib *library) bindOwned(user string, vis *visibility, ids []string) ([]*Item, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	owned := lib.boothOwnedItems(user).Items
	m := lib.queryMatcher() // 拿写锁之前取：它自己要读锁
	lib.mu.Lock()
	if lib.settings.BoothBinds == nil {
		lib.settings.BoothBinds = map[string]string{}
	}
	var bound []*Item
	for _, v := range lib.boothOwnedViews(owned, m, vis) {
		if !want[v.ID] || v.Status != "match" {
			continue
		}
		for _, l := range v.Local {
			item := lib.item(l.ID)
			if item == nil || !needsBooth(item) {
				continue
			}
			lib.settings.BoothBinds[bindKey(item)] = v.ID
			item.Booth = v.ID
			bound = append(bound, item)
		}
	}
	lib.mu.Unlock()
	if len(bound) == 0 {
		return nil, nil
	}
	if err := lib.saveSettings(); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(bound))
	for _, item := range bound {
		keys = append(keys, bindKey(item))
	}
	lib.touchMatch(keys...)
	go ownedFill(lib, bound)
	return bound, nil
}

/* ---------- 下载到 NAS ---------- */

type boothDownload struct {
	Scope       string `json:"-"`
	Base        string `json:"-"`
	Changed     bool   `json:"-"`
	User        string `json:"-"`    // 哪个素材库账号排的（用它的 BOOTH 登录和下载位置；只给它自己看）
	File        string `json:"file"` // downloadables 编号
	Variant     string `json:"-"`    // 免费商品的版本号（下载链接上的 variation_id）
	Target      string `json:"-"`    // 排队时选的下载位置（树路径）；每次下载可以选不同的分类
	Existing    bool   `json:"-"`    // Target 是现有商品目录，不再在里面建商品子目录
	Booth       string `json:"booth"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Status      string `json:"status"` // queued / running / done / skipped / failed
	Error       string `json:"error,omitempty"`
	Message     string `json:"message,omitempty"`     // 重试 / 续传提示
	Route       string `json:"route,omitempty"`       // 当前文件响应实际走的线路：proxy / direct
	RouteReason string `json:"routeReason,omitempty"` // 只记录原因代码，不含签名地址
	Size        int64  `json:"size,omitempty"`
	Got         int64  `json:"got,omitempty"`
	Path        string `json:"path,omitempty"` // 存到了哪（树路径）
	Updated     int64  `json:"updated"`
}

var boothDL = struct {
	sync.Mutex
	list      []*boothDownload
	running   bool
	current   *boothDownload
	curCancel context.CancelFunc // 只停当前这一个（某个账号点「停止」时，别的账号排的照常下）
	speed     float64            // 字节 / 秒
}{}

var boothDownloadClient = &http.Client{Transport: boothNet} // 大文件不设总超时；停止时取消 context

func (lib *library) queueBoothDownloads(user string, fileIDs []string) (int, error) {
	return lib.queueOwnedDownloads(user, fileIDs, false)
}

func (lib *library) queueOwnedDownloads(user string, fileIDs []string, existing bool) (int, error) {
	return lib.queueOwnedDownloadsAt(user, fileIDs, "", existing)
}

// queueOwnedDownloadsAt：at 不为空时下到这个分类（机器人下载免费鸡蛋时由服务器选好），不改账号的默认下载位置。
func (lib *library) queueOwnedDownloadsAt(user string, fileIDs []string, at string, existing bool) (int, error) {
	acct := lib.boothAccount(user)
	if acct.Cookie == "" {
		return 0, errors.New("还没有填 BOOTH 登录 Cookie")
	}
	if at != "" {
		acct.Target = at
	}
	if acct.Target == "" && !existing {
		return 0, errors.New("请先选择下载到哪个文件夹")
	}
	type fileInfo struct {
		booth string
		f     boothOwnedFile
	}
	byFile := map[string]fileInfo{} // 文件编号 → 商品号、文件
	titles := map[string]string{}
	for _, it := range lib.boothOwnedItems(user).Items {
		titles[it.ID] = it.Title
		for _, f := range it.Files {
			byFile[f.ID] = fileInfo{it.ID, f}
		}
	}
	targets := map[string]string{}
	if existing {
		lib.mu.RLock()
		for _, id := range fileIDs {
			if info, ok := byFile[id]; ok {
				targets[id] = lib.ownedBoundDir(info.booth, nil)
				if targets[id] == "" {
					lib.mu.RUnlock()
					return 0, errors.New("无法确定唯一的原商品文件夹，请刷新清单后选择位置")
				}
			}
		}
		lib.mu.RUnlock()
	}
	scope := ""
	bases := map[string]string{}
	if lib.accounts != nil {
		if a := lib.accounts.userByName(user); a != nil {
			scope = storeBrowserProfile(a)
			for _, id := range fileIDs {
				target := acct.Target
				if existing {
					target = targets[id]
				}
				if target == "" || bases[target] != "" {
					continue
				}
				base, err := lib.storeDestination(a, target)
				if err != nil {
					return 0, err
				}
				bases[target] = base
			}
		}
	}
	boothDL.Lock()
	defer boothDL.Unlock()
	added := 0
	for _, id := range fileIDs {
		info, ok := byFile[id]
		if !ok {
			continue
		}
		dup := false
		for _, d := range boothDL.list {
			dup = dup || d.User == user && d.File == id && (d.Status == "queued" || d.Status == "running")
		}
		if dup {
			continue
		}
		target := acct.Target
		if existing {
			target = targets[id]
		}
		boothDL.list = append(boothDL.list, &boothDownload{User: user, Scope: scope, Base: bases[target], File: id, Changed: info.f.Change == "updated", Variant: info.f.Variation, Target: target, Existing: existing, Booth: info.booth, Name: info.f.Name, Title: titles[info.booth], Status: "queued", Updated: time.Now().UnixMilli()})
		added++
	}
	if added > 0 && scope != "" {
		if err := lib.saveBoothQueue(); err != nil {
			boothDL.list = boothDL.list[:len(boothDL.list)-added]
			return 0, errors.New("保存下载队列失败")
		}
	}
	// 保留最近 300 条记录和全部未完成任务
	if n := len(boothDL.list); n > 300 {
		kept := boothDL.list[:0]
		for i, d := range boothDL.list {
			if i >= n-300 || d.Status == "queued" || d.Status == "running" {
				kept = append(kept, d)
			}
		}
		boothDL.list = kept
	}
	if added > 0 && !boothDL.running {
		boothDL.running = true
		go lib.runBoothDownloads()
	}
	return added, nil
}

func (lib *library) runBoothDownloads() {
	for {
		boothDL.Lock()
		var next *boothDownload
		for _, d := range boothDL.list {
			if d.Status == "queued" {
				next = d
				break
			}
		}
		if next == nil {
			boothDL.running, boothDL.speed = false, 0
			boothDL.Unlock()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		next.Status, next.Updated = "running", time.Now().UnixMilli()
		boothDL.current, boothDL.curCancel = next, cancel
		boothDL.Unlock()
		path, size, skipped, err := lib.downloadOwnedFile(ctx, next)
		if err == nil {
			err = lib.recordOwnedDownload(next, filepath.Base(path))
		}
		stopped := ctx.Err() != nil
		cancel()
		boothDL.Lock()
		boothDL.current, boothDL.curCancel = nil, nil
		next.Updated = time.Now().UnixMilli()
		next.Message = ""
		switch {
		case err != nil && stopped:
			next.Status, next.Error = "failed", "已停止"
		case err != nil:
			next.Status, next.Error = "failed", err.Error()
		case skipped:
			next.Status, next.Path, next.Size = "skipped", path, size
		default:
			next.Status, next.Path, next.Size, next.Got = "done", path, size, size
		}
		stopAll := errors.Is(err, errBoothLoggedOut)
		if stopAll {
			// 这个账号的登录失效：它后面排的也不会成功，全部标失败（别的账号照常下）
			for _, d := range boothDL.list {
				if d.Status == "queued" && d.User == next.User {
					d.Status, d.Error = "failed", errBoothLoggedOut.Error()
				}
			}
		}
		if next.Scope != "" {
			_ = lib.saveBoothQueue()
		}
		boothDL.Unlock()
		if stopAll {
			lib.setBoothAccount(next.User, func(a *boothAccount) { a.OK, a.Error = false, errBoothLoggedOut.Error() })
			continue
		}
		var fe *boothFetchError
		if errors.As(err, &fe) {
			// BOOTH 拒绝或连不上：停下，别连着撞
			boothDL.Lock()
			for _, d := range boothDL.list {
				if d.Status == "queued" {
					d.Status, d.Error = "failed", err.Error()
				}
			}
			_ = lib.saveBoothQueue()
			boothDL.Unlock()
		}
	}
}

// ownedFolderName：每个商品一个文件夹（商品名），文件夹名里不能用的字符换掉。
func ownedFolderName(title, booth string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 0x20 {
			return ' '
		}
		return r
	}, cleanTitle(title))
	name = strings.Trim(strings.Join(strings.Fields(name), " "), ". @#")
	if r := []rune(name); len(r) > 80 {
		name = strings.TrimSpace(string(r[:80]))
	}
	if validFolderName(name) != nil {
		name = "BOOTH " + booth
	}
	return name
}

// downloadOwnedFile：下载一个文件到「下载位置/商品名/」。同名同大小已经有了就跳过。
func (lib *library) downloadOwnedFile(ctx context.Context, d *boothDownload) (string, int64, bool, error) {
	if d.Existing {
		if err := lib.checkOwnedExisting(d); err != nil {
			return "", 0, false, err
		}
	}
	acct := lib.boothAccount(d.User)
	target := d.Target
	if target == "" {
		target = acct.Target
	}
	lib.mu.RLock()
	root, rel, err := lib.parseTreePath(target)
	rootDir := ""
	if err == nil {
		rootDir = lib.rootPaths()[root]
	}
	lib.mu.RUnlock()
	if err != nil {
		return "", 0, false, errors.New("下载位置无效，请重新选择")
	}
	baseDir := displayPath(rootDir, rel)
	if st, err := os.Stat(baseDir); err != nil || !st.IsDir() {
		return "", 0, false, errors.New("下载位置的文件夹不在了，请重新选择")
	}
	folder := ownedFolderName(d.Title, d.Booth)
	destDir := filepath.Join(baseDir, folder)
	treeDest := strings.Trim(target+"/"+folder, "/")
	if d.Existing {
		destDir, treeDest = baseDir, target
	}
	result, err := lib.fetchOwnedFile(ctx, d, rootDir, destDir)
	if err != nil {
		return "", 0, false, err
	}
	name, part, got := result.name, result.part, result.size
	if result.skipped && !boothImageExt(strings.ToLower(filepath.Ext(name))) {
		return treeDest + "/" + name, got, true, nil
	}
	beginOwnWrite()
	err = func() error {
		fileOpsMu.Lock()
		defer fileOpsMu.Unlock()
		if d.Existing {
			if err := lib.checkOwnedExisting(d); err != nil {
				return err
			}
		}
		if result.skipped {
			info, err := os.Lstat(filepath.Join(destDir, name))
			if err != nil || !info.Mode().IsRegular() || info.Size() != got {
				return errors.New("原文件已变化，请重新下载")
			}
			writeOwnedNote(destDir, d.Title, d.Booth)
			return lib.recordBoothImage(d, name, got)
		}
		if !d.Existing {
			if err := os.MkdirAll(destDir, 0o775); err != nil {
				return err
			}
		}
		writeOwnedNote(destDir, d.Title, d.Booth)
		available, err := freeName(destDir, name)
		if err != nil {
			return err
		}
		name = available
		if err := lib.recordBoothImage(d, name, got); err != nil {
			return err
		}
		return os.Rename(part, filepath.Join(destDir, name))
	}()
	endOwnWrite()
	if err != nil {
		return "", 0, false, describeRenameError(err, name)
	}
	if result.skipped {
		ownedRescan(lib)
		return treeDest + "/" + name, got, true, nil
	}
	os.Remove(filepath.Join(filepath.Dir(part), "meta.json"))
	os.Remove(filepath.Dir(part)) // 只删空目录，不碰别的账号或尚未完成的文件
	log.Printf("BOOTH 已购：下载 #%s %s（%s）", d.Booth, name, formatBytes(got))
	if listableOrArchive(name) {
		lib.bindUploaded(name, got, d.Booth) // 和上传时填了 BOOTH 链接一样：入库后自动绑定、补资料
	}
	ownedRescan(lib)
	return treeDest + "/" + name, got, false, nil
}

// writeOwnedNote：商品文件夹里没有「下载说明.txt」就写一份（商品名 + BOOTH 链接）。
// 只放压缩包的文件夹会被当成分类、每个压缩包各算一个素材；有了说明，整个文件夹算一个素材（不管有几个压缩包和贴图），
// 商品号也能从说明里读到。之后补资料时 BOOTH 资料接着追加在这份说明后面。
func writeOwnedNote(dir, title, booth string) {
	file := filepath.Join(dir, "下载说明.txt")
	if _, err := os.Lstat(file); err == nil {
		return
	}
	text := oneLine(title) + "\r\n\r\nBOOTH：\r\nhttps://booth.pm/ja/items/" + booth + "\r\n"
	if err := os.WriteFile(file, []byte(text), 0o664); err != nil {
		log.Printf("BOOTH 已购：写下载说明失败 %s：%v", file, err)
	}
}

// copyCounting：边写边记进度和速度。
func copyCounting(ctx context.Context, w io.Writer, r io.Reader, d *boothDownload, offset int64) (int64, error) {
	buf := make([]byte, 256<<10)
	total := offset
	lastT, lastN := time.Now(), offset
	defer func() {
		boothDL.Lock()
		d.Got, d.Updated = total, time.Now().UnixMilli()
		boothDL.Unlock()
	}()
	for {
		if ctx.Err() != nil {
			return total, ctx.Err()
		}
		n, err := r.Read(buf)
		if n > 0 {
			written, werr := w.Write(buf[:n])
			total += int64(written)
			if werr != nil {
				return total, werr
			}
			if written != n {
				return total, io.ErrShortWrite
			}
			if now := time.Now(); now.Sub(lastT) >= 500*time.Millisecond {
				boothDL.Lock()
				d.Got, d.Updated = total, now.UnixMilli()
				boothDL.speed = float64(total-lastN) / now.Sub(lastT).Seconds()
				boothDL.Unlock()
				lastT, lastN = now, total
			}
		}
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

/* ---------- 接口 ---------- */

// handleBoothOwned：
//
//	GET  /api/booth-owned                                       登录状态、下载位置、清单（含和库里的对应）、同步和下载进度
//	POST /api/booth-owned {action:"cookie", cookie}              保存登录 Cookie（"" 清除）并测试
//	POST /api/booth-owned {action:"target", target}              下载位置（树路径）
//	POST /api/booth-owned {action:"sync"}                         重新读取已购 / 礼物 / 免费下载
//	POST /api/booth-owned {action:"bind", ids:[商品号]}          文件名对上的素材绑定商品号
//	POST /api/booth-owned {action:"download", files:[文件编号], target?} 下载到 NAS（target：这次选的位置，同时记成默认）
//	POST /api/booth-owned {action:"free", url}                    读免费商品（商品链接或商品号）的文件
//	POST /api/booth-owned {action:"free-download", url, files}   下载免费商品的文件（files 为空 = 全部）
//	POST /api/booth-owned {action:"free-daily", date, mode, page} 每日鸡蛋（日期留空取最新一期）
//	POST /api/booth-owned {action:"free-browse", cat, q, sort, mode, page} 浏览 BOOTH 上的免费商品（VRChat 标签；mode 见 freeModes）
//	POST /api/booth-owned {action:"stop"}                         停止读取和下载
//	POST /api/booth-owned {action:"clear"}                        清掉已结束的下载记录
func (lib *library) handleBoothOwned(w http.ResponseWriter, r *http.Request) {
	me := currentUser(r)
	if me == nil || me.Role == roleGuest {
		writeJSON(w, 403, map[string]string{"error": "访客账号不能使用 BOOTH 已购"})
		return
	}
	// 已购和免费鸡蛋允许普通成员浏览，只认当前账号获发的 BOOTH 图片票据。
	if r.Method == http.MethodGet && r.URL.Query().Has("image") {
		src := lib.catalogMedia.resolve(me, r.URL.Query().Get("image"))
		if catalogImage(src) == "" {
			http.NotFound(w, r)
			return
		}
		lib.serveProductMedia(w, r, src, false)
		return
	}
	user := me.Name
	if me.Role == roleAdmin {
		lib.claimLegacyOwned(user)
	}
	if r.Method == http.MethodPost {
		var body struct {
			AutoSync bool     `json:"autoSync"`
			Action   string   `json:"action"`
			Cookie   string   `json:"cookie"`
			Target   string   `json:"target"`
			Existing bool     `json:"existing"`
			IDs      []string `json:"ids"`
			Files    []string `json:"files"`
			URL      string   `json:"url"`
			Title    string   `json:"title"` // action=suggest-dir：商品名（没缓存商品资料时用）
			Cat      string   `json:"cat"`
			Q        string   `json:"q"`
			Sort     string   `json:"sort"`
			Mode     string   `json:"mode"`
			Page     int      `json:"page"`
			Date     string   `json:"date"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		need := map[string]string{"bind": permBooth, "download": permUpload, "free-download": permUpload, "target": permUpload}[body.Action]
		if need != "" && !me.can(need) {
			writeJSON(w, 403, map[string]string{"error": "这个账号没有「" + permLabels[need] + "」权限，请找管理员开通"})
			return
		}
		switch body.Action {
		case "auto-sync":
			if body.AutoSync && lib.boothAccount(user).Cookie == "" {
				writeJSON(w, 400, map[string]string{"error": "请先连接 BOOTH"})
				return
			}
			if err := lib.setBoothAccount(user, func(a *boothAccount) {
				a.AutoSync = body.AutoSync
				a.AutoOwner = 0
				if body.AutoSync {
					a.AutoOwner = me.Created
				}
			}); err != nil {
				writeJSON(w, 500, map[string]string{"error": "保存自动同步设置失败"})
				return
			}
			if body.AutoSync {
				lib.startBoothOwnedSync(user)
			}
		case "cookie":
			cookie := ""
			if strings.TrimSpace(body.Cookie) != "" {
				var err error
				if cookie, err = parseBoothSession(body.Cookie); err != nil {
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
			}
			if err := lib.setBoothAccount(user, func(a *boothAccount) {
				a.Cookie, a.OK, a.Error, a.Checked = cookie, false, "", 0
				if cookie == "" {
					a.AutoSync = false
					a.AutoOwner = 0
				}
			}); err != nil {
				writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
				return
			}
			lib.catalogRevision.Add(1)
			if cookie == "" {
				lib.stopOwned(user)
				lib.note(r, "settings", "断开 BOOTH 账号")
				break
			}
			lib.note(r, "settings", "连接 BOOTH 账号")
			// 保存后马上读一次列表：既测试登录，也把清单拿回来
			lib.startBoothOwnedSync(user)
		case "target":
			if err := lib.setOwnedTarget(user, body.Target); err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
		case "sync":
			if lib.boothAccount(user).Cookie == "" {
				writeJSON(w, 400, map[string]string{"error": "请先连上 BOOTH 账号"})
				return
			}
			lib.startBoothOwnedSync(user)
		case "bind":
			bound, err := lib.bindOwned(user, lib.visibilityFor(r), body.IDs)
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
				return
			}
			if len(bound) > 0 {
				lib.note(r, "bind", fmt.Sprintf("按 BOOTH 已购文件名绑定 Booth 号：%d 个素材", len(bound)))
				keys := make([]string, 0, len(bound))
				for _, item := range bound {
					keys = append(keys, "bind:"+bindKey(item))
				}
				lib.contrib(r, "bind", fmt.Sprintf("按 BOOTH 已购绑定 Booth 号：%d 个素材", len(bound)), lib.contribs.pts("bind"), keys, nil)
			}
			lib.writeBoothOwned(w, r, map[string]any{"bound": len(bound)})
			return
		case "download":
			if body.Target != "" && !body.Existing { // 普通下载才修改默认分类，补下沿用原商品目录
				if err := lib.setOwnedTarget(user, body.Target); err != nil {
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
			}
			n, err := lib.queueOwnedDownloads(user, body.Files, body.Existing)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if n > 0 {
				lib.note(r, "upload", fmt.Sprintf("从 BOOTH 已购下载 %d 个文件到 NAS", n))
			}
			lib.writeBoothOwned(w, r, map[string]any{"queued": n})
			return
		case "free", "free-download":
			id := parseBoothRef(strings.TrimSpace(body.URL))
			if id == "" {
				writeJSON(w, 400, map[string]string{"error": "看不出商品号：请贴 BOOTH 商品页的链接"})
				return
			}
			if body.Action == "free" {
				it, err := lib.freeLookup(user, id)
				if err != nil {
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
				free := lib.freeView(it, lib.visibilityFor(r))
				if storeMediaEnabled() {
					card := catalogCard{Thumb: it.Thumb}
					for _, image := range it.Images {
						card.Images = append(card.Images, image.Full, image.Thumb)
					}
					free["media"] = lib.catalogMedia.issue(me, []catalogCard{card})
				}
				lib.writeBoothOwned(w, r, map[string]any{"free": free})
				return
			}
			if body.Target != "" && !body.Existing {
				if err := lib.setOwnedTarget(user, body.Target); err != nil {
					writeJSON(w, 400, map[string]string{"error": err.Error()})
					return
				}
			}
			n, err := lib.queueBoothFreeTo(user, id, body.Files, body.Existing)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			if n > 0 {
				lib.note(r, "upload", fmt.Sprintf("从 BOOTH 免费鸡蛋 #%s 下载 %d 个文件到 NAS", id, n))
			}
			lib.writeBoothOwned(w, r, map[string]any{"queued": n})
			return
		case "free-browse", "free-daily":
			var page freePage
			var err error
			out := map[string]any{}
			if body.Action == "free-daily" {
				page, out["daily"], err = lib.browseDaily(r.Context(), user, lib.visibilityFor(r), body.Date, body.Mode, body.Page)
			} else {
				page, err = lib.browseFree(user, lib.visibilityFor(r), body.Cat, body.Q, body.Sort, body.Mode, body.Page)
				out["categories"] = freeCategories
			}
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			out["browse"] = page
			if storeMediaEnabled() {
				images := make([]string, 0, len(page.Cards))
				for _, card := range page.Cards {
					images = append(images, card.Thumb)
				}
				out["media"] = lib.catalogMedia.issue(me, []catalogCard{{Images: images}})
			}
			writeJSON(w, 200, out)
			return
		case "suggest-dir":
			// 预选下载分类：免费鸡蛋用刚读到的标签和类别，已购的用缓存里的商品资料，都没有就只看商品名
			id := parseBoothRef(strings.TrimSpace(body.URL))
			title, tags, category := strings.TrimSpace(body.Title), []string(nil), ""
			boothOwnedState.Lock()
			if st := ownedState(user); st.free != nil && st.free.ID == id {
				title, tags, category = st.free.Title, st.free.Tags, st.free.Category
			}
			boothOwnedState.Unlock()
			lib.mu.RLock()
			if info := lib.boothCache[id]; id != "" && info != nil && info.Status == "ok" && tags == nil {
				if info.Name != "" {
					title = info.Name
				}
				tags, category = info.Tags, info.Category
			}
			lib.mu.RUnlock()
			writeJSON(w, 200, map[string]any{"suggest": lib.suggestDownloadDir(title, tags, category)})
			return
		case "stop":
			lib.stopOwned(user)
		case "clear":
			boothDL.Lock()
			kept := boothDL.list[:0:0]
			for _, d := range boothDL.list {
				if d.User != user || d.Status == "queued" || d.Status == "running" {
					kept = append(kept, d)
				}
			}
			boothDL.list = kept
			boothDL.Unlock()
		default:
			writeJSON(w, 400, map[string]string{"error": "未知操作"})
			return
		}
	} else if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	lib.writeBoothOwned(w, r, nil)
}

// setOwnedTarget：检查下载位置（树路径）是个存在的文件夹，记成这个账号的下载位置。
func (lib *library) setOwnedTarget(user, target string) error {
	lib.mu.RLock()
	root, rel, err := lib.parseTreePath(target)
	dir := ""
	if err == nil {
		dir = displayPath(lib.rootPaths()[root], rel)
	}
	lib.mu.RUnlock()
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return errors.New("文件夹不存在")
	}
	if err := lib.setBoothAccount(user, func(a *boothAccount) { a.Target = strings.Trim(target, "/") }); err != nil {
		return errors.New("保存失败：" + err.Error())
	}
	return nil
}

// stopOwned：停掉这个账号正在读的清单、正在下的和排着的文件（别的账号的不动）。
func (lib *library) stopOwned(user string) {
	boothOwnedState.Lock()
	if st := boothOwnedState.users[user]; st != nil && st.cancel != nil {
		st.cancel()
	}
	boothOwnedState.Unlock()
	boothDL.Lock()
	if boothDL.current != nil && boothDL.current.User == user && boothDL.curCancel != nil {
		boothDL.curCancel()
		boothDL.current.Scope = ""
	}
	for _, d := range boothDL.list {
		if d.User == user && d.Status == "queued" {
			d.Status, d.Error = "failed", "已停止"
		}
	}
	_ = lib.saveBoothQueue()
	boothDL.Unlock()
}

func (lib *library) writeBoothOwned(w http.ResponseWriter, r *http.Request, extra map[string]any) {
	me := currentUser(r)
	user := me.Name
	acct := lib.boothAccount(user)
	saved := lib.boothOwnedItems(user)
	boothOwnedState.Lock()
	st := ownedState(user)
	syncing, message := st.running, st.message
	boothOwnedState.Unlock()
	m := lib.queryMatcher()
	vis := lib.visibilityFor(r)
	lib.mu.RLock()
	views := lib.boothOwnedViews(saved.Items, m, vis)
	lib.mu.RUnlock()
	boothDL.Lock()
	downloads := []boothDownload{}
	active := false
	for i := len(boothDL.list) - 1; i >= 0; i-- { // 新的在前；只给自己排的
		if d := boothDL.list[i]; d.User == user {
			downloads = append(downloads, *d)
			active = active || d.Status == "queued" || d.Status == "running"
		}
	}
	speed := 0.0
	if boothDL.current != nil && boothDL.current.User == user {
		speed = boothDL.speed
	}
	boothDL.Unlock()
	counts := map[string]int{}
	for _, v := range views {
		counts[v.Status]++
	}
	// items 保持 BOOTH 上的顺序（获取时间从新到旧）
	out := map[string]any{
		"autoSync": acct.AutoSync && acct.AutoOwner == me.Created, "hasCookie": acct.Cookie != "", "ok": acct.OK, "checked": acct.Checked, "error": acct.Error,
		"target": acct.Target, "synced": saved.Synced, "syncing": syncing, "message": message,
		"items": views, "counts": counts,
		"downloads": downloads, "downloading": active, "speed": int64(speed),
		"canBind": me.can(permBooth), "canDownload": me.can(permUpload),
	}
	if storeMediaEnabled() && len(views) > 0 {
		images := make([]string, 0, len(views))
		for _, view := range views {
			images = append(images, view.Thumb)
		}
		out["media"] = lib.catalogMedia.issue(me, []catalogCard{{Images: images}})
	}
	for k, v := range extra {
		out[k] = v
	}
	writeJSON(w, 200, out)
}
