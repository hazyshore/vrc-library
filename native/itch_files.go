package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var (
	errItchAuth  = errors.New("itch.io 授权已失效，请重新填写 API 密钥")
	errItchLimit = errors.New("itch.io 暂时限制请求，请稍后重试")
	// 密钥只发送到固定 API。下载跳转从一条全新的无认证请求开始。
	itchAPIClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
)

type itchFile struct {
	ID       int64
	Filename string
	Size     int64
	Storage  string
	MD5      string `json:"md5_hash"`
	Updated  string `json:"updated_at"`
	Traits   []string
	Windows  bool `json:"p_windows"`
	Linux    bool `json:"p_linux"`
	Mac      bool `json:"p_osx"`
	Android  bool `json:"p_android"`
}

func (f itchFile) supported() bool {
	if f.ID <= 0 || f.Size <= 0 || f.Size > 1<<40 || f.Storage == "external" || f.Windows || f.Linux || f.Mac || f.Android {
		return false
	}
	for _, trait := range f.Traits {
		switch trait {
		case "p_windows", "p_osx", "p_linux", "p_android":
			return false
		}
	}
	return filepath.IsLocal(f.Filename) && validFolderName(f.Filename) == nil && uploadAllowed(f.Filename, true) == nil
}

func itchGet(ctx context.Context, token, path string, span storeRange) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.itch.io"+path, nil)
	if err != nil {
		return nil, errors.New("itch.io 文件请求无效")
	}
	span.apply(req)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept-Encoding", "identity")
	client := *itchAPIClient
	if strings.HasPrefix(path, "/uploads/") {
		// 文件流的超时按无进度时长计算，避免大包在 30 秒时被截断。
		client.Timeout = 0
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("连接 itch.io 失败")
	}
	switch res.StatusCode {
	case 401, 403:
		res.Body.Close()
		return nil, errItchAuth
	case 429:
		res.Body.Close()
		return nil, errItchLimit
	}
	return res, nil
}

func itchUploads(ctx context.Context, token string, e storeEntry) ([]itchFile, error) {
	if e.GameID <= 0 || e.KeyID <= 0 {
		return nil, errors.New("购买记录缺少项目或授权编号")
	}
	res, err := itchGet(ctx, token, fmt.Sprintf("/games/%d/uploads?download_key_id=%d", e.GameID, e.KeyID), storeRange{})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var body struct {
		Uploads []itchFile
		Errors  []string
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&body) != nil || body.Uploads == nil || len(body.Errors) > 0 {
		return nil, errors.New("读取 itch.io 文件清单失败")
	}
	return body.Uploads, nil
}

type storeReceipt struct {
	Warning                      string `json:"-"`
	Revision, Root, Path, Digest string
	Size                         int64
}

func (lib *library) itchRecords(a *account) (map[string]storeReceipt, error) {
	return readStoreRecords(lib.itchData(a, "files"))
}

func readStoreRecords(path string) (map[string]storeReceipt, error) {
	entries := map[string]storeReceipt{}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return entries, nil
	}
	if err != nil || json.Unmarshal(data, &entries) != nil || entries == nil {
		return nil, errors.New("读取下载记录失败")
	}
	return entries, nil
}

func (f itchFile) recordID(e storeEntry) string { return fmt.Sprintf("%d/%d", e.GameID, f.ID) }
func (f itchFile) revision() string {
	if f.MD5 != "" {
		return "md5:" + strings.ToLower(f.MD5)
	}
	return fmt.Sprintf("%s/%d/%s", f.Filename, f.Size, f.Updated)
}

func (f itchFile) compare(ctx context.Context, lib *library, e storeEntry, old storeReceipt) storeChange {
	key := fmt.Sprintf("%d/%x", e.GameID, sha256.Sum256([]byte(f.recordID(e)+"\x00"+f.revision())))
	return lib.compareStoreFile(ctx, storeChange{Key: key, Name: f.Filename, Product: e.Name, Size: f.Size}, f.revision(), old)
}

