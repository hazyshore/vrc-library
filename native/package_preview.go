package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	packagePreviewVersion   = 2
	maxPackagePreviewPNG    = 1 << 20
	maxPackagePreviewDim    = 512
	maxPackagePreviewScan   = 1 << 30
	maxPackagePreviewSingle = 512 << 20
	maxPackagePreviewPaths  = 100_000
	maxArchiveCoverBytes    = 10 << 20
	maxArchiveCoverPixels   = 16_000_000
)

type packagePreviewJob struct {
	item  *Item
	id    string
	root  int
	base  string
	mtime int64
	files []FileEntry
}

func (j packagePreviewJob) matches(item *Item) bool {
	return item != nil && item.Cover == "" && item.Root == j.root && item.Base == j.base &&
		item.MTime == j.mtime && slices.Equal(item.Files, j.files)
}

type packagePreviewRef struct {
	job   packagePreviewJob
	key   string
	cover bool
}

func packagePreviewPath(dir, key string, cover bool) string {
	if cover {
		return filepath.Join(dir, key+".cover")
	}
	return filepath.Join(dir, key+".png")
}

// 调用方持有 lib.mu。包内图独立于 Cover，BOOTH 仍能按原规则补正式封面。
func (lib *library) packagePreviewFor(item *Item) packagePreviewRef {
	if item == nil || item.Cover != "" {
		return packagePreviewRef{}
	}
	ref := lib.packagePreviews[item.ID]
	if ref.job.root != item.Root || ref.job.base != item.Base {
		return packagePreviewRef{}
	}
	return ref
}

func isPackagePreviewSource(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".unitypackage" || ext == ".zip"
}

func (lib *library) packagePreviewJobs() []packagePreviewJob {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	var jobs []packagePreviewJob
	for _, item := range lib.order {
		if item.Cover != "" || item.Root < 0 || item.Root >= len(lib.rootPaths()) {
			continue
		}
		if slices.ContainsFunc(item.Files, func(file FileEntry) bool { return isPackagePreviewSource(file.Name) }) {
			jobs = append(jobs, packagePreviewJob{item, item.ID, item.Root, item.Base, item.MTime, slices.Clone(item.Files)})
		}
	}
	return jobs
}

func (lib *library) packagePreviewLoop() {
	for range lib.packagePreviewWake {
		lib.updatePackagePreviews()
	}
}

func (lib *library) updatePackagePreviews() {
	dir := lib.dataPath("package-previews")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	jobs := lib.packagePreviewJobs()
	var pending []packagePreviewJob
	// 优先恢复磁盘缓存，让重启后已有的预览不用等未处理的大包。
	for _, job := range jobs {
		if lib.scanBusy() {
			return
		}
		_, key := job.sources(lib.rootPaths()[job.root])
		if info, err := os.Stat(packagePreviewPath(dir, key, true)); err == nil && info.Size() > 0 {
			lib.publishPackagePreview(job, key, true)
			continue
		}
		info, err := os.Stat(packagePreviewPath(dir, key, false))
		if err != nil {
			pending = append(pending, job)
			lib.publishPackagePreview(job, "", false)
		} else if info.Size() > 0 {
			lib.publishPackagePreview(job, key, false)
		} else {
			lib.publishPackagePreview(job, "", false)
		}
	}
	for _, job := range pending {
		if lib.scanBusy() {
			return
		}
		root := lib.rootPaths()[job.root]
		sources, key := job.sources(root)
		if len(sources) == 0 {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		picture, cover, complete := extractPackagePreview(ctx, dir, sources)
		cancel()
		// 读取期间遇到移走、替换或还在复制的包，等下一轮扫描重新处理。
		if _, currentKey := job.sources(root); currentKey != key || !complete {
			continue
		}
		if err := writeBytesAtomic(packagePreviewPath(dir, key, cover), picture); err == nil && len(picture) > 0 {
			lib.publishPackagePreview(job, key, cover)
		}
	}
}

// 路径、大小、纳秒修改时间都进缓存键。空缓存文件记录已检查但没有可用预览。
func (j packagePreviewJob) sources(root string) ([]string, string) {
	hash := sha256.New()
	fmt.Fprintf(hash, "%d\x00", packagePreviewVersion)
	var files []string
	for _, entry := range j.files {
		if !isPackagePreviewSource(entry.Name) {
			continue
		}
		file := displayPath(root, path.Join(j.base, entry.Name))
		info, err := os.Stat(file)
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			fmt.Fprintf(hash, "%s\x00%d\x00%d\x00", file, info.Size(), info.ModTime().UnixNano())
			files = append(files, file)
		}
	}
	return files, hex.EncodeToString(hash.Sum(nil))
}

