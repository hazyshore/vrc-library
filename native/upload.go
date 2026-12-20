package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// 上传素材：网页里选文件（或拖进页面），分块传到资源库，传完放进指定的分类文件夹。
//   - 分块：每块最多 16 MB（页面默认 8 MB，被反向代理拒绝时自动减半），网络断了从已传的位置接着传；
//   - 先放在授权目录里的隐藏文件夹 .vrc-上传中/<编号>/（扫描跳过以「.」开头的文件夹），传完、大小核对无误后
//     一次改名移到目标文件夹（同一存储空间，瞬间完成），扫描不会看到传了一半的文件；
//   - 目标文件夹里已有同名文件时自动改名「名字 (2).zip」，不覆盖；
//   - 只接受素材常见的类型（压缩包、unitypackage、VRChat 模型 / 世界、图片、说明），文件名不能带路径；
//   - 上传文件夹：每个文件带上它在文件夹里的相对位置（dir），传完建好子文件夹再放进去；文件夹里另外允许
//     Unity 工程文件和常见贴图（解压开的商品）；
//   - 网页先查文件内容，相同的成品可以跳过；同名同大小的不同文件仍可上传；
//   - 选填商品链接：文件发布后记录来源，BOOTH 仍走原有补全流程；
//   - 超过 24 小时没动静的上传自动清掉；需要「上传」权限，授权目录要是「读写」。

const (
	uploadMaxChunk = 16 << 20
	uploadMaxSize  = 64 << 30 // 单个文件最大 64 GB
	uploadStale    = 24 * time.Hour
	uploadDirName  = ".vrc-上传中"
)

var uploadExts = map[string]bool{
	".zip": true, ".rar": true, ".7z": true, ".unitypackage": true, ".vrca": true, ".vrcw": true,
	".gz": true, ".tgz": true, ".tar": true, ".xz": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true,
	".txt": true, ".url": true, ".md": true, ".html": true, ".htm": true, ".pdf": true,
}

// uploadFolderExts：只在上传文件夹时额外允许（解压开的商品里的 Unity 工程文件、贴图源文件）
var uploadFolderExts = map[string]bool{
	".psd": true, ".tga": true, ".tif": true, ".tiff": true, ".bmp": true, ".exr": true, ".hdr": true, ".json": true,
}

type uploadMeta struct {
	Migration bool   `json:"migration,omitempty"`
	ID        string `json:"id"`
	User      string `json:"user"`
	Root      int    `json:"root"`
	Target    string `json:"target"`        // 目标文件夹，相对授权根目录
	Dir       string `json:"dir,omitempty"` // 上传文件夹时：在目标文件夹下的相对位置（「Folder/sub」）
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Digest    string `json:"sha256,omitempty"`
	Product   string `json:"product,omitempty"`
	Booth     string `json:"booth,omitempty"`
	Item      string `json:"item,omitempty"` // 上传到已有素材
	File      string `json:"file,omitempty"`
	Append    bool   `json:"append,omitempty"`
	Created   int64  `json:"created"`
	Updated   int64  `json:"updated"`
	Received  int64  `json:"received"`
}

var uploadMu sync.Mutex // 只串行化新建 / 接续查找，绝不在读网络数据时持有

type uploadLock struct {
	mu   sync.Mutex
	refs int
}

var uploadLocks = struct {
	sync.Mutex
	byDir map[string]*uploadLock
}{byDir: map[string]*uploadLock{}}

// 各上传独立提交：一个卡住的请求不能锁住别的上传。
func lockUpload(dir string, wait bool) (func(), bool) {
	uploadLocks.Lock()
	entry := uploadLocks.byDir[dir]
	if entry == nil {
		entry = &uploadLock{}
		uploadLocks.byDir[dir] = entry
	}
	entry.refs++
	uploadLocks.Unlock()
	drop := func() {
		uploadLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(uploadLocks.byDir, dir)
		}
		uploadLocks.Unlock()
	}
	if wait {
		entry.mu.Lock()
	} else if !entry.mu.TryLock() {
		drop()
		return nil, false
	}
	return func() { entry.mu.Unlock(); drop() }, true
}

