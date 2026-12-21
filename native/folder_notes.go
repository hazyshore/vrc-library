package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// 只在管理员明确操作这个素材时整理说明。备份随整个素材移动，@ 前缀让扫描器跳过它。
const (
	folderNote         = "下载说明.txt"
	folderNoteBackup   = "@下载说明备份.zip"
	folderNoteFormat   = "vrc-library/folder-notes/1:"
	folderNoteSection  = "\n========== 分版本说明 · "
	maxFolderNotes     = 256
	maxFolderNoteBytes = 16 << 20
)

func isFolderNote(name string) bool {
	base := strings.ToLower(path.Base(name))
	return base == folderNote || strings.HasSuffix(base, "-"+folderNote)
}

func folderNoteNames(item *Item) []string {
	var names []string
	for _, files := range [][]string{item.Notes, item.Documents} {
		for _, name := range files {
			if isFolderNote(name) {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	if i := slices.Index(names, folderNote); i > 0 {
		copy(names[1:i+1], names[:i])
		names[0] = folderNote
	}
	return names
}

type folderNoteFile struct {
	name string
	data []byte
	mode fs.FileMode
}

func folderNotePath(base, name string) (string, error) {
	if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\r\n") || !isFolderNote(name) || (strings.EqualFold(name, folderNote) && name != folderNote) {
		return "", errors.New("下载说明路径无效")
	}
	dir := base
	for _, part := range strings.Split(name, "/") {
		if skipName(part) || strings.TrimRight(part, " .") != part {
			return "", errors.New("下载说明路径无效")
		}
		if err := archiveDirOK(dir); err != nil {
			return "", err
		}
		dir = filepath.Join(dir, part)
	}
	return dir, nil
}

// 共同的自动补充区块只保留一次，手写内容按原来的相对路径分节。
func mergedFolderNote(files []folderNoteFile) ([]byte, error) {
	var out strings.Builder
	var block, id string
	var generatedHeader bool
	seen := map[string]bool{}
	for _, f := range files {
		if !utf8.Valid(f.data) || bytes.ContainsRune(f.data, 0) {
			return nil, fmt.Errorf("%s 不是 UTF-8 文字，已保留原件", f.name)
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(f.data), "\ufeff"), "\r\n", "\n")
		// 只看说明开头的商品链接，介绍内还可能引用其他商品。
		header, _, _ := strings.Cut(text, "商品介绍（")
		if m := boothURL.FindStringSubmatch(header); m != nil {
			if id != "" && id != m[1] {
				return nil, errors.New("下载说明指向不同的 BOOTH 商品，已保留原件")
			}
			id = m[1]
		}
		generated := false
		if m := boothBlock.FindString(text); m != "" {
			if block == "" || !introHeader.MatchString(block) && introHeader.MatchString(m) {
				block = strings.TrimSpace(m)
			}
			text = strings.Replace(text, m, "\n", 1)
			// 每个版本由应用生成的「文件名 + 同一 BOOTH 地址」只需一份。
			_, tail, ok := strings.Cut(strings.TrimSpace(text), "\n")
			if ok && id != "" && tail == "\nBOOTH：\nhttps://booth.pm/ja/items/"+id {
				if generatedHeader {
					continue
				}
				generatedHeader, generated = true, true
			}
		}
		text = strings.Trim(text, "\n")
		if strings.TrimSpace(text) == "" || seen[text] {
			continue
		}
		seen[text] = true
		if f.name != folderNote && (!generated || out.Len() > 0) {
			out.WriteString(folderNoteSection + f.name + " ==========\n")
		}
		out.WriteString(text + "\n")
	}
	if block != "" {
		out.WriteString("\n" + block + "\n")
	}
	data := []byte(strings.ReplaceAll(strings.TrimLeft(out.String(), "\n"), "\n", "\r\n"))
	if len(data) == 0 || len(data) > maxNoteSize {
		return nil, errors.New("合并后的说明为空或超过 2 MiB，已保留原件")
	}
	return data, nil
}

func newNoteFile(file string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file)
	}
	return err
}

func backupFolderNotes(base string, files []folderNoteFile, merged []byte) error {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	if err := z.SetComment(fmt.Sprintf("%s%x", folderNoteFormat, sha256.Sum256(merged))); err != nil {
		return err
	}
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Store}
		h.SetMode(f.mode.Perm())
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err = w.Write(f.data); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	file := filepath.Join(base, folderNoteBackup)
	if err := newNoteFile(file, buf.Bytes(), 0600); err != nil {
		return err
	}
	if saved, err := archiveFile(file, maxFolderNoteBytes+maxNoteSize); err != nil || !bytes.Equal(saved, buf.Bytes()) {
		return errors.New("备份校验失败，未修改下载说明")
	}
	return nil
}

