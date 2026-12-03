package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	officialNoticeURL = "https://raw.githubusercontent.com/" + officialReleaseRepo + "/main/announcement.md"
	remoteNoticeFile  = "remote-notice.json"
	remoteNoticeID    = "github-remote"
	remoteNoticePoll  = 5 * time.Minute
	remoteNoticeLimit = 24 << 10
)

type remoteNoticeSnapshot struct {
	URL    string  `json:"url"`
	Notice *notice `json:"notice,omitempty"`
	Clock  int64   `json:"clock,omitempty"`
}

func remoteNoticeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	invalid := errors.New("远程公告地址必须是公开的 GitHub .md 或 .txt 文件链接")
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery {
		return "", invalid
	}
	if u.Host == "github.com" {
		parts := strings.SplitN(strings.TrimPrefix(u.Path, "/"), "/", 4)
		if len(parts) != 4 || parts[2] != "blob" {
			return "", invalid
		}
		u.Host, u.Path, u.RawPath = "raw.githubusercontent.com", "/"+parts[0]+"/"+parts[1]+"/"+parts[3], ""
	}
	if u.Host != "raw.githubusercontent.com" || path.Clean(u.Path) != u.Path || strings.Count(u.Path, "/") < 4 {
		return "", invalid
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".md", ".txt":
		return u.String(), nil
	default:
		return "", invalid
	}
}

func (lib *library) remoteNoticeSource() (string, error) {
	if raw, ok := os.LookupEnv("VRC_NOTICE_URL"); ok {
		if strings.TrimSpace(raw) == "" {
			return "", nil
		}
		return remoteNoticeURL(raw)
	}
	data, err := os.ReadFile(lib.dataPath("remote-notice.url"))
	if err == nil {
		if strings.TrimSpace(string(data)) == "" {
			return "", nil
		}
		return remoteNoticeURL(string(data))
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if appReleaseVersion.MatchString(version) {
		return officialNoticeURL, nil
	}
	return "", nil
}

func fetchRemoteNotice(ctx context.Context, client *http.Client, source string) (*notice, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/plain")
	res, err := client.Do(req)
	if err != nil {
		return nil, appUpdateNetworkError(err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound, http.StatusGone:
		return nil, nil
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", res.StatusCode)
	}
	contentType, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if contentType == "text/html" {
		return nil, errors.New("GitHub 返回的是网页，无法作为公告文本")
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, remoteNoticeLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > remoteNoticeLimit || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("远程公告必须是 24 KiB 以内的 UTF-8 文本")
	}
	text := strings.TrimSpace(strings.TrimPrefix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\ufeff"))
	if text == "" {
		return nil, nil
	}
	title, body, _ := strings.Cut(text, "\n")
	return &notice{ID: remoteNoticeID, Title: boardClip(strings.TrimPrefix(title, "# "), noticeMaxTitle), Body: boardClip(body, noticeMaxBody), Remote: true}, nil
}

func (lib *library) loadRemoteNotice(source string) {
	data, err := os.ReadFile(lib.dataPath(remoteNoticeFile))
	if err != nil {
		return
	}
	var snapshot remoteNoticeSnapshot
	if json.Unmarshal(data, &snapshot) == nil && snapshot.URL == source {
		lib.notices.Lock()
		lib.notices.remoteClock = snapshot.Clock
		if n := snapshot.Notice; n != nil && n.ID == remoteNoticeID && n.Remote {
			lib.notices.remote = n
		}
		lib.notices.Unlock()
	}
}

func (lib *library) syncRemoteNotice(ctx context.Context, client *http.Client, source string) error {
	next, err := fetchRemoteNotice(ctx, client, source)
	if err != nil {
		return err
	}
	lib.notices.Lock()
	defer lib.notices.Unlock()
	lib.noticesLoad()
	old := lib.notices.remote
	if old == nil && next == nil || old != nil && next != nil && old.Title == next.Title && old.Body == next.Body {
		return nil
	}
	clock := lib.notices.remoteClock
	if next != nil {
		clock = max(time.Now().Unix(), lib.noticeLatestLocked()+1, clock+1)
		if old == nil {
			next.Created = clock
		} else {
			next.Created, next.Updated = old.Created, clock
		}
	}
	if err := writeJSONAtomic(lib.dataPath(remoteNoticeFile), remoteNoticeSnapshot{URL: source, Notice: next, Clock: clock}); err != nil {
		return err
	}
	lib.notices.remote, lib.notices.remoteClock = next, clock
	return nil
}

func (lib *library) startRemoteNotices(ctx context.Context) {
	source, err := lib.remoteNoticeSource()
	if err != nil {
		log.Printf("远程公告配置：%v", err)
		return
	}
	if source == "" {
		return
	}
	lib.loadRemoteNotice(source)
	go func() {
		ticker := time.NewTicker(remoteNoticePoll)
		defer ticker.Stop()
		var lastError string
		for {
			if err := lib.syncRemoteNotice(ctx, appUpdateClient, source); err != nil {
				if ctx.Err() == nil && err.Error() != lastError {
					log.Printf("同步远程公告失败：%v", err)
				}
				lastError = err.Error()
			} else {
				lastError = ""
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