func (lib *library) compareStoreFile(ctx context.Context, change storeChange, revision string, old storeReceipt) storeChange {

	switch {
	case old.Path == "":
		change.Kind = "new"
	case old.Revision != revision || old.Size != change.Size:
		change.Kind = "updated"
	default:
		change.Kind = "missing"
		lib.mu.RLock()
		active := slices.Contains(lib.rootPaths(), old.Root)
		lib.mu.RUnlock()
		if active {
			if root, err := os.OpenRoot(old.Root); err == nil {
				defer root.Close()
				if uploadHashMatches(ctx, root, old.Path, old.Size, old.Digest) {
					change.Kind = ""
				}
			}
		}
	}
	return change
}

func (lib *library) storeDestination(a *account, target string) (string, error) {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	root, rel, err := lib.parseTreePath(target)
	if err != nil || !accountVisibility(a).streamPathVisible(lib, target) {
		return "", errors.New("下载分类不可用")
	}
	base := lib.rootPaths()[root]
	if rel != "" {
		for _, part := range strings.Split(rel, "/") {
			if validFolderName(part) != nil {
				return "", errors.New("无效的下载位置")
			}
			base = filepath.Join(base, part)
			if info, err := os.Lstat(base); err != nil || !info.IsDir() {
				return "", errors.New("下载目录已移动或不可用")
			}
		}
	}
	return base, nil
}

func itchStream(ctx context.Context, token string, e storeEntry, f itchFile, span storeRange) (*http.Response, error) {
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&15 | 64
	id[8] = id[8]&63 | 128
	uuid := fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	res, err := itchGet(ctx, token, fmt.Sprintf("/uploads/%d/download?download_key_id=%d&uuid=%s", f.ID, e.KeyID, uuid), span)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		next, err := res.Location()
		res.Body.Close()
		if err != nil {
			return nil, errors.New("下载地址已失效")
		}
		if _, err = safeSourceURL(next.String()); err != nil {
			return nil, errors.New("下载地址无效")
		}
		client := *sourceHTTP
		// 仅受信任的 itch.io 文件域名可以走已有代理，其余跳转逐跳验证公网地址。
		if strings.HasSuffix(strings.ToLower(next.Hostname()), ".itch.zone") {
			client.Transport = boothNet
			client.CheckRedirect = func(to *http.Request, via []*http.Request) error {
				if _, err := safeSourceURL(to.URL.String()); err != nil || len(via) >= 4 || !strings.HasSuffix(strings.ToLower(to.URL.Hostname()), ".itch.zone") {
					return errors.New("无效的文件跳转")
				}
				return nil
			}
		}
		client.Timeout = 0
		req, err := http.NewRequestWithContext(ctx, "GET", next.String(), nil)
		if err != nil {
			return nil, errors.New("下载地址无效")
		}
		req.Header.Set("Accept-Encoding", "identity")
		span.apply(req)
		res, err = client.Do(req)
		if err != nil {
			return nil, errors.New("无法连接文件服务器")
		}
	}
	return res, nil
}

func (lib *library) downloadItch(ctx context.Context, a *account, target, token string, e storeEntry, f itchFile, progress func(int64)) (storeReceipt, error) {
	if !f.supported() {
		return storeReceipt{}, errors.New("不支持的文件")
	}
	folder := fmt.Sprintf("%s [itch-%d]", sourceGPTClip(ownedFolderName(e.Name, ""), 44), e.GameID)
	if validFolderName(folder) != nil {
		folder = fmt.Sprintf("itch-%d", e.GameID)
	}
	file := storeDownload{ID: f.recordID(e), Progress: progress, Filename: f.Filename, Size: f.Size, MD5: f.MD5, Revision: f.revision(), Folders: []string{folder}}
	return lib.saveStoreDownload(ctx, a, target, e, file, func(ctx context.Context, span storeRange) (*http.Response, error) {
		return itchStream(ctx, token, e, f, span)
	})
}

type storeDownload struct {
	ID                      string
	Progress                func(int64)
	Filename, MD5, Revision string
	Size                    int64
	Folders                 []string
}

