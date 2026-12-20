package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// The scan already reads file sizes. Keep a reverse index in memory so an
// upload only opens files with a matching size, including files inside folders.
type uploadIndexedFile struct {
	root     int
	rel      string
	category string
	owner    string
}

func linkUploadFiles(files map[int64][]uploadIndexedFile, items []*Item) {
	exact := map[string]*Item{}
	folders := map[string]*Item{}
	for _, item := range items {
		if !looseUploadItem(item) && item.Base != "" && len(item.Parts) == 0 {
			folders[treePath(item.Root, item.Base)] = item
			continue
		}
		for _, file := range item.Files {
			exact[treePath(item.Root, path.Join(item.Base, file.Name))] = item
		}
		for _, names := range [][]string{item.Images, item.Notes, item.Documents} {
			for _, name := range names {
				exact[treePath(item.Root, path.Join(item.Base, name))] = item
			}
		}
	}
	for _, group := range files {
		for i := range group {
			file := &group[i]
			item := exact[treePath(file.root, file.rel)]
			for dir := path.Dir(file.rel); item == nil && dir != "."; dir = path.Dir(dir) {
				item = folders[treePath(file.root, dir)]
			}
			if item != nil {
				file.category, file.owner = item.Dir, item.ID
			}
		}
	}
}

type uploadCheckRequest struct {
	ID     string `json:"id"`
	Cancel bool   `json:"cancel"`
	Target string `json:"target"`
	Dir    string `json:"dir"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"sha256"`
	Item   string `json:"item"`
	File   string `json:"file"`
	Append bool   `json:"append"`
	Keep   bool   `json:"keep"` // user chose to upload despite a match elsewhere
}

type uploadMatch struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type uploadCheckResult struct {
	Target    *uploadMatch  `json:"target,omitempty"`
	Elsewhere []uploadMatch `json:"elsewhere,omitempty"`
}

type uploadCheckJob struct {
	user   string
	cancel context.CancelFunc
	done   chan struct{}
	result uploadCheckResult
	err    error
}

type uploadCheckJobs struct {
	mu     sync.Mutex
	active int
	jobs   map[string]*uploadCheckJob
}

const (
	uploadCheckTimeout = 30 * time.Minute
	uploadCheckResults = 3
)

func validUploadDigest(digest string) bool {
	decoded, err := hex.DecodeString(digest)
	return err == nil && len(decoded) == sha256.Size
}

func (lib *library) handleUploadCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "需要 POST"})
		return
	}
	var req uploadCheckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "查重请求格式错误"})
		return
	}
	j := &lib.uploadChecks
	if req.ID != "" {
		j.mu.Lock()
		job := j.jobs[req.ID]
		j.mu.Unlock()
		if job == nil || job.user != uploadUser(r) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "查重已结束，请重新检查"})
			return
		}
		if req.Cancel {
			job.cancel()
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		writeUploadCheck(w, req.ID, job)
		return
	}
	sub, err := cleanUploadDir(req.Dir)
	if err == nil {
		err = uploadAllowed(req.Name, sub != "")
	}
	if err != nil || req.Size <= 0 || req.Size > uploadMaxSize || !validUploadDigest(req.Digest) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "查重文件名、大小或内容指纹无效"})
		return
	}
	req.Dir, req.Digest = sub, strings.ToLower(req.Digest)
	target, code, err := lib.checkUploadTarget(r, req)
	if err != nil {
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	roots, candidates := lib.uploadCheckCandidates(r, req, target)
	j.mu.Lock()
	if j.active >= 8 {
		j.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "正在核对其他上传，请稍后重试"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), uploadCheckTimeout)
	id := newUploadID()
	job := &uploadCheckJob{user: uploadUser(r), cancel: cancel, done: make(chan struct{})}
	if j.jobs == nil {
		j.jobs = map[string]*uploadCheckJob{}
	}
	j.jobs[id] = job
	j.active++
	j.mu.Unlock()
	go func() {
		job.result, job.err = compareUpload(ctx, req, roots, target, candidates)
		cancel()
		close(job.done)
		j.mu.Lock()
		j.active--
		j.mu.Unlock()
		time.AfterFunc(2*time.Minute, func() {
			j.mu.Lock()
			delete(j.jobs, id)
			j.mu.Unlock()
		})
	}()
	timer := time.NewTimer(90 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-job.done:
	case <-timer.C:
	case <-r.Context().Done():
		cancel()
		return
	}
	writeUploadCheck(w, id, job)
}