func (lib *library) publishPackagePreview(job packagePreviewJob, key string, cover bool) {
	lib.mu.Lock()
	defer lib.mu.Unlock()
	item := lib.byID[job.id]
	current := lib.packagePreviews[job.id]
	if item != job.item || !job.matches(item) || (current.key == key && current.cover == cover) {
		return
	}
	if key == "" {
		delete(lib.packagePreviews, job.id)
	} else {
		if lib.packagePreviews == nil {
			lib.packagePreviews = make(map[string]packagePreviewRef)
		}
		job.item = nil
		lib.packagePreviews[job.id] = packagePreviewRef{job, key, cover}
	}
	lib.catalogRevision.Add(1)
}

func (lib *library) servePackagePreview(w http.ResponseWriter, r *http.Request, key string) {
	lib.mu.RLock()
	item := lib.item(r.URL.Query().Get("id"))
	ref := lib.packagePreviewFor(item)
	allowed := lib.visibilityFor(r).allows(lib, item) && key == ref.key
	lib.mu.RUnlock()
	if !allowed {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	dir := lib.dataPath("package-previews")
	source := packagePreviewPath(dir, key, ref.cover)
	if !ref.cover {
		w.Header().Set("Content-Type", "image/png")
	} else if width, _ := strconv.Atoi(r.URL.Query().Get("w")); width == 360 || width == 720 {
		thumb := filepath.Join(dir, fmt.Sprintf("%s-%s-%d.jpg", key, thumbVersion, width))
		if serveCachedThumb(w, r, source, thumb, width, thumbWidths[width]) || r.Context().Err() != nil {
			return
		}
	}
	http.ServeFile(w, r, source)
}

func extractPackagePreview(ctx context.Context, scratch string, files []string) (picture []byte, cover, complete bool) {
	complete = true
	for _, file := range files {
		if ctx.Err() != nil {
			return nil, false, false
		}
		if !strings.EqualFold(filepath.Ext(file), ".zip") {
			continue
		}
		members, closeArchive, err := desktopMembers(file, filepath.Base(file), nil)
		if err != nil {
			if _, ok := err.(*os.PathError); ok {
				complete = false
			}
			continue
		}
		picture := readArchiveCover(ctx, filepath.Base(file), members)
		closeArchive()
		if picture != nil {
			return picture, true, complete
		}
	}
	tarBudget := int64(maxPackagePreviewScan)
	walk := newDesktopArchiveWalk(ctx, scratch)
	walk.bytesLeft = 256 << 20
	for _, ext := range []string{".unitypackage", ".zip"} {
		for _, file := range files {
			if ctx.Err() != nil {
				return nil, false, false
			}
			if !strings.EqualFold(filepath.Ext(file), ext) {
				continue
			}
			if ext == ".unitypackage" {
				f, err := os.Open(file)
				if err != nil {
					complete = false
					continue
				}
				image := readPrefabPreview(ctx, f, &tarBudget)
				f.Close()
				if image != nil {
					return image, false, complete
				}
				continue
			}
			members, closeArchive, err := desktopMembers(file, filepath.Base(file), nil)
			if err != nil {
				if _, ok := err.(*os.PathError); ok {
					complete = false
				}
				continue
			}
			image := zipPrefabPreview(walk, members, 0, &tarBudget)
			closeArchive()
			if image != nil {
				return image, false, complete
			}
		}
	}
	return nil, false, complete && ctx.Err() == nil
}

var leadingArchiveProductID = regexp.MustCompile(`^[0-9]{5,8}[ \t　_【［\[\-]`)

func archiveCoverStem(file string) string {
	stem := pairStem(path.Base(file), strings.ToLower(path.Ext(file)))
	if leadingArchiveProductID.MatchString(stem) {
		stem = strings.TrimLeft(strings.TrimLeft(stem, "0123456789"), " \t　_-")
	}
	return strings.ToLower(cleanTitle(stem))
}

func archiveCoverPath(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = strings.TrimPrefix(name, "./")
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.EqualFold(part, "__MACOSX") || strings.ContainsAny(part, ":\x00") {
			return ""
		}
	}
	return name
}