// 两家商店共用临时下载、完整性核对、保留旧版和入库逻辑。
func (lib *library) saveStoreDownload(ctx context.Context, a *account, target string, e storeEntry, f storeDownload, open storeOpen) (storeReceipt, error) {
	var empty storeReceipt
	if !lib.currentStoreUser(a, true) {
		return empty, errors.New("账号不可用")
	}
	if f.Size <= 0 || f.Size > 1<<40 || !filepath.IsLocal(f.Filename) || validFolderName(f.Filename) != nil || uploadAllowed(f.Filename, true) != nil {
		return empty, errors.New("不支持的文件")
	}
	for _, folder := range f.Folders {
		if validFolderName(folder) != nil {
			return empty, errors.New("无效的商品目录")
		}
	}
	base, err := lib.storeDestination(a, target)
	if err != nil {
		return empty, err
	}
	lib.mu.RLock()
	root, _, err := lib.parseTreePath(target)
	rootDir := ""
	if err == nil {
		rootDir = lib.rootPaths()[root]
	}
	lib.mu.RUnlock()
	if err != nil {
		return empty, err
	}
	part, digest, err := transferStoreFile(ctx, rootDir, target, a, e, f, open)
	if err != nil {
		return empty, err
	}
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	if current, err := lib.storeDestination(a, target); err != nil || current != base || !lib.currentStoreUser(a, true) {
		return empty, errors.New("下载位置或权限已变更")
	}
	beginOwnWrite()
	defer endOwnWrite()
	dest := base
	for _, folder := range f.Folders {
		dest = filepath.Join(dest, folder)
		if err = os.Mkdir(dest, 0755); err != nil && !os.IsExist(err) {
			return empty, errors.New("创建商品目录失败")
		}
		if info, err := os.Lstat(dest); err != nil || !info.IsDir() {
			return empty, errors.New("商品目录不可用")
		}
	}
	// 同名旧文件和用户自己修改的副本全部保留。重试时复用已写入的相同内容。
	rootFS, err := os.OpenRoot(rootDir)
	if err != nil {
		return empty, errors.New("打开下载目录失败")
	}
	defer rootFS.Close()
	name, err := freeName(dest, f.Filename)
	if err != nil {
		return empty, errors.New("无法选择下载文件名")
	}
	rel, err := filepath.Rel(rootDir, dest)
	if err != nil || !filepath.IsLocal(rel) {
		return empty, errors.New("无效的商品目录")
	}
	rel = filepath.ToSlash(rel)
	if existing := findUploadSibling(ctx, rootFS, rel, f.Size, digest); existing != "" {
		name = filepath.Base(existing)
	} else {
		if ctx.Err() != nil {
			return empty, ctx.Err()
		}
		if err = os.Rename(part, filepath.Join(dest, name)); err != nil {
			return empty, errors.New("保存下载文件失败")
		}
	}
	os.Remove(part)
	os.Remove(filepath.Join(filepath.Dir(part), "meta.json"))
	os.Remove(filepath.Dir(part))
	receipt := storeReceipt{Revision: f.Revision, Root: rootDir, Path: rel + "/" + name, Digest: digest, Size: f.Size}
	if listableOrArchive(name) {
		if err := lib.bindUploadedProduct(name, f.Size, e.URL, a.Name); err != nil {
			// 相同文件已关联时无需再次绑定。
			lib.mu.RLock()
			confirmed := lib.settings.SourceReviews[strings.ToLower(name)+fmt.Sprintf("\x00%d", f.Size)].Confirmed
			lib.mu.RUnlock()
			expected, _ := normalizeSource(sourceCandidate{URL: e.URL})
			if confirmed != expected.ID {
				receipt.Warning = "文件已保存，商品关联失败，请核对同名素材"
			}
		}
	}
	return receipt, nil
}

type storeProgressWriter struct {
	io.Writer
	report   func(int64)
	received int64
	next     time.Time
}

func (w *storeProgressWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.received += int64(n)
	if now := time.Now(); now.After(w.next) {
		w.report(w.received)
		w.next = now.Add(500 * time.Millisecond)
	}
	return n, err
}
