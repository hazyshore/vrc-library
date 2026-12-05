package main

// 工程素材清单（桌面版「改模信息 → 素材清单」）：认出一个 Unity 工程里用了素材库的哪些素材。
//
// Unity 导入 unitypackage 时，包里每个文件的 GUID 原样写进工程里的 .meta。素材库在后台读一遍每个 unitypackage
// （单独的和 zip / rar / 7z 里的）的文件表，记下每个包有哪些 GUID（guid-index.json.gz）；桌面版把工程 Assets、
// Packages 里所有 .meta 的 GUID 发过来（POST /desktop-dl/match，凭证见 desktopmatch.go），对上的就是用到的素材。
//   - 包很大时只读前一段（抽样）：tar 里的顺序和 GUID 无关，前面一段就是随机抽样，够认了。
//   - 被三个以上素材共用的 GUID（衣服包里自带的 lilToon、常见插件）不算数，免得一件素材认成一堆。
//   - 对照表按文件路径 + 大小 + 修改时间缓存，换了文件才重读；第一次请求时开始在后台建，页面轮询进度。

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	guidReadLimit   = 64 << 20 // 每个包最多读这么多（压缩后的字节）
	guidMaxPerPkg   = 1500     // 每个包最多记这么多个 GUID
	guidCommonItems = 3        // 这么多个素材都有的 GUID 不算数
)

var guidPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type guidEntry struct {
	Size  int64    `json:"s"`
	MTime int64    `json:"m"`
	GUIDs []string `json:"g,omitempty"`
	Full  bool     `json:"f,omitempty"` // 整个包都读完了（不是抽样）
	Err   string   `json:"e,omitempty"`
}

var guidIdx = struct {
	sync.Mutex
	loaded   bool
	entries  map[string]*guidEntry // 文件绝对路径 → 读到的 GUID
	running  bool
	done     int
	total    int
	version  int // entries 变了就加一
	inv      map[string][]string // GUID → 素材 ID（按 invFor 缓存）
	invFor   [2]int              // 建 inv 时的 version、扫描轮次
	lastSave time.Time
}{}

func (lib *library) guidLoad() {
	if guidIdx.loaded {
		return
	}
	guidIdx.loaded = true
	guidIdx.entries = map[string]*guidEntry{}
	if f, err := os.Open(lib.dataPath("guid-index.json.gz")); err == nil {
		if gz, err := gzip.NewReader(f); err == nil {
			_ = json.NewDecoder(gz).Decode(&guidIdx.entries)
		}
		f.Close()
		if guidIdx.entries == nil {
			guidIdx.entries = map[string]*guidEntry{}
		}
	}
}