func readArchiveCover(ctx context.Context, file string, members []desktopMember) []byte {
	// 封面只从 ZIP 根目录或与 UnityPackage 同层的外包文件夹中选，避免把各种贴图当展示图。
	packageStems := make(map[string]map[string]bool)
	for _, member := range members {
		name := archiveCoverPath(member.name)
		if !strings.EqualFold(path.Ext(name), ".unitypackage") || strings.Count(name, "/") > 1 {
			continue
		}
		dir := path.Dir(name)
		if packageStems[dir] == nil {
			packageStems[dir] = make(map[string]bool)
		}
		packageStems[dir][archiveCoverStem(name)] = true
	}
	archiveStem := archiveCoverStem(file)
	var matches [4][]desktopMember
	for _, member := range members {
		name := archiveCoverPath(member.name)
		dir := path.Dir(name)
		if (dir != "." && packageStems[dir] == nil) || member.size <= 0 || member.size > maxArchiveCoverBytes {
			continue
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".png", ".jpg", ".jpeg", ".webp":
		default:
			continue
		}
		stem := archiveCoverStem(name)
		rank := 0
		if stem != archiveStem && !packageStems[dir][stem] {
			switch stem {
			case "cover", "preview", "thumbnail", "封面", "展示图", "预览图", "サムネイル", "商品画像":
				rank = 2
			default:
				continue
			}
		}
		if dir != "." {
			rank++
		}
		matches[rank] = append(matches[rank], member)
	}
	budget := int64(4 * maxArchiveCoverBytes)
	for _, candidates := range matches {
		for _, member := range candidates {
			if ctx.Err() != nil || budget <= 0 {
				return nil
			}
			entry, err := member.open()
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(desktopContextReader{ctx, entry}, min(budget, maxArchiveCoverBytes)+1))
			entry.Close()
			budget -= int64(len(data))
			if err != nil || int64(len(data)) != member.size {
				continue
			}
			config, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || config.Width < 256 || config.Height < 256 || config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > maxArchiveCoverPixels {
				continue
			}
			if format != "png" && format != "jpeg" && format != "webp" {
				continue
			}
			if _, _, err := image.Decode(bytes.NewReader(data)); err == nil {
				return data
			}
		}
	}
	return nil
}

func zipPrefabPreview(walk *desktopArchiveWalk, members []desktopMember, depth int, tarBudget *int64) []byte {
	for _, member := range members {
		if walk.ctx.Err() != nil || *tarBudget <= 0 {
			return nil
		}
		if member.size <= 0 || !strings.EqualFold(path.Ext(member.name), ".unitypackage") {
			continue
		}
		entry, err := member.open()
		if err != nil {
			continue
		}
		image := readPrefabPreview(walk.ctx, entry, tarBudget)
		entry.Close()
		if image != nil {
			return image
		}
	}
	if depth >= desktopArchiveDepth {
		return nil
	}
	for _, member := range members {
		if walk.ctx.Err() != nil || *tarBudget <= 0 || walk.opened >= desktopArchiveCount {
			return nil
		}
		if !strings.EqualFold(path.Ext(member.name), ".zip") {
			continue
		}
		children, closeArchive, err := walk.enter(member)
		if err == nil {
			image := zipPrefabPreview(walk, children, depth+1, tarBudget)
			closeArchive()
			if image != nil {
				return image
			}
		}
	}
	return nil
}

// Unity 用同一 GUID 目录的 pathname 标记资源路径，preview.png 可以排在它前面或后面。
func readPrefabPreview(ctx context.Context, src io.Reader, budget *int64) []byte {
	if *budget <= 0 {
		return nil
	}
	gz, err := gzip.NewReader(desktopContextReader{ctx, src})
	if err != nil {
		return nil
	}
	defer gz.Close()
	limit := min(*budget, maxPackagePreviewSingle)
	limited := &io.LimitedReader{R: gz, N: limit}
	defer func() { *budget -= limit - limited.N }()
	archive := tar.NewReader(limited)
	paths := make(map[string]bool)
	pending := make(map[string][]byte)
	pendingBytes := 0
	for len(paths)+len(pending) < maxPackagePreviewPaths {
		header, err := archive.Next()
		if err != nil {
			return nil
		}
		group, name, ok := strings.Cut(strings.TrimPrefix(header.Name, "./"), "/")
		if !ok || len(group) != 32 || header.Typeflag != tar.TypeReg || header.Size <= 0 {
			continue
		}
		switch {
		case name == "pathname" && header.Size <= 4096:
			data, err := io.ReadAll(archive)
			if err != nil {
				return nil
			}
			prefab := strings.EqualFold(path.Ext(strings.Trim(string(data), "\x00\r\n ")), ".prefab")
			paths[group] = prefab
			if data, found := pending[group]; found {
				delete(pending, group)
				pendingBytes -= len(data)
				if prefab {
					if image := validPrefabPNG(data); image != nil {
						return image
					}
				}
			}
		case name == "preview.png" && header.Size <= maxPackagePreviewPNG:
			prefab, known := paths[group]
			if known && !prefab || !known && pendingBytes+int(header.Size) > 4*maxPackagePreviewPNG {
				continue
			}
			data, err := io.ReadAll(archive)
			if err != nil {
				return nil
			}
			if prefab {
				if image := validPrefabPNG(data); image != nil {
					return image
				}
			} else {
				pendingBytes += len(data) - len(pending[group])
				pending[group] = data
			}
		}
	}
	return nil
}

func validPrefabPNG(data []byte) []byte {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxPackagePreviewDim || cfg.Height > maxPackagePreviewDim {
		return nil
	}
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var clean bytes.Buffer
	if png.Encode(&clean, image) != nil {
		return nil
	}
	return clean.Bytes()
}