type uploadReceipt struct {
	user, name, path string
	sourceWarning    string
	renamed, existed bool
	at               time.Time
}
type uploadReceiptKey struct {
	lib *library
	id  string
}

var uploadReceipts = struct {
	sync.Mutex
	rows map[uploadReceiptKey]uploadReceipt
}{rows: map[uploadReceiptKey]uploadReceipt{}}

func (lib *library) completedUpload(id, user string) (uploadReceipt, bool) {
	uploadReceipts.Lock()
	defer uploadReceipts.Unlock()
	key := uploadReceiptKey{lib, id}
	value, ok := uploadReceipts.rows[key]
	if ok && time.Since(value.at) > uploadStale {
		delete(uploadReceipts.rows, key)
		return uploadReceipt{}, false
	}
	return value, ok && value.user == user
}

func (lib *library) rememberUpload(id string, value uploadReceipt) {
	uploadReceipts.Lock()
	defer uploadReceipts.Unlock()
	for key, old := range uploadReceipts.rows {
		if time.Since(old.at) > uploadStale {
			delete(uploadReceipts.rows, key)
		}
	}
	uploadReceipts.rows[uploadReceiptKey{lib, id}] = value
}

func (value uploadReceipt) response() map[string]any {
	return map[string]any{"ok": true, "completed": true, "name": value.name, "renamed": value.renamed, "path": value.path, "exists": value.existed, "sourceWarning": value.sourceWarning}
}

// removeUploadDir：Windows 上别的请求正在读 meta.json 时删不掉（排队的下一个文件开始时会读所有会话），稍等重试。
func removeUploadDir(dir string) error {
	err := os.RemoveAll(dir)
	for i := 0; err != nil && i < 30; i++ { // 占用都很短，多试几次比等得久有用
		time.Sleep(5 * time.Millisecond)
		err = os.RemoveAll(dir)
	}
	return err
}

// uploadAllowed：文件名能不能传。分卷（.7z.001、.part1.rar）的扩展名是数字时看前一段。
func uploadAllowed(name string, inFolder ...bool) error {
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return errors.New("文件名为空或太长")
	}
	if strings.ContainsAny(name, "/\\\x00") || name == "." || name == ".." {
		return errors.New("文件名不能带路径")
	}
	if skipName(name) {
		return errors.New("不能上传以「.」「@」「#」开头的文件或系统文件")
	}
	ext := strings.ToLower(filepath.Ext(name))
	if _, err := strconv.Atoi(strings.TrimPrefix(ext, ".")); err == nil && ext != "" {
		ext = strings.ToLower(filepath.Ext(strings.TrimSuffix(name, filepath.Ext(name))))
	}
	if !uploadExts[ext] && !(len(inFolder) > 0 && inFolder[0] && (uploadFolderExts[ext] || unityExts[ext])) {
		return fmt.Errorf("不支持上传 %s 文件（只接受压缩包、unitypackage、图片和说明）", ext)
	}
	return nil
}

// cleanUploadDir：上传文件夹时的相对位置，每一层都要是能用的文件夹名。
func cleanUploadDir(dir string) (string, error) {
	dir = strings.Trim(strings.ReplaceAll(dir, "\\", "/"), "/")
	if dir == "" {
		return "", nil
	}
	parts := strings.Split(dir, "/")
	if len(parts) > 12 || utf8.RuneCountInString(dir) > 500 {
		return "", errors.New("文件夹层数太多或路径太长")
	}
	for _, part := range parts {
		if err := validFolderName(part); err != nil {
			return "", fmt.Errorf("文件夹「%s」：%v", part, err)
		}
	}
	return dir, nil
}

func newUploadID() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func (lib *library) uploadStaging(root int) string {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	if root < 0 || root >= len(lib.rootPaths()) {
		return ""
	}
	return filepath.Join(lib.rootPaths()[root], uploadDirName)
}

