package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const desktopReleaseRepo = "hazyshore/vrc-library"
const desktopOfficialFeed = "https://vrclib.hazyshore.com/release-feed.json"
const desktopGitHubFeed = "https://raw.githubusercontent.com/" + desktopReleaseRepo + "/main/release-feed.json"

var desktopVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
var desktopUpdateClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func isNewerDesktopVersion(latest, current string) bool {
	if !desktopVersionPattern.MatchString(latest) || !desktopVersionPattern.MatchString(current) {
		return false
	}
	old := strings.Split(current, ".")
	for i, part := range strings.Split(latest, ".") {
		a, _ := strconv.Atoi(part)
		b, _ := strconv.Atoi(old[i])
		if a != b {
			return a > b
		}
	}
	return false
}

func checkDesktopAppUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !desktopVersionPattern.MatchString(version) {
		writeJSON(w, http.StatusOK, map[string]bool{"development": true})
		return
	}
	latest, err := fetchDesktopUpdateVersion(r.Context(), desktopUpdateClient)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	result := map[string]string{"current": version}
	if isNewerDesktopVersion(latest, version) {
		result["latest"] = latest
		result["url"] = "https://github.com/" + desktopReleaseRepo + "/releases/tag/v" + latest
	}
	writeJSON(w, http.StatusOK, result)
}

func fetchDesktopUpdateVersion(ctx context.Context, client *http.Client) (string, error) {
	for _, endpoint := range []string{desktopOfficialFeed, desktopGitHubFeed} {
		attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
		latest, err := readDesktopUpdateVersion(attempt, client, endpoint)
		cancel()
		if err == nil {
			return latest, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", errors.New("暂时连不上官方版本源，请稍后重试或前往发布页查看")
}

func readDesktopUpdateVersion(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("版本源暂时不可用")
	}
	var feed struct{ Desktop struct{ Version string } }
	const maxFeed = 16 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if err != nil || len(data) > maxFeed || json.Unmarshal(data, &feed) != nil || !desktopVersionPattern.MatchString(feed.Desktop.Version) {
		return "", errors.New("版本源返回了无效的版本清单")
	}
	return feed.Desktop.Version, nil
}