func mergeFolderNotes(base string, names []string) error {
	if len(names) == 0 || len(names) == 1 && names[0] == folderNote {
		return nil
	}
	if len(names) > maxFolderNotes {
		return errors.New("说明份数过多，未合并")
	}
	var files []folderNoteFile
	seen := map[string]bool{}
	total := 0
	for _, name := range names {
		if seen[strings.ToLower(name)] {
			return errors.New("下载说明文件名仅大小写不同，已保留原件")
		}
		seen[strings.ToLower(name)] = true
		file, err := folderNotePath(base, name)
		if err != nil {
			return err
		}
		st, err := os.Lstat(file)
		if err != nil {
			return err
		}
		data, err := archiveFile(file, maxNoteSize)
		if err != nil {
			return err
		}
		total += len(data)
		if total > maxFolderNoteBytes {
			return errors.New("原说明总大小超过 16 MiB，未合并")
		}
		files = append(files, folderNoteFile{name, data, st.Mode()})
	}
	merged, err := mergedFolderNote(files)
	if err != nil {
		return err
	}
	if err := backupFolderNotes(base, files, merged); err != nil {
		return err
	}
	target := filepath.Join(base, folderNote)
	if files[0].name == folderNote {
		if !files[0].unchanged(base) {
			return errors.New("下载说明有变动，未覆盖")
		}
		err = replaceFolderNote(target, merged, files[0].mode)
	} else {
		err = newNoteFile(target, merged, files[0].mode)
	}
	if err != nil {
		return err
	}
	if data, err := archiveFile(target, maxNoteSize); err != nil || !bytes.Equal(data, merged) {
		return errors.New("合并后的下载说明校验失败，保留原件和备份")
	}
	for _, f := range files {
		if f.name == folderNote {
			continue
		}
		if !f.unchanged(base) {
			return fmt.Errorf("%s 有变动，已保留原件和备份", f.name)
		}
		if err := os.Remove(filepath.Join(base, f.name)); err != nil {
			return err
		}
	}
	return nil
}

func replaceFolderNote(file string, data []byte, mode fs.FileMode) error {
	if err := writeBytesAtomic(file, data); err != nil {
		return err
	}
	return os.Chmod(file, mode.Perm())
}

func (f folderNoteFile) unchanged(base string) bool {
	file, err := folderNotePath(base, f.name)
	if err != nil {
		return false
	}
	data, err := archiveFile(file, maxNoteSize)
	return err == nil && bytes.Equal(data, f.data)
}

// 还原前先校验整份 ZIP、每条相对路径和现有文件。允许中断后重试，不覆盖新内容。
func restoreFolderNotes(base string) error {
	backup := filepath.Join(base, folderNoteBackup)
	data, err := archiveFile(backup, maxFolderNoteBytes+maxNoteSize)
	if err != nil {
		return err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || !strings.HasPrefix(z.Comment, folderNoteFormat) || len(z.File) == 0 || len(z.File) > maxFolderNotes {
		return errors.New("无法识别下载说明备份")
	}
	var files []folderNoteFile
	var original *folderNoteFile
	seen := map[string]bool{}
	total := 0
	for _, entry := range z.File {
		name := entry.Name
		file, err := folderNotePath(base, name)
		if err != nil || seen[strings.ToLower(name)] || entry.Method != zip.Store || !entry.Mode().IsRegular() || entry.UncompressedSize64 > maxNoteSize {
			return errors.New("备份内有无效的下载说明")
		}
		seen[strings.ToLower(name)] = true
		r, err := entry.Open()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(r, maxNoteSize+1))
		r.Close()
		total += len(raw)
		if err != nil || len(raw) > maxNoteSize || total > maxFolderNoteBytes {
			return errors.New("下载说明备份损坏或过大")
		}
		f := folderNoteFile{name, raw, entry.Mode()}
		if name == folderNote {
			original = &f
		} else if exists(file) && !f.unchanged(base) {
			return fmt.Errorf("%s 已有新内容，先另存后再还原", name)
		}
		files = append(files, f)
	}
	merged, err := mergedFolderNote(files)
	if err != nil || fmt.Sprintf("%s%x", folderNoteFormat, sha256.Sum256(merged)) != z.Comment {
		return errors.New("备份与合并记录不符")
	}
	target := filepath.Join(base, folderNote)
	current, err := archiveFile(target, maxNoteSize)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// 允许软件在合并后追加 BOOTH 资料，手动改动则要求先另存。
	already := original != nil && current != nil && bytes.Equal(current, original.data)
	if !already && current != nil && !bytes.Equal(current, merged) {
		info, _, rest := parseBoothBlock(strings.ReplaceAll(string(current), "\r\n", "\n"))
		if info == nil || strings.TrimSpace(rest) != strings.TrimSpace(strings.ReplaceAll(string(merged), "\r\n", "\n")) {
			return errors.New("合并后的下载说明已修改，请先移走该文件再还原")
		}
	}
	for _, f := range files {
		if f.name != folderNote && !f.unchanged(base) {
			if err := newNoteFile(filepath.Join(base, f.name), f.data, f.mode); err != nil {
				return err
			}
		}
	}
	if !already {
		if original != nil {
			if err := replaceFolderNote(target, original.data, original.mode); err != nil {
				return err
			}
		} else if current != nil {
			if err := os.Remove(target); err != nil {
				return err
			}
		}
	}
	for _, f := range files {
		if !f.unchanged(base) {
			return errors.New("还原后的下载说明校验失败，已保留备份")
		}
	}
	return os.Remove(backup)
}