func readUploadMeta(dir string) (*uploadMeta, error) {
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return nil, err
	}
	var m uploadMeta
	return &m, json.Unmarshal(data, &m)
}

func writeUploadMeta(dir string, m *uploadMeta) error {
	data, _ := json.Marshal(m)
	return writeBytesAtomic(filepath.Join(dir, "meta.json"), data)
}

// findUpload：按编号找上传（各授权目录的临时文件夹里找），只认自己发起的。
func (lib *library) findUpload(id, user string) (string, *uploadMeta, error) {
	if len(id) != 24 || strings.Trim(id, "0123456789abcdef") != "" {
		return "", nil, errors.New("上传编号不对")
	}
	lib.mu.RLock()
	n := len(lib.rootPaths())
	lib.mu.RUnlock()
	for root := 0; root < n; root++ {
		dir := filepath.Join(lib.uploadStaging(root), id)
		if m, err := readUploadMeta(dir); err == nil {
			if m.User != user {
				return "", nil, errors.New("这不是你发起的上传")
			}
			return dir, m, nil
		}
	}
	return "", nil, errors.New("上传已失效（超过 24 小时没动静会自动清掉），请重新上传")
}

// cleanStaleUploads：清掉超过 24 小时没动静的上传；临时文件夹空了就删掉。
func (lib *library) cleanStaleUploads() {
	lib.mu.RLock()
	n := len(lib.rootPaths())
	lib.mu.RUnlock()
	for root := 0; root < n; root++ {
		base := lib.uploadStaging(root)
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			dir := filepath.Join(base, e.Name())
			if !e.IsDir() { // 分块暂存在会话旁边，取消时才能马上删掉自己的会话文件夹
				if info, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), ".chunk-") && time.Since(info.ModTime()) > uploadStale {
					_ = os.Remove(dir)
				}
				continue
			}
			unlock, ok := lockUpload(dir, false)
			if !ok {
				continue
			}
			m, err := readUploadMeta(dir)
			if err != nil || time.Since(time.Unix(m.Updated, 0)) > uploadStale {
				_ = os.RemoveAll(dir)
			}
			unlock()
		}
		_ = os.Remove(base) // 只有空了才删得掉
	}
}

func uploadUser(r *http.Request) string {
	if a := currentUser(r); a != nil {
		return a.Name
	}
	return "" // 没有账号系统时（只在测试里）
}

