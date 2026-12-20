package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// 上传新版本（素材详情）：用一个新的压缩包替换素材里的旧压缩包，文件走和普通上传一样的分块流程（upload.go）。
//   - 传完、大小核对无误才动旧文件：旧文件进回收站，新文件放到原来的位置，一步失败就全部退回原样；
//   - 新文件保留自己的名字（「有更新」靠文件名里的版本号判断）。名字变了时，同名配对的预览图、下载说明跟着改名，
//     否则它们配不上新压缩包，封面就掉了；
//   - 收藏、BOOTH 绑定、来源核对、成人标记、咒语解锁都按「第一个压缩包名 + 大小」记，换文件后迁到新的键（carryKeys）；
//   - 替换同时是删除，要「上传」和「删除」两个权限，回收站的总开关关着时不允许（不做没有退路的覆盖）；
//   - 入库时间按新文件算，排到列表前面，BOOTH 的更新提示也随之消失；不加贡献值（不是新素材）。
//   - 只换单个文件：解压文件夹、图片包没有压缩包可换；新文件不能是分卷，旧文件是分卷时同一组一起换。

var replaceExts = map[string]bool{
	".zip": true, ".rar": true, ".7z": true, ".unitypackage": true, ".vrca": true, ".vrcw": true,
	".gz": true, ".tgz": true, ".tar": true, ".xz": true,
}

var volumeName = regexp.MustCompile(`(?i)\.(part\d+\.rar|(7z|zip|rar)\.\d{3})$`)

// volumeBase：分卷文件的共同名字（「X.part2.rar」「X.7z.001」→ X），不是分卷时为空。
func volumeBase(name string) string {
	if loc := volumeName.FindStringIndex(name); loc != nil {
		return name[:loc[0]]
	}
	return ""
}

func replaceNameAllowed(name string) error {
	if volumeBase(name) != "" {
		return errors.New("分卷压缩包不能用「上传新版本」：请先合成一个文件，或走普通上传")
	}
	if !replaceExts[strings.ToLower(filepath.Ext(name))] {
		return errors.New("新版本要是压缩包或 unitypackage")
	}
	return nil
}