// guidSave：调用方持有 guidIdx 锁。
func (lib *library) guidSave() {
	guidIdx.lastSave = time.Now()
	tmp, err := os.CreateTemp(lib.dataDir, ".guid-index-*.tmp")
	if err != nil {
		return
	}
	gz := gzip.NewWriter(tmp)
	err = json.NewEncoder(gz).Encode(guidIdx.entries)
	if cerr := gz.Close(); err == nil {
		err = cerr
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil || os.Rename(tmp.Name(), lib.dataPath("guid-index.json.gz")) != nil {
		os.Remove(tmp.Name())
	}
}

// guidFiles：素材库里所有 unitypackage 和可能装着 unitypackage 的压缩包（绝对路径 → 素材 ID）。调用方持有 lib.mu 读锁。
func (lib *library) guidFiles() map[string][]string {
	out := map[string][]string{}
	if lib.index == nil {
		return out
	}
	for _, item := range lib.index.Items {
		if item.Root >= len(lib.rootPaths()) {
			continue
		}
		base := displayPath(lib.rootPaths()[item.Root], item.Base)
		for _, f := range item.Files {
			if strings.EqualFold(path.Ext(f.Name), ".unitypackage") || listable(f.Name) {
				abs := filepath.Join(base, filepath.FromSlash(f.Name))
				out[abs] = append(out[abs], item.ID)
			}
		}
	}
	return out
}

// guidRefresh：在后台把没读过、改过的文件读一遍（已经在读就不再开）。
// 先在请求里看一遍哪些文件要读（只 stat），都读过就不开后台、页面直接拿到结果。
func (lib *library) guidRefresh() {
	if !guidCheckMu.TryLock() { // 别的请求正在看
		return
	}
	defer guidCheckMu.Unlock()
	guidIdx.Lock()
	lib.guidLoad()
	running := guidIdx.running
	guidIdx.Unlock()
	if running {
		return
	}
	lib.mu.RLock()
	files := lib.guidFiles()
	lib.mu.RUnlock()
	type job struct {
		file        string
		size, mtime int64
	}
	var todo []job
	guidIdx.Lock()
	for f := range guidIdx.entries { // 已经不在素材库里的文件
		if files[f] == nil {
			delete(guidIdx.entries, f)
			guidIdx.version++
		}
	}
	guidIdx.Unlock()
	for file := range files {
		info, err := os.Stat(file)
		if err != nil {
			continue
		}
		guidIdx.Lock()
		cached := guidIdx.entries[file]
		guidIdx.Unlock()
		if cached == nil || cached.Size != info.Size() || cached.MTime != info.ModTime().Unix() {
			todo = append(todo, job{file, info.Size(), info.ModTime().Unix()})
		}
	}
	if len(todo) == 0 {
		return
	}
	sort.Slice(todo, func(i, j int) bool { return todo[i].file < todo[j].file })
	guidIdx.Lock()
	guidIdx.running, guidIdx.done, guidIdx.total = true, 0, len(todo)
	guidIdx.Unlock()
	go func() {
		defer func() {
			guidIdx.Lock()
			guidIdx.running = false
			lib.guidSave()
			guidIdx.Unlock()
		}()
		for _, j := range todo {
			for lib.scanBusy() { // 扫描时先让一让
				time.Sleep(2 * time.Second)
			}
			entry := readFileGUIDs(j.file)
			entry.Size, entry.MTime = j.size, j.mtime
			guidIdx.Lock()
			guidIdx.entries[j.file] = entry
			guidIdx.version++
			guidIdx.done++
			if time.Since(guidIdx.lastSave) > time.Minute {
				lib.guidSave()
			}
			guidIdx.Unlock()
		}
	}()
}

var guidCheckMu sync.Mutex

// readFileGUIDs：一个 unitypackage，或压缩包里所有 unitypackage 的 GUID。
func readFileGUIDs(file string) *guidEntry {
	if strings.EqualFold(filepath.Ext(file), ".unitypackage") {
		f, err := os.Open(file)
		if err != nil {
			return &guidEntry{Err: err.Error()}
		}
		defer f.Close()
		guids, full, err := packageGUIDs(f)
		out := &guidEntry{GUIDs: guids, Full: full}
		if err != nil {
			out.Err = err.Error()
		}
		return out
	}
	pkgs, err := archivePackages(file)
	if err != nil {
		return &guidEntry{Err: err.Error()}
	}
	out := &guidEntry{Full: true}
	seen := map[string]bool{}
	for _, p := range pkgs {
		rc, _, err := openArchiveEntry(file, p.Entry)
		if err != nil {
			out.Err, out.Full = err.Error(), false
			continue
		}
		guids, full, err := packageGUIDs(rc)
		rc.Close()
		if err != nil {
			out.Err = err.Error()
		}
		out.Full = out.Full && full
		for _, g := range guids {
			if !seen[g] {
				seen[g] = true
				out.GUIDs = append(out.GUIDs, g)
			}
		}
	}
	return out
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// packageGUIDs：unitypackage（tar.gz，每个文件一个「GUID/」目录）里的 GUID。读到 guidReadLimit 或 guidMaxPerPkg 就停（full = false）。
func packageGUIDs(r io.Reader) (guids []string, full bool, err error) {
	defer func() {
		if recover() != nil {
			full, err = false, errBadPackage
		}
	}()
	cr := &countingReader{r: r}
	gz, err := gzip.NewReader(cr)
	if err != nil {
		return nil, false, errBadPackage
	}
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return guids, true, nil
		}
		if err != nil {
			return guids, false, errBadPackage
		}
		name := strings.TrimPrefix(h.Name, "./")
		if i := strings.IndexByte(name, '/'); i > 0 {
			name = name[:i]
		}
		if guidPattern.MatchString(name) && !seen[name] {
			seen[name] = true
			guids = append(guids, name)
		}
		if cr.n > guidReadLimit || len(guids) >= guidMaxPerPkg {
			return guids, false, nil
		}
	}
}

var errBadPackage = errors.New("unitypackage 读不了（不是 tar.gz 或文件损坏）")