// handleUploadStart：普通上传按 target，替换旧文件按 item + file，添加文件按 item + append。
// 网页带内容指纹：同名同大小的不同内容不能共用上传进度。
func (lib *library) handleUploadStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Migration bool   `json:"migration"`
		Target    string `json:"target"`
		Dir       string `json:"dir"`
		Name      string `json:"name"`
		Size      int64  `json:"size"`
		Digest    string `json:"sha256"`
		Product   string `json:"product,omitempty"`
		Booth     string `json:"booth"`
		Item      string `json:"item"`
		File      string `json:"file"`
		Append    bool   `json:"append"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	sub, err := cleanUploadDir(body.Dir)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if body.Migration && (!isAdmin(r) || body.Item != "" || body.Booth != "" || body.Product != "" || sub != "" || body.Append) {
		writeJSON(w, 403, map[string]string{"error": "迁入暂存只供管理员使用"})
		return
	}
	if body.Append && (body.Item == "" || body.File != "" || sub != "" || body.Booth != "" || body.Product != "") {
		writeJSON(w, 400, map[string]string{"error": "添加文件时只需指定素材"})
		return
	}
	if body.Append && (!filepath.IsLocal(body.Name) || strings.ContainsAny(body.Name, `:*?"<>|`)) {
		writeJSON(w, 400, map[string]string{"error": "文件名包含无效字符"})
		return
	}
	if body.Migration && (!importPathOK(body.Name) || strings.Contains(body.Name, "/")) {
		writeJSON(w, 400, map[string]string{"error": "迁入文件名无效"})
		return
	}
	if err := uploadAllowed(body.Name, sub != ""); !body.Migration && err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if body.Size < 0 || body.Size == 0 && !body.Migration || body.Size > uploadMaxSize {
		writeJSON(w, 400, map[string]string{"error": "文件大小不对（单个文件最大 64 GB）"})
		return
	}
	if body.Digest != "" && !validUploadDigest(body.Digest) {
		writeJSON(w, 400, map[string]string{"error": "文件内容指纹无效"})
		return
	}
	body.Digest = strings.ToLower(body.Digest)
	if body.Append {
		item, _, code, err := lib.appendUploadTarget(r, body.Item)
		if err != nil {
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		body.Target = treePath(item.Root, item.Base)
	} else if body.Item != "" { // 替换旧文件：在上传前和完成时分别验证
		item, code, err := lib.replaceCheck(r, body.Item, body.File)
		if err == nil {
			err = replaceNameAllowed(body.Name)
			code = 400
		}
		if err != nil {
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		sub, body.Booth, body.Product = "", "", ""
		body.Target = treePath(item.Root, path.Dir(path.Join(item.Base, body.File)))
	}
	booth, product := "", ""
	if ref := strings.TrimSpace(body.Product); ref != "" {
		if body.Booth != "" {
			writeJSON(w, 400, map[string]string{"error": "请只填写一个商品来源"})
			return
		}
		platform, canonical, bad := canonicalSource(ref)
		if bad != nil {
			writeJSON(w, 400, map[string]string{"error": bad.Error()})
			return
		}
		if platform == "booth" {
			booth = parseBoothRef(canonical)
		} else {
			product = canonical
		}
	} else if strings.TrimSpace(body.Booth) != "" {
		booth = parseBoothRef(body.Booth)
		if booth == "" {
			writeJSON(w, 400, map[string]string{"error": "认不出 BOOTH 商品链接或商品号"})
			return
		}
	}
	if (booth != "" || product != "") && lib.accounts != nil && !currentUser(r).can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "关联商品需要商品来源权限"})
		return
	}
	lib.mu.RLock()
	root, rel, err := lib.parseTreePath(body.Target)
	rootDir := ""
	if err == nil {
		rootDir = lib.rootPaths()[root]
	}
	lib.mu.RUnlock()
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	if info, err := os.Stat(displayPath(rootDir, rel)); err != nil || !info.IsDir() {
		writeJSON(w, 400, map[string]string{"error": "目标文件夹不存在"})
		return
	}
	if free, ok := freeBytes(rootDir); ok && free < uint64(body.Size)+(512<<20) {
		writeJSON(w, 507, map[string]string{"error": fmt.Sprintf("存储空间不够：还剩 %s，这个文件要 %s", formatBytes(int64(free)), formatBytes(body.Size))})
		return
	}
	lib.cleanStaleUploads()
	user := uploadUser(r)
	uploadMu.Lock()
	defer uploadMu.Unlock()
	base := lib.uploadStaging(root)
	// 接着上次的进度
	if entries, err := os.ReadDir(base); !body.Migration && err == nil {
		for _, e := range entries {
			dir := filepath.Join(base, e.Name())
			if m, err := readUploadMeta(dir); err == nil && !m.Migration && m.User == user && (m.Target == rel || body.Append) && m.Dir == sub && m.Name == body.Name && m.Size == body.Size && m.Digest == body.Digest && m.Item == body.Item && m.File == body.File && m.Append == body.Append {
				unlock, ok := lockUpload(dir, false)
				if !ok {
					writeJSON(w, 409, map[string]string{"error": "这个文件正在提交上传块，请稍后重试"})
					return
				}
				if _, current, err := lib.findUpload(m.ID, user); err != nil {
					unlock()
					continue
				} else {
					m = current
				}
				defer unlock()
				if info, err := os.Stat(filepath.Join(dir, "data")); err == nil {
					m.Received, m.Booth, m.Product, m.Updated = info.Size(), booth, product, time.Now().Unix()
					if err := writeUploadMeta(dir, m); err != nil {
						writeJSON(w, 500, map[string]string{"error": "保存续传进度失败"})
						return
					}
					writeJSON(w, 200, map[string]any{"id": m.ID, "received": m.Received, "resumed": m.Received > 0})
					return
				}
			}
		}
	}
	m := &uploadMeta{ID: newUploadID(), User: user, Root: root, Target: rel, Dir: sub, Name: body.Name, Size: body.Size, Digest: body.Digest, Booth: booth, Product: product, Item: body.Item, File: body.File,
		Migration: body.Migration, Append: body.Append, Created: time.Now().Unix(), Updated: time.Now().Unix()}
	dir := filepath.Join(base, m.ID)
	// meta.json 写好之前别的请求的 cleanStaleUploads 会把它当坏数据清掉，先占住这个会话。
	unlock, _ := lockUpload(dir, true)
	defer unlock()
	if err := os.MkdirAll(dir, 0o775); err != nil {
		writeJSON(w, 500, map[string]string{"error": describeRenameError(err, body.Name).Error()})
		return
	}
	f, err := os.Create(filepath.Join(dir, "data"))
	if err == nil {
		f.Close()
		err = writeUploadMeta(dir, m)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		writeJSON(w, 500, map[string]string{"error": describeRenameError(err, body.Name).Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"id": m.ID, "received": 0})
}

