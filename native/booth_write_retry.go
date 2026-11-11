package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

type boothWriteKind string

const (
	boothWriteNote    boothWriteKind = "写入下载说明"
	boothWriteCover   boothWriteKind = "保存预览图"
	boothWriteGallery boothWriteKind = "保存商品图"
)

type boothWriteJob struct {
	kind  boothWriteKind
	item  string
	booth string
}

type boothWriteIssue struct {
	message string
	at      time.Time
	retryAt time.Time
}

func boothWriteKey(kind boothWriteKind, item *Item) boothWriteJob {
	return boothWriteJob{kind, item.ID, item.Booth}
}

func isReadOnlyFilesystem(err error) bool {
	return errors.Is(err, syscall.EROFS) || (err != nil && strings.Contains(strings.ToLower(err.Error()), "read-only file system"))
}

func isBoothFileError(err error) bool {
	var fileErr *os.PathError
	var renameErr *os.LinkError
	return errors.As(err, &fileErr) || errors.As(err, &renameErr) || isPermissionError(err)
}

// boothWriteCause 只提取出错的操作和系统原因，页面显示的路径使用素材库内的相对位置。
func boothWriteCause(err error) string {
	var fileErr *os.PathError
	var renameErr *os.LinkError
	action, cause := "", err
	switch {
	case errors.As(err, &renameErr):
		action, cause = "替换文件时", renameErr.Err
	case errors.As(err, &fileErr):
		if fileErr.Op == "open" {
			action = "打开文件时"
		}
		cause = fileErr.Err
	}
	switch {
	case isReadOnlyFilesystem(cause):
		return action + "系统报告目标文件系统为只读"
	case errors.Is(cause, fs.ErrPermission):
		return action + "系统拒绝了应用账号的访问，请核对这个文件和所在文件夹的权限"
	default:
		return action + cause.Error()
	}
}

// 调用方持有 lib.mu。每个素材的说明、封面和商品图独立重试。
func (lib *library) boothWriteDelayedLocked(kind boothWriteKind, item *Item, now time.Time) bool {
	return now.Before(lib.boothWriteIssues[boothWriteKey(kind, item)].retryAt)
}

func (lib *library) recordBoothWriteIssueLocked(kind boothWriteKind, item *Item, name string, err error) {
	if lib.boothWriteIssues == nil {
		lib.boothWriteIssues = make(map[boothWriteJob]boothWriteIssue)
	}
	location := path.Join(item.Base, name)
	if location == "." {
		location = item.Title
	}
	now := time.Now()
	delay := 10 * time.Minute
	if isPermissionError(err) {
		delay = 30 * time.Minute
	}
	lib.boothWriteIssues[boothWriteKey(kind, item)] = boothWriteIssue{
		message: fmt.Sprintf("%s失败 · %s。%s。该素材稍后重试。", kind, location, boothWriteCause(err)),
		at:      now,
		retryAt: now.Add(delay),
	}
	log.Printf("%s失败，素材 %s：%v", kind, location, err)
}

func (lib *library) boothWriteStatusLocked() (string, map[boothWriteKind]int) {
	var latest boothWriteIssue
	counts := map[boothWriteKind]int{}
	for job, issue := range lib.boothWriteIssues {
		counts[job.kind]++
		if issue.at.After(latest.at) {
			latest = issue
		}
	}
	return latest.message, counts
}