// guidInverted：GUID → 素材 ID（去掉 guidCommonItems 个以上素材共用的）。调用方持有 lib.mu 读锁和 guidIdx 锁。
func (lib *library) guidInverted() map[string][]string {
	key := [2]int{guidIdx.version, lib.scanRound}
	if guidIdx.inv != nil && guidIdx.invFor == key {
		return guidIdx.inv
	}
	files := lib.guidFiles()
	inv := map[string][]string{}
	for file, e := range guidIdx.entries {
		ids := files[file]
		for _, g := range e.GUIDs {
		next:
			for _, id := range ids {
				for _, have := range inv[g] {
					if have == id {
						continue next
					}
				}
				inv[g] = append(inv[g], id)
			}
		}
	}
	for g, ids := range inv {
		if len(ids) >= guidCommonItems {
			delete(inv, g)
		}
	}
	guidIdx.inv, guidIdx.invFor = inv, key
	return inv
}

type matchedItem struct {
	itemView
	Hits     int    `json:"hits,omitempty"`   // 工程里对上的文件数
	Sample   int    `json:"sample,omitempty"` // 这个素材在对照表里有多少个文件
	Full     bool   `json:"full,omitempty"`   // 对照表读完了整个包（不是抽样）
	Price    string `json:"price,omitempty"`  // BOOTH 价格（「¥ 0」「¥ 500~」）
	ShopURL  string `json:"shopUrl,omitempty"`
	Imported bool   `json:"imported,omitempty"` // 请求里带的（桌面版的导入记录）
}

// projectMatch：guids 是工程里所有 .meta 的 GUID；ids 是桌面版导入记录里的素材 ID（也一起返回资料）。
// 返回 {items, building, done, total}：对照表还在建时 building = true，页面过一会再问。
// r 带着请求的账号（看得到哪些素材按它算）。
// links 为真时结果多一项 links {素材 ID: [工程里属于它的 GUID]}：桌面版写给 Unity 插件，标出 Project 里的素材来源。
func (lib *library) projectMatch(r *http.Request, guids, ids []string, links bool) map[string]any {
	body := struct{ GUIDs, IDs []string }{guids, ids}
	lib.guidRefresh()

	lib.mu.RLock()
	guidIdx.Lock()
	inv := lib.guidInverted()
	hits := map[string]int{}
	owned := map[string][]string{}
	for _, g := range body.GUIDs {
		for _, id := range inv[strings.ToLower(g)] {
			hits[id]++
			if links {
				owned[id] = append(owned[id], g)
			}
		}
	}
	sample, full := map[string]int{}, map[string]bool{}
	if len(hits) > 0 {
		files := lib.guidFiles()
		for file, e := range guidIdx.entries {
			for _, id := range files[file] {
				if hits[id] > 0 {
					if _, seen := sample[id]; !seen {
						full[id] = true
					}
					sample[id] += len(e.GUIDs)
					full[id] = full[id] && e.Full
				}
			}
		}
	}
	building, done, total := guidIdx.running, guidIdx.done, guidIdx.total
	guidIdx.Unlock()

	vis := lib.visibilityFor(r)
	imported := map[string]bool{}
	for _, id := range body.IDs {
		imported[id] = true
	}
	out := []matchedItem{}
	add := func(id string) {
		item := lib.item(id)
		if item == nil || !vis.allows(lib, item) {
			return
		}
		m := matchedItem{itemView: lib.view(item), Hits: hits[item.ID], Sample: sample[item.ID], Full: full[item.ID], Imported: imported[id] || imported[item.ID]}
		if info := lib.boothCache[item.Booth]; item.Booth != "" && info != nil {
			m.Price, m.ShopURL = info.Price, info.ShopURL
		}
		for _, have := range out {
			if have.ID == m.ID {
				return
			}
		}
		out = append(out, m)
	}
	for id := range hits {
		add(id)
	}
	for _, id := range body.IDs {
		add(id)
	}
	lib.mu.RUnlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Hits != out[j].Hits {
			return out[i].Hits > out[j].Hits
		}
		return out[i].Title < out[j].Title
	})
	result := map[string]any{"items": out, "building": building, "done": done, "total": total}
	if links {
		visible := map[string][]string{} // 只给看得到的素材
		for _, m := range out {
			if g := owned[m.ID]; len(g) > 0 {
				visible[m.ID] = g
			}
		}
		result["links"] = visible
	}
	return result
}
