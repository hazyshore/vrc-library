package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

const (
	desktopArchiveDepth = 3
	desktopArchiveCount = 256
	desktopNestedSize   = 4 << 30
	desktopExpandBudget = 12 << 30
	desktopPackageCount = 1024
)

type desktopMember struct {
	name    string
	size    int64
	open    func() (io.ReadCloser, error)
	section *io.SectionReader
}

// 先读目录。外层 ZIP 里直接存储的子 ZIP 用区段读取，列目录时不用解压或复制整个子包。
func desktopMembers(file, archiveName string, section *io.SectionReader) ([]desktopMember, func(), error) {
	var members []desktopMember
	if section != nil || strings.EqualFold(path.Ext(file), ".zip") {
		if section == nil {
			f, err := os.Open(file)
			if err != nil {
				return nil, nil, err
			}
			info, err := f.Stat()
			if err != nil {
				f.Close()
				return nil, nil, err
			}
			members, _, err = desktopMembers(file, archiveName, io.NewSectionReader(f, 0, info.Size()))
			if err != nil {
				f.Close()
				return nil, nil, err
			}
			return members, func() { _ = f.Close() }, nil
		}
		z, err := zip.NewReader(section, section.Size())
		if err != nil {
			return nil, nil, err
		}
		for _, f := range z.File {
			if f.FileInfo().IsDir() {
				continue
			}
			m := desktopMember{name: zipName(f, archiveName), size: int64(f.UncompressedSize64), open: f.Open}
			if f.Flags&1 != 0 {
				m.open = func() (io.ReadCloser, error) { return nil, errEncryptedEntry }
			} else if f.Method == zip.Store && strings.EqualFold(path.Ext(m.name), ".zip") {
				if off, err := f.DataOffset(); err == nil && m.size >= 0 && f.UncompressedSize64 == f.CompressedSize64 && off <= section.Size()-m.size {
					m.section = io.NewSectionReader(section, off, m.size)
				}
			}
			members = append(members, m)
		}
		return members, func() {}, nil
	}
	lower := strings.ToLower(file)
	switch {
	case strings.HasSuffix(lower, ".rar"):
		files, err := rardecode.List(file)
		if err != nil && len(files) == 0 {
			return nil, nil, err
		}
		for _, f := range files {
			if f.IsDir {
				continue
			}
			m := desktopMember{name: f.Name, size: f.UnPackedSize, open: f.Open}
			if f.Encrypted {
				m.open = func() (io.ReadCloser, error) { return nil, errEncryptedEntry }
			}
			members = append(members, m)
		}
	case strings.HasSuffix(lower, ".7z"), strings.HasSuffix(lower, ".7z.001"):
		z, err := sevenzip.OpenReader(file)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range z.File {
			if f.FileInfo().IsDir() {
				continue
			}
			members = append(members, desktopMember{name: f.Name, size: int64(f.UncompressedSize), open: f.Open})
		}
		return members, func() { _ = z.Close() }, nil
	default:
		return nil, nil, errors.New("不支持的压缩包或分卷格式")
	}
	return members, func() {}, nil
}

type desktopArchiveWalk struct {
	ctx       context.Context
	scratch   string
	bytesLeft int64
	opened    int
}

func newDesktopArchiveWalk(ctx context.Context, scratch string) *desktopArchiveWalk {
	return &desktopArchiveWalk{ctx: ctx, scratch: scratch, bytesLeft: desktopExpandBudget}
}

func nestedArchive(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".zip", ".rar", ".7z":
		return listable(name)
	}
	return false
}

func (w *desktopArchiveWalk) enter(m desktopMember) ([]desktopMember, func(), error) {
	if err := w.ctx.Err(); err != nil {
		return nil, nil, err
	}
	if w.opened >= desktopArchiveCount {
		return nil, nil, errors.New("子压缩包数量超过上限")
	}
	w.opened++
	if m.section != nil {
		return desktopMembers(m.name, m.name, m.section)
	}
	if m.size < 0 || m.size > desktopNestedSize || m.size > w.bytesLeft {
		return nil, nil, errors.New("子压缩包超过可展开的大小上限")
	}
	rc, err := m.open()
	if err != nil {
		return nil, nil, err
	}
	defer rc.Close()
	tmp, err := os.CreateTemp(w.scratch, "vrclib-inner-*"+strings.ToLower(path.Ext(m.name)))
	if err != nil {
		return nil, nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmp.Name())
		}
	}()
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(desktopContextReader{w.ctx, rc}, m.size+1))
	w.bytesLeft -= n
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil && n != m.size {
		err = errors.New("子压缩包大小与目录不符")
	}
	if err == nil {
		members, closeArchive, openErr := desktopMembers(tmp.Name(), m.name, nil)
		if openErr == nil {
			keep = true
			return members, func() { closeArchive(); _ = os.Remove(tmp.Name()) }, nil
		}
		err = openErr
	}
	return nil, nil, err
}

