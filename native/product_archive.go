package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const archiveNote = "商品介绍.md"
const archiveMarker = ".vrc-product.json"
const archiveFormat = "vrc-library/markdown-1"

var archiveImageName = regexp.MustCompile(`^[a-f0-9]{64}\.(jpg|png|gif|webp)$`)

type productManifest struct {
	Product  *sourceCandidate  `json:"product,omitempty"`
	Detached bool              `json:"detached,omitempty"`
	Fetched  int64             `json:"fetched"`
	Format   string            `json:"format"`
	Source   string            `json:"source"`
	NoteHash string            `json:"noteHash"`
	Files    map[string]string `json:"files"`
}

type archiveTarget struct {
	coverOnly                   bool
	enabled                     bool
	root, base, folder, key, id string
	rootID                      int
	source                      sourceCandidate
}

// @ 开头的资料夹不参与素材扫描，不会把商品介绍图误认成新素材。
func archiveFolder(item *Item) string {
	if importOwnsDir(item) {
		return "@商品资料"
	}
	if item.Kind != "pair" && item.Kind != "image" {
		return ""
	}
	stem := item.Title
	if len(item.Files) > 0 {
		name := path.Base(item.Files[0].Name)
		stem = pairStem(name, strings.ToLower(path.Ext(name)))
	}
	if stem == "" || strings.ContainsAny(stem, "/\\\x00") {
		return ""
	}
	if len(stem) > 200 {
		stem = fmt.Sprintf("%.28s-%x", stem, sha256.Sum256([]byte(stem)))
	}
	return "@" + stem + "-商品资料"
}

func (lib *library) archiveTargetLocked(item *Item) (archiveTarget, bool) {
	if item == nil || item.Root < 0 || item.Root >= len(lib.rootPaths()) || item.Booth != "" || item.Source == nil || len(item.Parts) != 0 || lib.keepImportOriginalLocked(item) {
		return archiveTarget{}, false
	}
	c := *item.Source
	folder := archiveFolder(item)
	if folder == "" || storeBrowseURL(c.Platform, "", 1) == "" || c.Rejected || c.ID == "" {
		return archiveTarget{}, false
	}
	return archiveTarget{enabled: lib.settings.productOffline(), root: lib.rootPaths()[item.Root], base: item.Base, folder: folder, key: bindKey(item), id: item.ID, rootID: item.Root, source: c}, true
}

func (t archiveTarget) dir() string { return filepath.Join(displayPath(t.root, t.base), t.folder) }

// 资料夹只读写授权路径下的普通目录。拒绝手工放置的符号链接。
func (t archiveTarget) checkBase() error {
	if !filepath.IsLocal(t.folder) || filepath.Base(t.folder) != t.folder {
		return errors.New("无效的资料夹名")
	}
	p := t.root
	if t.base != "" && t.base != "." {
		if !filepath.IsLocal(t.base) {
			return errors.New("素材路径无效")
		}
		for _, part := range strings.Split(filepath.Clean(t.base), string(filepath.Separator)) {
			p = filepath.Join(p, part)
			if err := archiveDirOK(p); err != nil {
				return err
			}
		}
	}
	return nil
}

func archiveDirOK(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return errors.New("资料目录不可为链接或普通文件")
	}
	return nil
}

func archiveFile(path string, limit int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("资料文件不是普通文件或超过大小限制")
	}
	return os.ReadFile(path)
}

func readProductManifest(dir string) (productManifest, error) {
	var m productManifest
	if err := archiveDirOK(dir); err != nil {
		return m, err
	}
	raw, err := archiveFile(filepath.Join(dir, archiveMarker), 2<<20)
	if err != nil || json.Unmarshal(raw, &m) != nil || m.Format != archiveFormat || m.Source == "" {
		return productManifest{}, errors.New("资料夹已存在且不属于素材库，已跳过")
	}
	return m, nil
}

func (t archiveTarget) previous() (productManifest, error) {
	if err := t.checkBase(); err != nil {
		return productManifest{}, err
	}
	dir := t.dir()
	m, err := readProductManifest(dir)
	if os.IsNotExist(err) {
		return productManifest{}, nil
	}
	if err != nil {
		return productManifest{}, err
	}
	data, err := archiveFile(filepath.Join(dir, archiveNote), 4<<20)
	if !os.IsNotExist(err) && (err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != m.NoteHash) {
		return productManifest{}, errors.New("商品介绍.md 已被修改，保留手写内容，请先另存或改名")
	}
	if err := archiveDirOK(filepath.Join(dir, "images")); err != nil && !os.IsNotExist(err) {
		return productManifest{}, err
	}
	return m, nil
}

