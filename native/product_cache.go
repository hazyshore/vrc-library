package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const productCacheAge = 30 * 24 * time.Hour

var previewHash = regexp.MustCompile("^[0-9a-f]{64}$")

func productCacheKey(src string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte("product-image\x00"+src)))
}
func (lib *library) productCacheFile(src string) string {
	return filepath.Join(lib.dataPath("source-previews"), productCacheKey(src))
}
func (lib *library) clearProductCacheFile(src string) {
	if src != "" && archiveDirOK(lib.dataPath("source-previews")) == nil {
		_ = os.Remove(lib.productCacheFile(src))
	}
}

func (lib *library) cleanProductCache(manual bool) {
	q := &lib.products
	q.cleanMu.Lock()
	defer q.cleanMu.Unlock()
	lib.mu.RLock()
	limit := int64(lib.settings.productLimit()) << 20
	used := map[string]bool{}
	protected := map[string]bool{}
	for _, rev := range lib.settings.SourceReviews {
		for _, c := range rev.Candidates {
			// 搜图核对的候选封面是另一类缓存，仍在使用的保留。
			if c.Preview != "" && !c.Rejected && (c.Details == nil || c.Details.Imported && c.ID == rev.Confirmed) {
				protected[c.Preview] = true
			}
			if c.ID != rev.Confirmed || c.Rejected {
				continue
			}
			if c.Preview != "" {
				used[c.Preview] = true
			}
			for _, url := range productImageURLs(c) {
				used[productCacheKey(url)] = true
			}
		}
	}
	lib.mu.RUnlock()
	dir := lib.dataPath("source-previews")
	if archiveDirOK(dir) != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cached struct {
		name string
		at   time.Time
		size int64
	}
	var files []cached
	var total int64
	for _, e := range entries {
		if !e.Type().IsRegular() || protected[e.Name()] {
			continue
		}
		st, err := e.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		name := e.Name()
		if !previewHash.MatchString(name) {
			if strings.HasPrefix(name, ".product-") && strings.HasSuffix(name, ".part") && time.Since(st.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		total += st.Size()
		files = append(files, cached{name, st.ModTime(), st.Size()})
	}
	sort.Slice(files, func(i, j int) bool {
		if used[files[i].name] != used[files[j].name] {
			return !used[files[i].name]
		}
		return files[i].at.Before(files[j].at)
	})
	for _, f := range files {
		if !manual && used[f.name] && total <= limit && time.Since(f.at) < productCacheAge {
			continue
		}
		if os.Remove(filepath.Join(dir, f.name)) == nil {
			total -= f.size
		}
	}
	q.mu.Lock()
	q.cacheBytes = total
	q.mu.Unlock()
}