type desktopContextReader struct {
	ctx context.Context
	io.Reader
}

func (r desktopContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func nestedDesktopPackages(ctx context.Context, file, scratch string) (out []desktopPackage, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("压缩包结构无法解析")
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	members, closeArchive, err := desktopMembers(file, file, nil)
	if err != nil {
		return nil, err
	}
	defer closeArchive()
	walk := newDesktopArchiveWalk(ctx, scratch)
	var collect func([]desktopMember, []string) error
	collect = func(members []desktopMember, chain []string) error {
		var firstErr error
		for _, m := range members {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !validDesktopMember(m.name) {
				continue
			}
			if len(out) >= desktopPackageCount {
				return errors.New("unitypackage 数量超过显示上限")
			}
			if strings.EqualFold(path.Ext(m.name), ".unitypackage") && m.size > 0 {
				out = append(out, desktopPackage{Entry: m.name, Size: m.size, Archives: chain})
			}
		}
		for _, m := range members {
			if !validDesktopMember(m.name) || !nestedArchive(m.name) {
				continue
			}
			if len(chain) == desktopArchiveDepth {
				return errors.New("压缩包嵌套超过显示上限")
			}
			if len(out) >= desktopPackageCount || walk.opened >= desktopArchiveCount {
				return errors.New("压缩包数量超过显示上限")
			}
			child, closeChild, err := walk.enter(m)
			if err == nil {
				func() {
					defer closeChild()
					err = collect(child, append(append([]string(nil), chain...), m.name))
				}()
			}
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("%s：%w", m.name, err)
			}
		}
		return firstErr
	}
	err = collect(members, nil)
	return out, err
}

func validDesktopMember(name string) bool {
	return name != "" && len(name) <= 4096 && !strings.ContainsRune(name, 0)
}

// 按原始目录逐层精确匹配，压缩包内的名字永远不拿来当磁盘路径。
func openNestedDesktopPackage(ctx context.Context, file, scratch string, chain []string, entry string) (rc io.ReadCloser, size int64, err error) {
	if len(chain) > desktopArchiveDepth || !validDesktopMember(entry) || !strings.EqualFold(path.Ext(entry), ".unitypackage") {
		return nil, 0, errors.New("无效的嵌套 unitypackage 路径")
	}
	walk := newDesktopArchiveWalk(ctx, scratch)
	var cleanups []func()
	cleanup := func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}
	defer func() {
		if recover() != nil {
			rc, size, err = nil, 0, errors.New("压缩包结构无法解析")
		}
		if rc == nil {
			cleanup()
		}
	}()
	members, closeArchive, err := desktopMembers(file, file, nil)
	if err != nil {
		return nil, 0, err
	}
	cleanups = append(cleanups, closeArchive)
	for _, name := range chain {
		if !validDesktopMember(name) || !nestedArchive(name) {
			return nil, 0, errors.New("无效的子压缩包路径")
		}
		found := false
		for _, m := range members {
			if m.name != name {
				continue
			}
			members, closeArchive, err = walk.enter(m)
			if err != nil {
				return nil, 0, err
			}
			cleanups = append(cleanups, closeArchive)
			found = true
			break
		}
		if !found {
			return nil, 0, errors.New("找不到子压缩包：" + name)
		}
	}
	for _, m := range members {
		if m.name != entry || m.size <= 0 {
			continue
		}
		r, err := m.open()
		if err != nil {
			return nil, 0, err
		}
		return &desktopNestedReader{ReadCloser: r, cleanup: cleanup}, m.size, nil
	}
	return nil, 0, errors.New("找不到 unitypackage：" + entry)
}

type desktopNestedReader struct {
	io.ReadCloser
	cleanup func()
}

func (r *desktopNestedReader) Close() error {
	err := r.ReadCloser.Close()
	r.cleanup()
	return err
}