func writeUploadCheck(w http.ResponseWriter, id string, job *uploadCheckJob) {
	select {
	case <-job.done:
		if job.err != nil {
			writeJSON(w, http.StatusConflict, map[string]any{"error": job.err.Error(), "retryable": false})
			return
		}
		writeJSON(w, 200, job.result)
	default:
		writeJSON(w, 200, map[string]string{"id": id})
	}
}

type uploadCheckTarget struct {
	root     int
	base     string
	rel      string
	owner    string
	loose    bool
	replace  string
	siblings bool
}

func (lib *library) checkUploadTarget(r *http.Request, req uploadCheckRequest) (uploadCheckTarget, int, error) {
	if req.Append {
		if req.File != "" || req.Dir != "" {
			return uploadCheckTarget{}, 400, errors.New("添加文件时只需指定素材")
		}
		item, root, code, err := lib.appendUploadTarget(r, req.Item)
		loose := looseUploadItem(&item)
		return uploadCheckTarget{root: item.Root, base: root, rel: item.Base, owner: item.ID, loose: loose, siblings: !loose && lib.visibilityFor(r) == nil}, code, err
	}
	if req.Item != "" {
		item, code, err := lib.replaceCheck(r, req.Item, req.File)
		if err != nil {
			return uploadCheckTarget{}, code, err
		}
		lib.mu.RLock()
		defer lib.mu.RUnlock()
		roots := lib.rootPaths()
		if item.Root < 0 || item.Root >= len(roots) {
			return uploadCheckTarget{}, 409, errors.New("授权目录不存在")
		}
		return uploadCheckTarget{root: item.Root, base: roots[item.Root], rel: item.Base, owner: item.ID, replace: path.Join(item.Base, req.File)}, 200, nil
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	root, rel, err := lib.parseTreePath(req.Target)
	if err != nil {
		return uploadCheckTarget{}, 400, err
	}
	for _, part := range strings.Split(rel, "/") {
		if part != "" && skipName(part) {
			return uploadCheckTarget{}, 404, errors.New("目标分类不可见")
		}
	}
	vis := lib.visibilityFor(r)
	if !vis.streamPathVisible(lib, treePath(root, rel)) {
		return uploadCheckTarget{}, 404, errors.New("目标分类不可见")
	}
	return uploadCheckTarget{root: root, base: lib.rootPaths()[root], rel: rel, siblings: vis == nil}, 200, nil
}

type uploadCheckCandidate struct {
	uploadIndexedFile
	local bool
}

func (lib *library) uploadCheckCandidates(r *http.Request, req uploadCheckRequest, target uploadCheckTarget) (roots []string, candidates []uploadCheckCandidate) {
	if target.replace != "" {
		return nil, nil
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	roots = append([]string(nil), lib.rootPaths()...)
	if lib.index == nil {
		return roots, nil
	}
	vis := lib.visibilityFor(r)
	dir := path.Join(target.rel, req.Dir)
	indexed := lib.index.uploadFiles[req.Size]
	if lib.index.uploadFiles == nil {
		// A saved index is available before the first fresh scan builds the
		// full inventory. Its indexed package sizes are still usable.
		for _, item := range lib.index.Items {
			for _, file := range item.Files {
				if file.Size == req.Size {
					indexed = append(indexed, uploadIndexedFile{item.Root, path.Join(item.Base, file.Name), item.Dir, item.ID})
				}
			}
		}
	}
	for _, file := range indexed {
		if file.root >= len(roots) || file.root >= len(lib.index.Roots) || roots[file.root] != lib.index.Roots[file.root] {
			continue
		}
		sameRoot := file.root == target.root
		sameDir := sameRoot && equalUploadPath(path.Dir(file.rel), dir)
		local := sameDir || (sameRoot && req.Dir == "" && equalUploadPath(file.category, target.rel))
		if target.owner != "" {
			local = sameRoot && (file.owner == target.owner || (!target.loose && equalUploadPath(path.Dir(file.rel), dir)))
		}
		if req.Keep && !local {
			continue
		}
		if vis != nil && (file.owner == "" || !vis.allows(lib, lib.byID[file.owner]) || !vis.streamPathVisible(lib, treePath(file.root, file.rel))) {
			continue
		}
		candidates = append(candidates, uploadCheckCandidate{file, local})
	}
	return roots, candidates
}

func equalUploadPath(a, b string) bool {
	a, b = path.Clean(a), path.Clean(b)
	return a == b || (runtime.GOOS == "windows" && strings.EqualFold(a, b))
}

func compareUpload(ctx context.Context, req uploadCheckRequest, roots []string, target uploadCheckTarget, candidates []uploadCheckCandidate) (uploadCheckResult, error) {
	result := uploadCheckResult{}
	base, err := os.OpenRoot(target.base)
	if err != nil {
		return result, errors.New("无法读取上传目标，请确认素材目录已连接")
	}
	defer base.Close()
	dir, err := filepath.Localize(path.Join(".", target.rel))
	if err != nil {
		return result, errors.New("目标文件夹无效")
	}
	if info, err := base.Stat(dir); err != nil || !info.IsDir() {
		return result, errors.New("目标文件夹已不存在")
	}
	if target.replace != "" {
		if uploadHashMatches(ctx, base, target.replace, req.Size, req.Digest) {
			loc := uploadMatch{treePath(target.root, target.rel), path.Base(target.replace)}
			result.Target = &loc
		}
		if ctx.Err() != nil {
			return result, errors.New("查重超时或已取消，请重试")
		}
		return result, nil
	}
	opened := map[int]*os.Root{target.root: base}
	defer func() {
		for rootID, dir := range opened {
			if rootID != target.root && dir != nil {
				dir.Close()
			}
		}
	}()
	// Same directory first, including new files that the next scan has not seen.
	// For loose materials, the directory is shared with other products.
	// The indexed owners keep those products eligible for the override instead.
	if target.siblings {
		dest := path.Join(target.rel, req.Dir)
		if match := findUploadSibling(ctx, base, dest, req.Size, req.Digest); match != "" {
			loc := uploadMatch{treePath(target.root, cleanUploadCategory(dest)), match}
			result.Target = &loc
			return result, nil
		}
	}
	seen := map[string]bool{}
	for _, local := range []bool{true, false} {
		for _, file := range candidates {
			if ctx.Err() != nil {
				return result, errors.New("查重超时或已取消，请重试")
			}
			if file.local != local {
				continue
			}
			key := treePath(file.root, file.rel)
			if seen[key] {
				continue
			}
			seen[key] = true
			openedRoot, found := opened[file.root]
			if !found {
				openedRoot, _ = os.OpenRoot(roots[file.root])
				opened[file.root] = openedRoot
			}
			if openedRoot == nil || !uploadHashMatches(ctx, openedRoot, file.rel, req.Size, req.Digest) {
				continue
			}
			loc := uploadMatch{treePath(file.root, cleanUploadCategory(path.Dir(file.rel))), path.Base(file.rel)}
			if local {
				result.Target = &loc
				return result, nil
			}
			result.Elsewhere = append(result.Elsewhere, loc)
			if len(result.Elsewhere) == uploadCheckResults {
				return result, nil
			}
		}
	}
	if ctx.Err() != nil {
		return result, errors.New("查重超时或已取消，请重试")
	}
	return result, nil
}

func cleanUploadCategory(dir string) string {
	if dir == "." {
		return ""
	}
	return dir
}

func findUploadSibling(ctx context.Context, root *os.Root, dir string, size int64, digest string) string {
	local, err := filepath.Localize(dir)
	if err != nil {
		return ""
	}
	folder, err := root.Open(local)
	if err != nil {
		return ""
	}
	entries, err := folder.ReadDir(-1)
	folder.Close()
	if err != nil {
		return ""
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ""
		}
		if !entry.Type().IsRegular() || uploadAllowed(entry.Name(), true) != nil {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() != size {
			continue
		}
		if uploadHashMatches(ctx, root, path.Join(dir, entry.Name()), size, digest) {
			return entry.Name()
		}
	}
	return ""
}

func uploadHashMatches(ctx context.Context, root *os.Root, rel string, size int64, digest string) bool {
	sum, ok := uploadFileDigest(ctx, root, rel, size)
	return ok && sum == digest
}

func uploadFileDigest(ctx context.Context, root *os.Root, rel string, size int64) (string, bool) {
	local, err := filepath.Localize(rel)
	if err != nil {
		return "", false
	}
	before, err := root.Lstat(local)
	if err != nil || !before.Mode().IsRegular() || before.Size() != size {
		return "", false
	}
	f, err := root.Open(local)
	if err != nil {
		return "", false
	}
	defer f.Close()
	start, err := f.Stat()
	if err != nil || !os.SameFile(before, start) || start.Size() != size {
		return "", false
	}
	hash := sha256.New()
	n, err := io.Copy(hash, desktopContextReader{ctx: ctx, Reader: io.LimitReader(f, size+1)})
	after, statErr := root.Lstat(local)
	if ctx.Err() != nil || err != nil || statErr != nil || n != size || !os.SameFile(start, after) ||
		after.Size() != size || !start.ModTime().Equal(after.ModTime()) {
		return "", false
	}
	return hex.EncodeToString(hash.Sum(nil)), true
}