// handleUploadChunk：PUT /api/upload/chunk?id=&offset=  请求体是这一块的原始字节；offset 必须等于已收到的大小。
func (lib *library) handleUploadChunk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 PUT"})
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeJSON(w, 400, map[string]string{"error": "offset 不对"})
		return
	}
	id, user := r.URL.Query().Get("id"), uploadUser(r)
	dir, m, err := lib.findUpload(id, user)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": err.Error()})
		return
	}
	limit := min(int64(uploadMaxChunk), m.Size-offset)
	if limit <= 0 {
		writeJSON(w, 400, map[string]string{"error": "超出了文件大小"})
		return
	}
	// 接收网络数据时不持有任何锁。暂存文件放在会话旁边，会话被取消删除后它还在；
	// 不进索引，也只有重新核对会话之后才会写进上传数据。
	chunk, err := os.CreateTemp(filepath.Dir(dir), ".chunk-")
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "无法接收上传块：" + err.Error()})
		return
	}
	defer func() { chunk.Close(); _ = os.Remove(chunk.Name()); _ = os.Remove(filepath.Dir(dir)) }()
	n, err := io.Copy(chunk, io.LimitReader(r.Body, limit+1))
	if err == nil && n > limit {
		writeJSON(w, 400, map[string]string{"error": "这一块太大，或超出了文件大小"})
		return
	}
	if err == nil {
		err = r.Context().Err()
	}
	if err != nil {
		// 408：连接中断，页面可以重传这一块；400 是不会重试的
		writeJSON(w, 408, map[string]string{"error": "这一块没传完：" + err.Error()})
		return
	}
	if _, err = chunk.Seek(0, io.SeekStart); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	unlock, _ := lockUpload(dir, true)
	defer unlock()
	// 接收期间会话可能已被取消
	if _, m, err = lib.findUpload(id, user); err != nil {
		writeJSON(w, 404, map[string]string{"error": "上传已取消或失效"})
		return
	}
	if err := r.Context().Err(); err != nil {
		writeJSON(w, 400, map[string]string{"error": "上传请求已中止"})
		return
	}
	data := filepath.Join(dir, "data")
	info, err := os.Stat(data)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "上传已失效，请重新上传"})
		return
	}
	if offset != info.Size() {
		writeJSON(w, 409, map[string]any{"error": "进度不一致", "received": info.Size()})
		return
	}
	f, err := os.OpenFile(data, os.O_WRONLY|os.O_APPEND, 0o664)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	_, copyErr := io.Copy(f, chunk)
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Truncate(data, offset)
		writeJSON(w, 500, map[string]string{"error": "保存上传块失败：" + copyErr.Error()})
		return
	}
	m.Received, m.Updated = offset+n, time.Now().Unix()
	if err := writeUploadMeta(dir, m); err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"received": m.Received})
}