func archiveImage(dir, name string) string {
	if !archiveImageName.MatchString(name) {
		return ""
	}
	imgDir := filepath.Join(dir, "images")
	if archiveDirOK(imgDir) != nil {
		return ""
	}
	p := filepath.Join(imgDir, name)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > maxProductMedia {
		return ""
	}
	return p
}

func (t archiveTarget) serveImage(w http.ResponseWriter, r *http.Request, src string) bool {
	if t.folder == "" || t.checkBase() != nil {
		return false
	}
	m, err := readProductManifest(t.dir())
	if err != nil || m.Source != t.source.ID || (!t.enabled && t.source.Details != nil && m.Fetched != t.source.Details.Fetched) {
		return false
	}
	name := m.Files[src]
	file := archiveImage(t.dir(), name)
	if file == "" {
		return false
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return false
	}
	var header [512]byte
	n, _ := f.Read(header[:])
	mime := http.DetectContentType(header[:n])
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
	default:
		return false
	}
	if _, err = f.Seek(0, 0); err != nil {
		return false
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, name, st.ModTime(), f)
	return true
}

func archiveCompanion(root string, item *Item) string {
	if item.Kind != "pair" && item.Kind != "image" {
		return ""
	}
	folder := archiveFolder(item)
	if folder == "" {
		return ""
	}
	if _, err := readProductManifest(filepath.Join(displayPath(root, item.Base), folder)); err != nil {
		return ""
	}
	return path.Join(item.Base, folder)
}

func productImageURLs(c sourceCandidate) []string {
	var images []string
	seen := map[string]bool{}
	add := func(raw string) {
		if raw != "" && !seen[raw] && productImage(raw) != "" {
			images = append(images, raw)
			seen[raw] = true
		}
	}
	add(c.Thumb)
	if d := c.Details; d != nil {
		for _, v := range d.Images {
			add(v)
		}
		if d.Body != nil {
			for _, v := range d.Body.Images {
				add(v)
			}
		}
	}
	return images
}

// 保留原格式和动画。相同内容即便在图集和正文有不同地址也只落一份。
func stageArchiveImage(dir string, src io.Reader) (string, error) {
	file, err := os.CreateTemp(dir, ".image-*")
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(src, maxProductMedia+1))
	if err != nil {
		return "", err
	}
	if n == 0 || n > maxProductMedia {
		return "", errors.New("图片为空或超过 64 MiB")
	}
	if _, err = file.Seek(0, 0); err != nil {
		return "", err
	}
	cfg, kind, err := image.DecodeConfig(file)
	ext := map[string]string{"png": "png", "jpeg": "jpg", "webp": "webp", "gif": "gif"}[kind]
	if err != nil || ext == "" || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		return "", errors.New("无法识别商品图")
	}
	name := fmt.Sprintf("%x.%s", hash.Sum(nil), ext)
	if err = file.Close(); err != nil {
		return "", err
	}
	return name, os.Rename(file.Name(), filepath.Join(dir, name))
}

func (lib *library) downloadArchiveImage(ctx context.Context, dir, src string, force bool) (string, error) {
	if !proxiedImageURL(src) {
		return "", errors.New("不支持的图片地址")
	}
	if !force {
		if file, err := os.Open(lib.productCacheFile(src)); err == nil {
			name, err := stageArchiveImage(dir, file)
			file.Close()
			if err == nil {
				return name, nil
			}
		}
	}
	select {
	case productMediaSlots <- struct{}{}:
		defer func() { <-productMediaSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", boothUserAgent)
	client := *sourceImageHTTP
	client.Timeout = 2 * time.Minute
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New(productReadNotice(err))
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("图床返回 HTTP %d", res.StatusCode)
	}
	if res.ContentLength > maxProductMedia {
		return "", errors.New("单张图片超过 64 MiB")
	}
	return stageArchiveImage(dir, res.Body)
}

func archiveFileMatches(file, name string) bool {
	if !archiveImageName.MatchString(name) {
		return false
	}
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxProductMedia+1))
	return err == nil && n <= maxProductMedia && strings.HasPrefix(name, fmt.Sprintf("%x.", h.Sum(nil)))
}

