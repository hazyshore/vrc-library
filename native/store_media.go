package main

import (
	"net/http"
	"sync"
	"time"
)

// 只给当前账号已经通过可见性筛选的商品图片签发短期票据。
// 客户端不能指定目标地址，目录浏览不把未入库的图片永久写入磁盘。
type catalogMedia struct {
	mu      sync.Mutex
	entries map[string]catalogMediaEntry
	byImage map[catalogMediaKey]string
	order   []string
}

type catalogMediaKey struct {
	owner    string
	streamer bool
	url      string
}

type catalogMediaEntry struct {
	catalogMediaKey
	until time.Time
}

func storeMediaEnabled() bool {
	via, _ := boothNet.transport()
	return boothNet.managedOn.Load() || via != nil
}

func (m *catalogMedia) issue(a *account, cards []catalogCard) map[string]string {
	const limit = 4096
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]catalogMediaEntry)
		m.byImage = make(map[catalogMediaKey]string)
	}
	now := time.Now()
	refs := map[string]string{}
	add := func(raw string) {
		if raw == "" || refs[raw] != "" || len(refs) >= limit {
			return
		}
		// 已购下载进度每 1.5 秒轮询。复用仍有效的票据，让浏览器缓存和在途请求继续生效。
		key := catalogMediaKey{a.Name, a.Streamer, raw}
		if id := m.byImage[key]; id != "" && m.entries[id].until.After(now.Add(time.Minute)) {
			refs[raw] = id
			return
		}
		if !proxiedImageURL(raw) || (catalogImage(raw) == "" && !publicStoreResource(raw)) {
			return
		}
		for len(m.order) > 0 && (len(m.order) >= limit || !m.entries[m.order[0]].until.After(now)) {
			old := m.order[0]
			if k := m.entries[old].catalogMediaKey; m.byImage[k] == old {
				delete(m.byImage, k)
			}
			delete(m.entries, old)
			m.order = m.order[1:]
		}
		id := randomHex(20)
		m.order = append(m.order, id)
		m.entries[id] = catalogMediaEntry{key, now.Add(30 * time.Minute)}
		m.byImage[key] = id
		refs[raw] = id
	}
	for _, card := range cards {
		add(card.Thumb)
		for _, src := range card.Images {
			add(src)
		}
		if card.Body != nil {
			for _, src := range card.Body.Images {
				add(src)
			}
		}
	}
	return refs
}

func (m *catalogMedia) resolve(a *account, id string) string {
	m.mu.Lock()
	entry, ok := m.entries[id]
	m.mu.Unlock()
	if !ok || a == nil || a.Role == roleGuest || entry.owner != a.Name || entry.streamer != a.Streamer || !entry.until.After(time.Now()) {
		return ""
	}
	return entry.url
}

func (lib *library) handleStoreMedia(w http.ResponseWriter, r *http.Request) {
	a := currentUser(r)
	if r.Method != http.MethodGet || !a.can(permBooth) {
		http.NotFound(w, r)
		return
	}
	src := lib.catalogMedia.resolve(a, r.URL.Query().Get("id"))
	if src == "" {
		http.NotFound(w, r)
		return
	}
	lib.serveProductMedia(w, r, src, false)
}
