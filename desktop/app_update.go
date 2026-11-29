package main

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const desktopReleaseRepo = "hazyshore/vrc-library"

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
	const endpoint = "https://raw.githubusercontent.com/" + desktopReleaseRepo + "/main/release-feed.json"
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	resp, err := desktopUpdateClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "暂时连不上版本源，请稍后再试"})
		return
	}
	defer resp.Body.Close()
	var feed struct{ Desktop struct{ Version string } }
	const maxFeed = 16 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFeed+1))
	if resp.StatusCode != http.StatusOK || err != nil || len(data) > maxFeed || json.Unmarshal(data, &feed) != nil || !desktopVersionPattern.MatchString(feed.Desktop.Version) {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "版本源暂时不可用，请稍后再试"})
		return
	}
	result := map[string]string{"current": version}
	if latest := feed.Desktop.Version; isNewerDesktopVersion(latest, version) {
		result["latest"] = latest
		result["url"] = "https://github.com/" + desktopReleaseRepo + "/releases/tag/v" + latest
	}
	writeJSON(w, http.StatusOK, result)
}