// replaceCheck：这个账号能不能替换这个素材的这个文件。返回素材和出错时的状态码。
func (lib *library) replaceCheck(r *http.Request, id, file string) (*Item, int, error) {
	if lib.accounts != nil && !currentUser(r).can(permDelete) {
		return nil, 403, errors.New("替换旧版本要有「删除」权限，请找管理员开通")
	}
	if !lib.deleteAllowed() {
		return nil, 403, errors.New("旧版本要进回收站：请在 设置 → 记录与恢复 → 回收站 里打开「允许删除」")
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	item := lib.item(id)
	if item == nil || !lib.visibilityFor(r).allows(lib, item) {
		return nil, 404, errors.New("这个素材已经不在了（可能刚被移动或改名），请刷新后重试")
	}
	if len(item.Parts) > 0 || item.Kind == "extracted" || item.Kind == "pack" || item.Kind == "image" || len(item.Files) == 0 || item.isDownloadImage(file) {
		return nil, 400, errors.New("这个素材没有可以替换的压缩包")
	}
	if !containsString(fileNames(item), file) || strings.Contains(file, "..") {
		return nil, 400, errors.New("这个文件不属于该素材，请刷新后重试")
	}
	if item.Root >= len(lib.rootPaths()) {
		return nil, 409, errors.New("授权目录不存在")
	}
	return item, 200, nil
}

// replacedFiles：要换掉的文件（素材里的名字）：选的那个，是分卷时加上同一组的其它分卷。
func replacedFiles(item *Item, file string) []string {
	base := volumeBase(file)
	if base == "" {
		return []string{file}
	}
	var out []string
	for _, name := range fileNames(item) {
		if volumeBase(name) == base {
			out = append(out, name)
		}
	}
	return out
}

// replaceFile：把传好的 data 换到素材里。调用方已核对过大小。返回新文件的名字。
func (lib *library) replaceFile(r *http.Request, m *uploadMeta, data string) (string, int, error) {
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	item, code, err := lib.replaceCheck(r, m.Item, m.File)
	if err != nil {
		return "", code, err
	}
	lib.mu.RLock()
	scanning := lib.scanning
	rootDir := lib.rootPaths()[item.Root]
	lib.mu.RUnlock()
	if scanning {
		return "", 409, errors.New("正在扫描资源库，扫描完成后再替换")
	}
	// Legacy callers can upload without a preflight. Only identical bytes
	// should refuse a replacement, even when the name and size are unchanged.
	if existing, err := os.OpenRoot(rootDir); err == nil {
		digest, sameSize := uploadFileDigest(r.Context(), existing, path.Join(item.Base, m.File), m.Size)
		existing.Close()
		if sameSize {
			if staged, err := os.OpenRoot(filepath.Dir(data)); err == nil {
				same := uploadHashMatches(r.Context(), staged, filepath.Base(data), m.Size, digest)
				staged.Close()
				if same {
					return "", 400, errors.New("文件内容和当前版本一样，无需替换")
				}
			}
		}
	}
	old := replacedFiles(item, m.File)
	gone := map[string]bool{}
	var trashed []string
	for _, name := range old {
		gone[strings.ToLower(name)] = true
		trashed = append(trashed, path.Join(item.Base, name))
	}
	dir := path.Dir(path.Join(item.Base, m.File))
	if dir == "." {
		dir = ""
	}
	sub := strings.TrimPrefix(strings.TrimPrefix(dir, item.Base), "/") // 文件夹型素材：压缩包在素材里的子文件夹
	absDir := displayPath(rootDir, dir)
	name := m.Name
	if !gone[strings.ToLower(path.Join(sub, name))] { // 同名的旧文件马上要移走，不用改名
		name, err = freeName(absDir, m.Name)
		if err != nil {
			return "", 500, describeRenameError(err, m.Name)
		}
	}
	dest := filepath.Join(absDir, name)

	// 同名配对的素材：文件名决定配对，其余文件跟着新名字
	var follow []moveEntry
	renamed := map[string]string{}
	stem := pairStem(name, strings.ToLower(filepath.Ext(name)))
	if item.Kind == "pair" && stem != item.Title {
		seen := map[string]bool{}
		for _, list := range [][]string{fileNames(item), item.Images, item.Notes} {
			for _, f := range list {
				if seen[f] || gone[strings.ToLower(f)] || !strings.HasPrefix(f, item.Title) {
					continue // 不以原名开头的（如 Booth-商品号-01.jpg）不动
				}
				seen[f] = true
				to, err := freeName(absDir, stem+f[len(item.Title):])
				if err != nil {
					return "", 500, describeRenameError(err, f)
				}
				renamed[f] = to
				follow = append(follow, moveEntry{From: path.Join(dir, f), To: path.Join(dir, to)})
			}
		}
	}

	beginOwnWrite()
	defer endOwnWrite()
	batch, err := lib.moveToTrashWith(item.Root, []trashTarget{{title: item.Title + " · 旧版本 " + path.Base(m.File), paths: trashed}}, false)
	if err != nil {
		undoReplaceTrash(rootDir, batch)
		return "", 500, err
	}
	if err := os.Rename(data, dest); err != nil {
		undoReplaceTrash(rootDir, batch)
		return "", 500, describeRenameError(err, m.Name)
	}
	for i, e := range follow {
		if err := os.Rename(displayPath(rootDir, e.From), displayPath(rootDir, e.To)); err != nil {
			for j := i - 1; j >= 0; j-- {
				_ = os.Rename(displayPath(rootDir, follow[j].To), displayPath(rootDir, follow[j].From))
			}
			_ = os.Rename(dest, data)
			undoReplaceTrash(rootDir, batch)
			return "", 500, describeRenameError(err, item.Title)
		}
	}

	// 名字变了 ID 也变：详情链接、桌面版的导入记录按旧 ID 还能找到
	if item.Kind == "pair" {
		if to := itemID(item.Root, item.Kind, path.Join(dir, stem)); to != item.ID {
			lib.mu.Lock()
			if lib.idAlias == nil {
				lib.idAlias = map[string]string{}
			}
			for from, cur := range lib.idAlias {
				if cur == item.ID {
					lib.idAlias[from] = to
				}
			}
			lib.idAlias[item.ID] = to
			lib.mu.Unlock()
		}
	}
	booth := map[string]string{}
	if item.Booth != "" {
		booth[item.ID] = item.Booth // 商品号本来可能是从旧文件名认出来的，新名字里不一定有
	}
	done := boothRenameDone{ID: item.ID, Title: item.Title, oldKey: bindKey(item), newKey: replacedKey(item, gone, renamed, path.Join(sub, name), m.Size)}
	lib.carryKeys([]boothRenameDone{done}, booth)
	log.Printf("上传新版本：%s 把 %s 换成 %s（%s）", m.User, path.Join(item.Base, m.File), name, formatBytes(m.Size))
	lib.note(r, "upload", fmt.Sprintf("更新「%s」：%s 换成 %s（%s，旧文件进回收站）", item.Title, path.Base(m.File), name, formatBytes(m.Size)))
	return name, 200, nil
}

// replacedKey：换完以后这个素材的识别键（contentKey：排第一的压缩包）。
func replacedKey(item *Item, gone map[string]bool, renamed map[string]string, name string, size int64) string {
	files := []FileEntry{{Name: name, Size: size}}
	for _, f := range item.Files {
		if gone[strings.ToLower(f.Name)] {
			continue
		}
		if to := renamed[f.Name]; to != "" {
			f.Name = to
		}
		files = append(files, f)
	}
	sort.SliceStable(files, func(i, j int) bool { return naturalLess(files[i].Name, files[j].Name) })
	return strings.ToLower(files[0].Name) + "\x00" + strconv.FormatInt(files[0].Size, 10)
}

// undoReplaceTrash：替换没做完，移进回收站的旧文件放回去。
func undoReplaceTrash(rootDir string, batch *trashBatch) {
	if batch == nil {
		return
	}
	for _, rec := range batch.Items {
		for _, e := range rec.Entries {
			if err := os.Rename(displayPath(rootDir, e.To), displayPath(rootDir, e.From)); err != nil {
				log.Printf("上传新版本：放回旧文件失败（还在回收站里）：%v", err)
				return
			}
		}
	}
	_ = os.RemoveAll(displayPath(rootDir, trashBatchDir(batch.ID)))
}
