package main

import (
	"archive/zip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 只读压缩包的文件名表，不解压内容：
//   ZIP 读文件末尾的中央目录；RAR 按文件头跳过数据；7z 读末尾的文件表。
// 加密了文件名的 RAR / 7z 读不到，记为失败，不会尝试密码。

const maxListedPaths = 300

var (
	relevantFileExts = map[string]bool{".unitypackage": true, ".prefab": true, ".fbx": true, ".blend": true, ".unity": true, ".zip": true, ".rar": true, ".7z": true, ".vrca": true, ".vrcw": true}
	laterVolume      = regexp.MustCompile(`(?i)(\.part0*([2-9]|[1-9]\d+)\.rar|\.(7z|zip|rar)\.0*([2-9]|[1-9]\d+))$`)
)

type listing struct {
	Size  int64    `json:"s"`
	MTime int64    `json:"m"`
	Err   string   `json:"e,omitempty"`
	Paths []string `json:"p,omitempty"`
	Booth string   `json:"b,omitempty"` // 包里说明文件写的商品号（见 archiveBooth）
	Ver   int      `json:"v,omitempty"`
}

// listingVer：1 起读包里的说明文件找商品号；旧记录的 ZIP / RAR 重新读一次。
const listingVer = 1

// 包里的说明：readme、利用規約之类的 txt / md / html，和 BOOTH 页面的快捷方式 .url。
// 只读前三层里不超过 256 KB 的，每个包最多读 8 个；只读 ZIP 和非固实的 RAR（不用把整个包解出来）。
const (
	maxNoteEntry = 256 << 10
	maxNoteReads = 8
)

var noteEntryExts = map[string]bool{".txt": true, ".url": true, ".md": true, ".html": true, ".htm": true}

func noteEntry(name string, size int64) bool {
	name = strings.Trim(strings.ReplaceAll(name, "\\", "/"), "/")
	return size > 0 && size <= maxNoteEntry && strings.Count(name, "/") < 3 && noteEntryExts[strings.ToLower(path.Ext(name))]
}

// archiveBooth：.url 快捷方式里只有一个商品号时用它；否则各说明文件合起来只出现一个商品号时用它；
// 出现好几个（多半是对应模型、依赖的着色器等）就不认。
func archiveBooth(texts map[string][]byte) string {
	urlIDs, textIDs := map[string]bool{}, map[string]bool{}
	for name, data := range texts {
		target := textIDs
		if strings.EqualFold(path.Ext(name), ".url") {
			target = urlIDs
		}
		for _, m := range boothURL.FindAllSubmatch(data, -1) {
			target[string(m[1])] = true
		}
	}
	for _, ids := range []map[string]bool{urlIDs, textIDs} {
		if len(ids) == 1 {
			for id := range ids {
				return id
			}
		}
		if len(ids) > 1 {
			return ""
		}
	}
	return ""
}

func readEntry(open func() (io.ReadCloser, error)) []byte {
	reader, err := open()
	if err != nil {
		return nil
	}
	defer reader.Close()
	data, _ := io.ReadAll(io.LimitReader(reader, maxNoteEntry))
	return data
}

// listable：分卷只读第一卷；unitypackage、tar.gz 需要整包解压才能看到内容，跳过。
func listable(name string) bool {
	if laterVolume.MatchString(name) {
		return false
	}
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".rar") || strings.HasSuffix(lower, ".7z") ||
		strings.HasSuffix(lower, ".7z.001") || strings.HasSuffix(lower, ".zip.001")
}

func listArchive(file string) (paths []string, booth string, err error) {
	return inspectArchive(file, true, nil)
}

