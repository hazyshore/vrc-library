package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Old library information stays in application data, never beside a reused original.
type importMetadata struct {
	Creator  string   `json:"creator,omitempty"`
	Category string   `json:"category,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Note     string   `json:"note,omitempty"`
	Cover    string   `json:"cover,omitempty"`
}

func (m importMetadata) empty() bool {
	return m.Creator == "" && m.Category == "" && len(m.Tags) == 0 && m.Note == "" && m.Cover == ""
}

func (m importMetadata) validate() error {
	if len(m.Creator) > 1024 || len(m.Category) > 1024 || len(m.Note) > 64<<10 || len(m.Tags) > 256 || m.Cover != "" {
		return errors.New("旧库整理信息过长或无效")
	}
	for _, s := range m.Tags {
		if len(s) > 512 {
			return errors.New("旧库标签过长")
		}
	}
	return nil
}

func mergeImportTags(old, added []string) []string {
	out := slices.Clone(old)
	for _, tag := range added {
		tag = strings.TrimSpace(tag)
		if tag != "" && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}

func (lib *library) imported(item *Item) importMetadata {
	if item == nil || len(lib.settings.ImportMetadata) == 0 {
		return importMetadata{}
	}
	return lib.settings.ImportMetadata[importBindingKey(item)]
}

func (s *settings) addImportMetadata(targets map[string]*Item, m importMetadata) {
	if m.empty() {
		return
	}
	s.ImportMetadata = maps.Clone(s.ImportMetadata)
	if s.ImportMetadata == nil {
		s.ImportMetadata = map[string]importMetadata{}
	}
	for _, item := range targets {
		k := importBindingKey(item)
		old := s.ImportMetadata[k]
		old.Creator = firstNonEmpty(old.Creator, m.Creator)
		old.Category = firstNonEmpty(old.Category, m.Category)
		old.Note = firstNonEmpty(old.Note, m.Note)
		old.Cover = firstNonEmpty(old.Cover, m.Cover)
		old.Tags = mergeImportTags(old.Tags, m.Tags)
		s.ImportMetadata[k] = old
	}
}

// Accept only decoded, bounded thumbnails. Re-encode so the stored bytes are
// always an image, even when the selected backup is untrusted.
func (lib *library) saveImportCover(raw []byte) (string, error) {
	invalid := errors.New("旧库封面无效或过大")
	if len(raw) > 2<<20 {
		return "", invalid
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1024 || cfg.Height > 1024 {
		return "", invalid
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", invalid
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return "", invalid
	}
	key := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	dir := lib.dataPath("import-covers")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	name := filepath.Join(dir, key+".jpg")
	if _, err = os.Stat(name); os.IsNotExist(err) {
		err = writeBytesAtomic(name, buf.Bytes())
	}
	return key, err
}

func (lib *library) serveImportCover(w http.ResponseWriter, r *http.Request, key string) {
	if _, err := hex.DecodeString(key); len(key) != 64 || err != nil {
		http.NotFound(w, r)
		return
	}
	lib.mu.RLock()
	it := lib.item(r.URL.Query().Get("id"))
	allowed := it != nil && lib.visibilityFor(r).allows(lib, it) && lib.imported(it).Cover == key
	lib.mu.RUnlock()
	if !allowed {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeFile(w, r, lib.dataPath("import-covers/"+key+".jpg"))
}

func (lib *library) importFavorites(user string, targets map[string]*Item) error {
	if user == "" || lib.accounts == nil {
		return errors.New("请先登录再迁入收藏")
	}
	return lib.accounts.update(user, func(a *account) error {
		for _, item := range targets {
			key := bindKey(item)
			if !slices.Contains(a.Favorites, key) {
				a.Favorites = append(a.Favorites, key)
			}
		}
		return nil
	})
}