func publishArchiveImage(from, to, name string) error {
	if st, err := os.Lstat(to); err == nil {
		if !st.Mode().IsRegular() || !archiveFileMatches(to, name) {
			return errors.New("同名图片已修改，已保留")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(to), ".product-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	_ = os.Chmod(out.Name(), 0644)
	return os.Rename(out.Name(), to)
}

func (lib *library) publishProduct(t archiveTarget, stage string, m productManifest) error {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	current, ok := lib.archiveTargetLocked(lib.item(t.id))
	allowed := (lib.settings.productOffline() || t.coverOnly && lib.coverNeededLocked(lib.item(t.id))) && !lib.renameHeldLocked(t.id)
	lib.mu.RUnlock()
	if !allowed || !ok || t.root != current.root || t.base != current.base || current.key != t.key || current.source.ID != t.source.ID || current.source.Details != t.source.Details {
		return errors.New("素材或来源已变化，取消本次写入")
	}
	old, err := t.previous()
	if err != nil {
		return err
	}
	beginOwnWrite()
	defer endOwnWrite()
	defer lib.touchWatch(t.rootID, t.base)
	dir := t.dir()
	if old.Format == "" {
		if err = os.Mkdir(dir, 0755); err != nil {
			return err
		}
		if err = writeJSONAtomic(filepath.Join(dir, archiveMarker), productManifest{Format: archiveFormat, Source: t.source.ID}); err != nil {
			return err
		}
	}
	imgDir := filepath.Join(dir, "images")
	if err = os.Mkdir(imgDir, 0755); err != nil && !os.IsExist(err) {
		return err
	}
	if err = archiveDirOK(imgDir); err != nil {
		return err
	}
	kept := map[string]bool{}
	for _, name := range m.Files {
		if kept[name] {
			continue
		}
		if err = publishArchiveImage(filepath.Join(stage, name), filepath.Join(imgDir, name), name); err != nil {
			return err
		}
		kept[name] = true
	}
	note := productMarkdown(t.source, m.Files)
	m.NoteHash = fmt.Sprintf("%x", sha256.Sum256(note))
	if _, err = t.previous(); err != nil {
		return err
	}
	// 下载和复制期间可能已经换绑。发布说明和对应的图片清单前再次确认。
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	latest, valid := lib.archiveTargetLocked(lib.item(t.id))
	if !valid || (!latest.enabled && !t.coverOnly) || latest.source.ID != t.source.ID || latest.source.Details != t.source.Details || latest.folder != t.folder {
		return errors.New("商品关联已变化，取消写入")
	}
	if t.coverOnly {
		if old.NoteHash != "" && old.Source != t.source.ID {
			return errors.New("已有其他商品的离线资料，请先核对来源")
		}
		if old.Source == t.source.ID {
			for src, name := range old.Files {
				if m.Files[src] == "" {
					m.Files[src] = name
				}
			}
			m.NoteHash = old.NoteHash
			m.Product = old.Product
		} else {
			m.NoteHash = ""
			m.Product = nil
		}
		return writeJSONAtomic(filepath.Join(dir, archiveMarker), m)
	}
	target := filepath.Join(dir, archiveNote)
	if old.NoteHash != m.NoteHash || !exists(target) {
		if err = writeBytesAtomic(target, note); err != nil {
			return err
		}
		_ = os.Chmod(target, 0644)
	}
	if err = writeJSONAtomic(filepath.Join(dir, archiveMarker), m); err != nil {
		return err
	}
	for _, name := range old.Files {
		if !kept[name] {
			if p := archiveImage(dir, name); p != "" && archiveFileMatches(p, name) {
				_ = os.Remove(p)
			}
		}
	}
	return nil
}

func (lib *library) archiveProduct(ctx context.Context, t archiveTarget, force bool) error {
	old, err := t.previous()
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(lib.dataDir, ".store-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	m := productManifest{Product: archiveMetadata(t.source), Format: archiveFormat, Source: t.source.ID, Fetched: t.source.Details.Fetched, Files: map[string]string{}}
	var first error
	failures := 0
	urls := productImageURLs(t.source)
	if t.coverOnly {
		if cover := productCover(t.source); cover != "" {
			urls = []string{cover}
		} else {
			return nil
		}
	}
	for _, src := range urls {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		prev := old.Files[src]
		local := archiveImage(t.dir(), prev)
		if local != "" && !force && archiveFileMatches(local, prev) {
			m.Files[src] = prev
			continue
		}
		var name string
		var err error
		if t.source.Details.Imported && src == t.source.Thumb && previewHash.MatchString(t.source.Preview) {
			var file *os.File
			file, err = os.Open(filepath.Join(lib.dataPath("source-previews"), t.source.Preview))
			if err == nil {
				name, err = stageArchiveImage(stage, file)
				file.Close()
			}
		} else {
			name, err = lib.downloadArchiveImage(ctx, stage, src, force)
		}
		if err != nil {
			if first == nil {
				first = err
			}
			failures++
			if local != "" && archiveFileMatches(local, prev) {
				m.Files[src] = prev
			}
			continue
		}
		m.Files[src] = name
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := lib.publishProduct(t, stage, m); err != nil {
		return err
	}
	for src := range m.Files {
		lib.clearProductCacheFile(src)
	}
	if failures > 0 {
		return fmt.Errorf("已写入说明，%d 张图未更新，%w", failures, first)
	}
	return nil
}
