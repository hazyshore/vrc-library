package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const (
	bdpanManagedVersion = "3.8.9"
	bdpanReleaseCDN     = "https://issuecdn.baidupcs.com/issue/netdisk/ai-bdpan/"
	bdpanArchiveLimit   = 16 << 20
	bdpanBinaryLimit    = 32 << 20
)

type bdpanRelease struct {
	url, archiveHash, binaryHash, member string
}

func bdpanReleaseFor(goos, goarch string) (bdpanRelease, bool) {
	if goarch == "amd64" {
		switch goos {
		case "windows":
			return bdpanRelease{
				url:         bdpanReleaseCDN + "win/" + bdpanManagedVersion + "/bdpan-" + bdpanManagedVersion + "-windows-amd64.zip",
				archiveHash: "ea1058ceb658446225f0cfc9a025221b3f8b3496af7da3b18bf87da3f47a645c",
				binaryHash:  "26a74a97fe701fb68f81245d105bb50c13aa95802e78fff24ac49727db25a695",
				member:      "bdpan/bdpan.exe",
			}, true
		case "linux":
			return bdpanRelease{
				url:         bdpanReleaseCDN + "linux/" + bdpanManagedVersion + "/bdpan-" + bdpanManagedVersion + "-linux-amd64.tar.gz",
				archiveHash: "0d87f71b31f07024c18e7b74ac5d3ab321b44ce068eaea5eb6bc81e7a94c1c9c",
				binaryHash:  "f6d4c4877e03881af30d79aeb9844e8d0ff324b7649c88dc46f8ca90e4b0bee5",
				member:      "bdpan/bdpan",
			}, true
		}
	}
	return bdpanRelease{}, false
}

type bdpanSetup struct {
	release bdpanRelease
	bin     string
	mu      sync.Mutex
	ready   atomic.Bool
}

func managedBDPan(dataDir string) (bdpanDriver, *bdpanSetup) {
	release, ok := bdpanReleaseFor(runtime.GOOS, runtime.GOARCH)
	dir, err := filepath.Abs(filepath.Join(dataDir, "netdisk-bdpan"))
	if !ok || err != nil {
		return bdpanDriver{}, nil
	}
	bin := filepath.Join(dir, bdpanManagedVersion, filepath.Base(release.member))
	setup := &bdpanSetup{release: release, bin: bin}
	setup.ready.Store(verifiedBDPanFile(bin, release.binaryHash))
	return bdpanDriver{bin: bin, configDir: filepath.Join(dir, "auth"), managed: true}, setup
}

func verifiedBDPanFile(path, want string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > bdpanBinaryLimit ||
		(runtime.GOOS != "windows" && info.Mode()&0100 == 0) {
		return false
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(file, bdpanBinaryLimit+1))
	return err == nil && n == info.Size() && fmt.Sprintf("%x", hash.Sum(nil)) == want
}

var bdpanSetupClient = &http.Client{
	Timeout: 90 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (s *bdpanSetup) install(ctx context.Context) error {
	if !s.mu.TryLock() {
		return errors.New("另一窗口正在准备百度网盘，请稍后重试")
	}
	defer s.mu.Unlock()
	if s.ready.Load() {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.release.url, nil)
	if err != nil {
		return errors.New("无法准备百度网盘下载组件")
	}
	resp, err := bdpanSetupClient.Do(req)
	if err != nil {
		return errors.New("无法连接百度下载服务，请重试或打开百度分享手动下载")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("百度下载服务暂不可用，请重试或打开百度分享手动下载")
	}
	archive, err := io.ReadAll(io.LimitReader(resp.Body, bdpanArchiveLimit+1))
	if err != nil {
		return errors.New("下载百度网盘组件中断，请重试")
	}
	if len(archive) > bdpanArchiveLimit || fmt.Sprintf("%x", sha256.Sum256(archive)) != s.release.archiveHash {
		return errors.New("百度网盘安装包校验失败，请更新素材库或打开百度分享手动下载")
	}
	binary, err := s.release.readBinary(archive)
	if err != nil || len(binary) > bdpanBinaryLimit || fmt.Sprintf("%x", sha256.Sum256(binary)) != s.release.binaryHash {
		return errors.New("百度网盘下载组件校验失败，请打开百度分享手动下载")
	}
	if err := installBDPanBinary(s.bin, binary); err != nil {
		return errors.New("无法保存百度网盘组件，请检查素材库数据目录的写入权限")
	}
	s.ready.Store(true)
	return nil
}

// 只取发行包中指定的普通文件，不按归档里的路径写入磁盘。
func (b bdpanRelease) readBinary(data []byte) ([]byte, error) {
	if filepath.Ext(b.member) == ".exe" {
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, entry := range archive.File {
			if entry.Name != b.member || !entry.Mode().IsRegular() || entry.UncompressedSize64 > bdpanBinaryLimit {
				continue
			}
			reader, err := entry.Open()
			if err != nil {
				return nil, err
			}
			defer reader.Close()
			return io.ReadAll(io.LimitReader(reader, bdpanBinaryLimit+1))
		}
	} else {
		gzipReader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer gzipReader.Close()
		archive := tar.NewReader(io.LimitReader(gzipReader, bdpanBinaryLimit*2))
		for {
			entry, err := archive.Next()
			if err != nil {
				return nil, err
			}
			if entry.Name == b.member && entry.Typeflag == tar.TypeReg && entry.Size <= bdpanBinaryLimit {
				return io.ReadAll(archive)
			}
		}
	}
	return nil, os.ErrNotExist
}

func installBDPanBinary(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".bdpan-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o700); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