// A missing HTTP reply does not mean the chunk or file failed to commit.
// Received is published in meta.json only after the chunk has been written.
func (lib *library) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct{ ID string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	user := uploadUser(r)
	if done, ok := lib.completedUpload(body.ID, user); ok {
		writeJSON(w, 200, done.response())
		return
	}
	_, m, err := lib.findUpload(body.ID, user)
	if err == nil {
		writeJSON(w, 200, map[string]int64{"received": m.Received})
	} else if done, ok := lib.completedUpload(body.ID, user); ok {
		writeJSON(w, 200, done.response())
	} else {
		writeJSON(w, 404, map[string]string{"error": err.Error()})
	}
}

// handleUploadFinish：POST /api/upload/finish {id} —— 大小核对无误后移到目标文件夹，同名自动改名。
func (lib *library) handleUploadFinish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	dir, m, err := lib.findUpload(body.ID, uploadUser(r))
	if err != nil {
		if done, ok := lib.completedUpload(body.ID, uploadUser(r)); ok {
			writeJSON(w, 200, done.response())
			return
		}
		writeJSON(w, 404, map[string]string{"error": err.Error()})
		return
	}
	unlock, _ := lockUpload(dir, true)
	defer unlock()
	if _, current, err := lib.findUpload(body.ID, uploadUser(r)); err != nil {
		if done, ok := lib.completedUpload(body.ID, uploadUser(r)); ok {
			writeJSON(w, 200, done.response())
		} else {
			writeJSON(w, 404, map[string]string{"error": "上传已取消或失效"})
		}
		return
	} else {
		m = current
	}
	data := filepath.Join(dir, "data")
	info, err := os.Stat(data)
	if err != nil || info.Size() != m.Size {
		got := int64(0)
		if info != nil {
			got = info.Size()
		}
		writeJSON(w, 409, map[string]any{"error": "文件还没传完", "received": got})
		return
	}
	if m.Migration {
		writeJSON(w, 409, map[string]string{"error": "请在迁库页面确认入库"})
		return
	}
	if m.Item != "" {
		var name, target string
		var code int
		target = m.Target
		if m.Append {
			name, target, code, err = lib.appendUploadedFile(r, m, data)
		} else {
			name, code, err = lib.replaceFile(r, m, data)
		}
		if err != nil {
			writeJSON(w, code, map[string]string{"error": err.Error()})
			return
		}
		result := uploadReceipt{user: m.User, name: name, renamed: name != m.Name, path: treePath(m.Root, path.Join(target, name)), at: time.Now()}
		lib.rememberUpload(body.ID, result)
		_ = removeUploadDir(dir)
		_ = os.Remove(filepath.Dir(dir))
		lib.scheduleUploadRescan()
		writeJSON(w, 200, result.response())
		return
	}
	lib.mu.RLock()
	rootDir := ""
	if m.Root < len(lib.rootPaths()) {
		rootDir = lib.rootPaths()[m.Root]
	}
	lib.mu.RUnlock()
	targetDir := displayPath(rootDir, m.Target)
	if st, err := os.Stat(targetDir); rootDir == "" || err != nil || !st.IsDir() {
		writeJSON(w, 409, map[string]string{"error": "目标文件夹已经不在了（可能被移动或改名），请重新选择位置上传"})
		return
	}
	// 上传文件夹：在目标文件夹下按原样建好子文件夹
	destDir := filepath.Join(targetDir, filepath.FromSlash(m.Dir))
	name := m.Name
	unlockDest := lockUploadDestination(destDir)
	// Another upload can finish after the browser's preflight check.
	if m.Digest != "" && lib.visibilityFor(r) == nil {
		if dest, openErr := os.OpenRoot(destDir); openErr == nil {
			same := findUploadSibling(r.Context(), dest, ".", m.Size, m.Digest)
			dest.Close()
			if same != "" {
				stage, stageErr := os.OpenRoot(dir)
				if stageErr == nil {
					matches := uploadHashMatches(r.Context(), stage, "data", m.Size, m.Digest)
					stage.Close()
					if matches {
						result := uploadReceipt{user: m.User, name: same, path: treePath(m.Root, path.Join(m.Target, m.Dir, same)), existed: true, at: time.Now()}
						lib.rememberUpload(body.ID, result)
						_ = removeUploadDir(dir)
						_ = os.Remove(filepath.Dir(dir))
						unlockDest()
						writeJSON(w, 200, result.response())
						return
					}
				}
			}
		}
	}
	beginOwnWrite()
	if err = os.MkdirAll(destDir, 0o775); err == nil {
		name, err = freeName(destDir, m.Name)
		if err == nil {
			err = os.Rename(data, filepath.Join(destDir, name))
		}
	}
	endOwnWrite()
	unlockDest()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": describeRenameError(err, m.Name).Error(), "retryable": false})
		return
	}
	result := uploadReceipt{user: m.User, name: name, renamed: name != m.Name, path: treePath(m.Root, path.Join(m.Target, m.Dir, name)), at: time.Now()}
	if listableOrArchive(name) && (m.Product != "" || m.Booth != "") {
		if lib.accounts != nil && !currentUser(r).can(permBooth) {
			result.sourceWarning = "商品来源权限已变更"
		} else if m.Product != "" {
			if err := lib.bindUploadedProduct(name, m.Size, m.Product, m.User); err != nil {
				result.sourceWarning = err.Error()
			}
		} else {
			lib.bindUploaded(name, m.Size, m.Booth)
		}
	}
	lib.rememberUpload(body.ID, result)
	_ = removeUploadDir(dir)
	_ = os.Remove(filepath.Dir(dir)) // 临时文件夹空了就删
	log.Printf("上传：%s 传入 %s（%s）", m.User, path.Join(m.Target, m.Dir, name), formatBytes(m.Size))
	lib.scheduleUploadRescan()
	where := m.Target
	if where == "" {
		where = "根目录"
	}
	lib.note(r, "upload", "上传 "+name+"（"+formatBytes(m.Size)+"）到 "+where)
	if listableOrArchive(name) { // 预览图、说明文字不单独计分
		lib.contrib(r, "upload", "上传 "+name, lib.contribs.pts("upload"), []string{fmt.Sprintf("up:%s:%d", m.Name, m.Size)}, nil)
	}
	writeJSON(w, 200, result.response())
}

