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
	order   []string
}

type catalogMediaEntry struct {
	owner    string
	streamer bool
	url      string
	until    time.Time
}

func (m *catalogMedia) issue(a *account, cards []catalogCard) map[string]string {
	const limit = 4096
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[string]catalogMediaEntry)
	}
	now := time.Now()
	refs := map[string]string{}
	add := func(raw string) {
		if raw == "" || refs[raw] != "" || len(refs) >= limit || !publicStoreResource(raw) || !proxiedImageURL(raw) {
			return
		}
		for len(m.order) > 0 && (len(m.order) >= limit || !m.entries[m.order[0]].until.After(now)) {
			delete(m.entries, m.order[0])
			m.order = m.order[1:]
		}
		id := randomHex(20)
		m.order = append(m.order, id)
		m.entries[id] = catalogMediaEntry{a.Name, a.Streamer, raw, now.Add(30 * time.Minute)}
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

func (lib *library) handleStoreMedia(w http.ResponseWriter, r *http.Request) {
	a := currentUser(r)
	if r.Method != http.MethodGet || !a.can(permBooth) {
		http.NotFound(w, r)
		return
	}
	m := &lib.catalogMedia
	m.mu.Lock()
	entry, ok := m.entries[r.URL.Query().Get("id")]
	m.mu.Unlock()
	if !ok || entry.owner != a.Name || entry.streamer != a.Streamer || !entry.until.After(time.Now()) {
		http.NotFound(w, r)
		return
	}
	lib.serveProductMedia(w, r, entry.url, false)
}