func inspectArchive(file string, readNotes bool, inspectNames func([]string)) (paths []string, booth string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			paths, booth, err = nil, "", fmt.Errorf("压缩包结构无法解析")
		}
	}()
	lower := strings.ToLower(file)
	var names []string
	texts := map[string][]byte{}
	manifests := 0
	readProjectManifest := func(name string, size int64, open func() (io.ReadCloser, error)) {
		if inspectNames == nil || manifests >= 8 || size <= 0 || size > maxNoteEntry {
			return
		}
		clean := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
		dir := path.Dir(clean)
		if path.Base(dir) != "packages" || (path.Base(clean) != "manifest.json" && path.Base(clean) != "vpm-manifest.json") {
			return
		}
		manifests++
		var manifest struct{ Dependencies, Locked map[string]json.RawMessage }
		if json.Unmarshal(readEntry(open), &manifest) != nil {
			return
		}
		for _, sdk := range []string{"com.vrchat.avatars", "com.vrchat.worlds"} {
			if manifest.Dependencies[sdk] != nil || manifest.Locked[sdk] != nil {
				names = append(names, dir+"/"+sdk+"/package.json")
			}
		}
	}
	switch {
	case strings.HasSuffix(lower, ".zip"):
		reader, openErr := zip.OpenReader(file)
		if openErr != nil {
			return nil, "", openErr
		}
		defer reader.Close()
		for _, f := range reader.File {
			name := zipName(f, file)
			names = append(names, name)
			if f.Flags&1 == 0 {
				readProjectManifest(name, int64(f.UncompressedSize64), f.Open)
			}
			if readNotes && len(texts) < maxNoteReads && noteEntry(name, int64(f.UncompressedSize64)) && f.Flags&0x1 == 0 { // 0x1：加密
				texts[name] = readEntry(f.Open)
			}
		}
	case strings.HasSuffix(lower, ".rar"):
		files, listErr := rardecode.List(file)
		if listErr != nil && len(files) == 0 {
			return nil, "", listErr
		}
		for _, f := range files {
			name := f.Name
			if f.IsDir {
				name += "/"
			}
			names = append(names, name)
			if !f.IsDir && !f.Solid && !f.Encrypted {
				readProjectManifest(name, f.UnPackedSize, f.Open)
			}
			if readNotes && len(texts) < maxNoteReads && !f.IsDir && !f.Solid && !f.Encrypted && noteEntry(name, f.UnPackedSize) {
				texts[name] = readEntry(f.Open)
			}
		}
	case strings.HasSuffix(lower, ".7z"), strings.HasSuffix(lower, ".7z.001"):
		reader, openErr := sevenzip.OpenReader(file)
		if openErr != nil {
			return nil, "", openErr
		}
		defer reader.Close()
		for _, f := range reader.File {
			name := f.Name
			if f.FileInfo().IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
	default:
		return nil, "", nil
	}
	if inspectNames != nil {
		inspectNames(names)
	}
	return relevantPaths(names), archiveBooth(texts), nil
}

// zipName：优先使用 ZIP 声明的 Unicode 名称。旧包的 Shift_JIS 和 GBK 有重叠，
// 两种编码都能解码时，用压缩包本身的名称确认哪一种保留了商品名。
func zipName(f *zip.File, archive string) string {
	name := f.Name
	if f.Flags&0x800 != 0 && utf8.ValidString(name) {
		return name
	}
	if unicodeName := zipUnicodePath(f.Extra, name); unicodeName != "" {
		return unicodeName
	}
	if utf8.ValidString(name) {
		return name
	}
	sjis, sjisErr := japanese.ShiftJIS.NewDecoder().String(name)
	gbk, gbkErr := simplifiedchinese.GBK.NewDecoder().String(name)
	sjisOK := sjisErr == nil && !strings.ContainsRune(sjis, utf8.RuneError)
	gbkOK := gbkErr == nil && !strings.ContainsRune(gbk, utf8.RuneError)
	if gbkOK && (!sjisOK || zipNameMatchesArchive(gbk, archive) && !zipNameMatchesArchive(sjis, archive)) {
		return gbk
	}
	if sjisOK {
		return sjis
	}
	if gbkErr == nil {
		return gbk
	}
	return strings.ToValidUTF8(name, "?")
}

// Info-ZIP Unicode Path (0x7075) 包含原文件名的 CRC32，防止拿到过期或不匹配的名称。
func zipUnicodePath(extra []byte, rawName string) string {
	for len(extra) >= 4 {
		tag, size := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		extra = extra[4:]
		if size > len(extra) {
			break
		}
		field := extra[:size]
		extra = extra[size:]
		if tag != 0x7075 || len(field) <= 5 || field[0] != 1 ||
			binary.LittleEndian.Uint32(field[1:]) != crc32.ChecksumIEEE([]byte(rawName)) {
			continue
		}
		name := string(field[5:])
		if utf8.ValidString(name) && !strings.ContainsRune(name, 0) {
			return name
		}
	}
	return ""
}

func zipNameMatchesArchive(name, archive string) bool {
	base := path.Base(strings.ReplaceAll(archive, "\\", "/"))
	for _, word := range strings.FieldsFunc(base, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) {
		if utf8.RuneCountInString(word) >= 2 && strings.Contains(name, word) {
			return true
		}
	}
	return false
}

// relevantPaths 只留前三层目录和模型相关文件（unitypackage、prefab、fbx 等），贴图之类不看，避免颜色名误判。
func relevantPaths(names []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if !seen[p] && len(out) < maxListedPaths {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, raw := range names {
		name := strings.Trim(strings.ReplaceAll(raw, "\\", "/"), "/")
		if name == "" || strings.HasPrefix(name, "__MACOSX") {
			continue
		}
		parts := strings.Split(name, "/")
		isDir := strings.HasSuffix(strings.ReplaceAll(raw, "\\", "/"), "/")
		dirs := len(parts) - 1
		if isDir {
			dirs = len(parts)
		}
		for i := 1; i <= dirs && i <= 3; i++ {
			add(strings.Join(parts[:i], "/") + "/")
		}
		if !isDir && relevantFileExts[strings.ToLower(path.Ext(name))] {
			add(name)
		}
	}
	return out
}

func listingKey(file string, size, mtime int64) string {
	return file + "\x00" + strconv.FormatInt(size, 10) + "\x00" + strconv.FormatInt(mtime, 10)
}