func lockUploadDestination(dir string) func() {
	key := filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	unlock, _ := lockUpload("destination:"+key, true)
	return unlock
}

// handleUploadCancel：POST /api/upload/cancel {id}
func (lib *library) handleUploadCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	dir, _, err := lib.findUpload(body.ID, uploadUser(r))
	if err == nil {
		unlock, _ := lockUpload(dir, true)
		defer unlock()
		if done, ok := lib.completedUpload(body.ID, uploadUser(r)); ok {
			writeJSON(w, 200, done.response())
			return
		}
		if err := removeUploadDir(dir); err != nil {
			writeJSON(w, 500, map[string]string{"error": "清理取消的上传失败：" + err.Error()})
			return
		}
		_ = os.Remove(filepath.Dir(dir))
	} else if done, ok := lib.completedUpload(body.ID, uploadUser(r)); ok {
		writeJSON(w, 200, done.response())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// freeName：目标文件夹里已有同名文件时改成「名字 (2).zip」。
func freeName(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := name
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(dir, candidate)); os.IsNotExist(err) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
}

func listableOrArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".zip", ".rar", ".7z", ".unitypackage", ".vrca", ".vrcw", ".gz", ".tgz", ".tar", ".xz":
		return true
	}
	return listable(name)
}

var uploadBinds = struct {
	sync.Mutex
	keys  map[string]string // 素材识别键（压缩包名 + 大小）→ 商品号：扫描后立即补资料
	owners map[string]string
	timer *time.Timer
}{keys: map[string]string{}, owners: map[string]string{}}

