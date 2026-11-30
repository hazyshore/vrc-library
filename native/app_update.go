package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type appRelease struct {
	Version  string                `json:"version"`
	URL      string                `json:"url,omitempty"`
	Artifact *dockerUpdateArtifact `json:"artifact,omitempty"`
}

type appUpdateFeed struct {
	Desktop *appRelease `json:"desktop,omitempty"`
	FnOS    *appRelease `json:"fnos,omitempty"`
	Docker  *appRelease `json:"docker,omitempty"`
}

const officialReleaseRepo = "hazyshore/vrc-library"
const officialUpdateEndpoint = "https://vrclib.hazyshore.com/release-feed.json"
const githubUpdateEndpoint = "https://raw.githubusercontent.com/" + officialReleaseRepo + "/main/release-feed.json"

var appReleaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

var appUpdateClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type appUpdateCache struct {
	mu      sync.Mutex
	url     string
	feed    appUpdateFeed
	err     error
	expires time.Time
}

func appUpdateHTTPS(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 2048 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func readAppUpdateFeed(client *http.Client, endpoint, token string) (appUpdateFeed, error) {
	var feed appUpdateFeed
	if !appUpdateHTTPS(endpoint) {
		return feed, errors.New("版本源地址须使用 HTTPS")
	}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return feed, errors.New("版本源地址无效")
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		return feed, errors.New("暂时连不上版本源，请稍后再试")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return feed, errors.New("版本源拒绝访问，请管理员检查授权")
	}
	if res.StatusCode != http.StatusOK {
		return feed, errors.New("版本源暂时不可用，请稍后再试")
	}
	const maxFeed = 16 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFeed+1))
	if err != nil || len(data) > maxFeed || json.Unmarshal(data, &feed) != nil || feed == (appUpdateFeed{}) {
		return appUpdateFeed{}, errors.New("版本源返回了无效的版本清单")
	}
	for _, release := range []*appRelease{feed.Desktop, feed.FnOS, feed.Docker} {
		if release != nil && (!appReleaseVersion.MatchString(release.Version) || release.URL != "" && !appUpdateHTTPS(release.URL)) {
			return appUpdateFeed{}, errors.New("版本清单中的版本号或下载地址无效")
		}
	}
	return feed, nil
}

func isOfficialUpdateEndpoint(endpoint string) bool {
	return endpoint == officialUpdateEndpoint || endpoint == githubUpdateEndpoint
}

func fetchAppUpdateFeed(client *http.Client, endpoint string) (appUpdateFeed, error) {
	if !isOfficialUpdateEndpoint(endpoint) {
		return readAppUpdateFeed(client, endpoint, appUpdateToken(endpoint))
	}
	// Keep two official attempts inside the normal update check time limit.
	bounded := *client
	if bounded.Timeout == 0 || bounded.Timeout > 4*time.Second {
		bounded.Timeout = 4 * time.Second
	}
	feed, err := readAppUpdateFeed(&bounded, endpoint, "")
	if err == nil {
		return feed, nil
	}
	fallback := githubUpdateEndpoint
	if endpoint == githubUpdateEndpoint {
		fallback = officialUpdateEndpoint
	}
	feed, err = readAppUpdateFeed(&bounded, fallback, "")
	if err != nil {
		return appUpdateFeed{}, errors.New("暂时连不上官方版本源，请稍后重试或前往发布页查看")
	}
	return feed, nil
}

func (cache *appUpdateCache) load(endpoint string) (appUpdateFeed, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.url == endpoint && time.Now().Before(cache.expires) {
		return cache.feed, cache.err
	}
	cache.url = endpoint
	cache.feed, cache.err = fetchAppUpdateFeed(appUpdateClient, endpoint)
	ttl := 15 * time.Minute
	if cache.err != nil {
		ttl = time.Minute
	}
	cache.expires = time.Now().Add(ttl)
	return cache.feed, cache.err
}

func (lib *library) appUpdateEndpoint() string {
	if value := strings.TrimSpace(os.Getenv("VRC_UPDATE_FEED_URL")); value != "" {
		return value
	}
	if data, err := os.ReadFile(lib.dataPath("update-feed.url")); err == nil {
		return strings.TrimSpace(string(data))
	}
	if exe, err := os.Executable(); err == nil {
		if data, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "update-feed.url")); err == nil {
			return strings.TrimSpace(string(data))
		}
	}
	if appUpdateChannel() != "" && appReleaseVersion.MatchString(version) {
		return officialUpdateEndpoint
	}
	return ""
}

func appUpdateToken(endpoint string) string {
	if isOfficialUpdateEndpoint(endpoint) {
		return ""
	}
	return strings.TrimSpace(os.Getenv("VRC_UPDATE_FEED_TOKEN"))
}

func appUpdateChannel() string {
	switch {
	case deployment == "docker":
		return "docker"
	case deployment == "fnos" || os.Getenv("TRIM_PKGVAR") != "":
		return "fnos"
	case runtime.GOOS == "windows":
		return "desktop"
	}
	return ""
}

func (lib *library) handleAppUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "需要 GET"})
		return
	}
	endpoint := lib.appUpdateEndpoint()
	result := struct {
		Configured    bool          `json:"configured"`
		Channel       string        `json:"channel"`
		Current       string        `json:"current"`
		Feed          appUpdateFeed `json:"feed"`
		DockerInstall bool          `json:"dockerInstall,omitempty"`
	}{Configured: endpoint != "", Channel: appUpdateChannel(), Current: version}
	if endpoint != "" {
		feed, err := lib.appUpdates.load(endpoint)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		result.DockerInstall = isAdmin(r) && verifyDockerUpdate(feed.Docker, dockerUpdateKey(endpoint), runtime.GOARCH)
		// The browser receives only release information, including for a private feed.
		for _, release := range []**appRelease{&feed.Desktop, &feed.FnOS, &feed.Docker} {
			if *release != nil && (*release).Artifact != nil {
				copy := **release
				copy.Artifact = nil
				*release = &copy
			}
		}
		result.Feed = feed
	}
	writeJSON(w, http.StatusOK, result)
}
