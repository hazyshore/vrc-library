package main

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type storeRange struct {
	Offset    int64
	Validator string
}

func (span storeRange) apply(req *http.Request) {
	if span.Offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", span.Offset))
		req.Header.Set("If-Range", span.Validator)
	}
}

type storeOpen func(context.Context, storeRange) (*http.Response, error)

// 临时目录按账号、商品、远端文件版本和目标分类隔离，重试时重新向商店申请下载地址。
func transferStoreFile(ctx context.Context, root, target string, a *account, e storeEntry, f storeDownload, open storeOpen) (string, string, error) {
	id := strings.Join([]string{storeBrowserProfile(a), target, e.URL, f.ID, f.Revision, f.Filename}, "\x00")
	dir := filepath.Join(root, ".vrc-store-downloads", fmt.Sprintf("%x", sha256.Sum256([]byte(id))))
	if err := ownedStageDir(dir); err != nil {
		return "", "", err
	}
	part := filepath.Join(dir, "data.part")
	meta := filepath.Join(dir, "meta.json")
	for _, path := range []string{part, meta} {
		if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
			return "", "", errors.New("下载暂存路径无效")
		}
	}
	for attempt := 0; attempt < ownedDownloadAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", "", ctx.Err()
			case <-time.After(ownedRetryDelay * time.Duration(1<<(attempt-1))):
			}
		}
		retry, err := storeTransferAttempt(ctx, root, part, meta, f, open)
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if err != nil {
			if retry && attempt+1 < ownedDownloadAttempts {
				continue
			}
			return "", "", err
		}
		// 验证完整文件，包含上次未传完的部分。
		file, err := os.Open(part)
		if err != nil {
			return "", "", err
		}
		local := sha256.New()
		var sink io.Writer = local
		remote := md5.New()
		if f.MD5 != "" {
			sink = io.MultiWriter(local, remote)
		}
		size, err := io.Copy(sink, desktopContextReader{ctx: ctx, Reader: file})
		file.Close()
		if err != nil || size != f.Size {
			return "", "", errors.New("读取下载文件失败")
		}
		if f.MD5 != "" && !strings.EqualFold(f.MD5, hex.EncodeToString(remote.Sum(nil))) {
			os.Remove(part)
			os.Remove(meta)
			return "", "", errors.New("文件校验失败，请重新检查版本")
		}
		return part, hex.EncodeToString(local.Sum(nil)), nil
	}
	return "", "", errors.New("下载重试次数已用完")
}

func storeTransferAttempt(parent context.Context, root, part, metaPath string, f storeDownload, open storeOpen) (bool, error) {
	var meta ownedPartialMeta
	var span storeRange
	if data, err := os.ReadFile(metaPath); err == nil && json.Unmarshal(data, &meta) == nil && meta.Name == f.Filename && meta.Size == f.Size && meta.Validator != "" {
		if st, err := os.Stat(part); err == nil && st.Size() > 0 && st.Size() < f.Size {
			span = storeRange{st.Size(), meta.Validator}
		}
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	timer := time.AfterFunc(ownedDownloadIdle, cancel)
	defer timer.Stop()
	res, err := open(ctx, span)
	if err != nil {
		retry := !errors.Is(err, errItchAuth) && !errors.Is(err, errItchLimit) && !errors.Is(err, errGumroadLogin) && !errors.Is(err, errGumroadLimit) && !errors.Is(err, errGumroadVerify)
		return retry, err
	}
	defer res.Body.Close()
	typ := strings.ToLower(res.Header.Get("Content-Type"))
	if res.StatusCode == 416 && span.Offset > 0 {
		os.Remove(metaPath)
		return true, errors.New("续传位置失效")
	}
	if res.StatusCode != 200 && res.StatusCode != 206 {
		return res.StatusCode >= 500 || res.StatusCode == 408 || res.StatusCode == 403, fmt.Errorf("文件服务器返回 HTTP %d", res.StatusCode)
	}
	if strings.HasPrefix(typ, "text/html") || strings.HasPrefix(typ, "application/json") || res.Uncompressed || !strings.EqualFold(firstNonEmpty(res.Header.Get("Content-Encoding"), "identity"), "identity") {
		return false, errors.New("文件服务器返回了不支持的内容")
	}
	validator := ownedValidator(res.Header)
	if res.StatusCode == 206 {
		start, end, total, valid := ownedRange(res.Header.Get("Content-Range"))
		if !valid || span.Offset == 0 || start != span.Offset || end != f.Size-1 || total != f.Size || validator != span.Validator {
			os.Remove(metaPath)
			return true, errors.New("文件已变化，续传信息失效")
		}
	} else {
		span.Offset = 0
	}
	remaining := f.Size - span.Offset
	if res.ContentLength >= 0 && res.ContentLength != remaining {
		return false, errors.New("原站文件大小已变化，请重新检查")
	}
	if free, ok := freeBytes(root); ok && free < uint64(remaining)+(512<<20) {
		return false, errors.New("目标磁盘空间不足")
	}
	flags := os.O_WRONLY | os.O_CREATE
	if span.Offset == 0 {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(part, flags, 0600)
	if err != nil {
		return false, errors.New("无法写入下载暂存目录")
	}
	defer file.Close()
	if _, err = file.Seek(span.Offset, io.SeekStart); err != nil {
		return false, err
	}
	if err = writeJSONAtomic(metaPath, ownedPartialMeta{f.Filename, f.Size, validator}); err != nil {
		return false, err
	}
	var sink io.Writer = file
	if f.Progress != nil {
		sink = &storeProgressWriter{Writer: file, report: f.Progress, received: span.Offset}
	}
	n, err := io.Copy(sink, io.LimitReader(ownedIdleReader{res.Body, timer}, remaining+1))
	if f.Progress != nil {
		f.Progress(span.Offset + n)
	}
	if closeErr := file.Close(); closeErr != nil {
		return false, errors.New("保存暂存文件失败")
	}
	var disk *os.PathError
	if errors.As(err, &disk) || errors.Is(err, io.ErrShortWrite) {
		return false, errors.New("写入下载文件失败")
	}
	if err != nil || n != remaining {
		return true, errors.New("传输中断，已保留可续传的进度")
	}
	return false, nil
}