// 文件落盘后先保存来源，网络读取放到扫描后，避免上传请求等待商店响应。
func (lib *library) bindUploadedProduct(name string, size int64, ref, owner string) error {
	c, err := normalizeSource(sourceCandidate{URL: ref, Evidence: "上传时关联"})
	if err != nil {
		return err
	}
	key := strings.ToLower(name) + "\x00" + strconv.FormatInt(size, 10)
	err = lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		if s.BoothBinds[key] != "" || rows[key].Confirmed != "" {
			return errors.New("有相同文件记录，请在详情里核对来源")
		}
		for _, other := range lib.byID {
			if bindKey(other) == key {
				return errors.New("存在同名同大小的素材，请在详情里核对来源")
			}
		}
		return confirmProduct(s, key, c)
	})
	if err == nil {
		uploadBinds.Lock()
		uploadBinds.keys[key], uploadBinds.owners[key] = ref, owner
		uploadBinds.Unlock()
	}
	return err
}

// bindUploaded：把传上来的压缩包绑定到填的 BOOTH 商品（和「在 BOOTH 上找」的绑定相同，移动、改名后仍认得）。
func (lib *library) bindUploaded(name string, size int64, booth string) {
	key := strings.ToLower(name) + "\x00" + strconv.FormatInt(size, 10)
	lib.mu.Lock()
	if lib.settings.BoothBinds == nil {
		lib.settings.BoothBinds = map[string]string{}
	}
	lib.settings.BoothBinds[key] = booth
	lib.mu.Unlock()
	if err := lib.saveSettings(); err != nil {
		log.Printf("上传：保存 BOOTH 绑定失败：%v", err)
	}
	lib.queueRefresh(key, booth)
}

// queueRefresh：扫描后给这个素材（按识别键）立即补 BOOTH 资料、预览图和介绍；需要配合 scheduleUploadRescan。
func (lib *library) queueRefresh(key, booth string) {
	if key == "" {
		return
	}
	uploadBinds.Lock()
	uploadBinds.keys[key] = booth
	uploadBinds.Unlock()
}

// scheduleUploadRescan：一批文件传完后 3 秒内没有新的就扫描一次；扫描完给绑定了 BOOTH 链接的素材立即补资料。
func (lib *library) scheduleUploadRescan() {
	uploadBinds.Lock()
	defer uploadBinds.Unlock()
	if uploadBinds.timer != nil {
		uploadBinds.timer.Stop()
	}
	uploadBinds.timer = time.AfterFunc(3*time.Second, func() {
		lib.rescan()
		for i := 0; i < 600 && lib.scanBusy(); i++ {
			time.Sleep(time.Second)
		}
		uploadBinds.Lock()
		keys, owners := uploadBinds.keys, uploadBinds.owners
		uploadBinds.owners = map[string]string{}
		uploadBinds.keys = map[string]string{}
		uploadBinds.Unlock()
		if len(keys) == 0 {
			return
		}
		lib.mu.RLock()
		var items []*Item
		seen := map[string]bool{}
		if lib.index != nil {
			for _, item := range lib.index.Items {
				ref := keys[bindKey(item)]
				if ref == "" {
					continue
				}
				if item.Source != nil && item.Source.URL == ref {
					items = append(items, item)
					continue
				}
				if item.Booth == ref && !seen[item.Booth] {
					seen[item.Booth] = true
					items = append(items, item)
				}
			}
		}
		lib.mu.RUnlock()
		for _, item := range items {
			if ref := keys[bindKey(item)]; strings.HasPrefix(ref, "https://") {
				lib.refreshProduct(bindKey(item), ref, owners[bindKey(item)])
				continue
			}
			if _, err := lib.refreshBooth(item); err != nil {
				log.Printf("上传：补 BOOTH 资料失败 #%s：%v", item.Booth, err)
			}
		}
	})
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
}
