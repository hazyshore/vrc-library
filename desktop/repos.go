package main

// VPM 仓库管理（和 ALCOM 的「仓库」设置一样）：列表直接读 settings.json 的 userRepos（只读），
// 添加、删除交给 vrc-get（repo add / repo remove --id），它会改 settings.json 并下载 / 删除对应的缓存。
// VRChat 官方和精选仓库是 vrc-get / ALCOM 内置的，不在 userRepos 里，这里也不管。

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

type vpmRepo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Packages int    `json:"packages"` // 缓存里有几个包（缓存还没下载时为 0）
}

// mirrorRepos：Hazyshore 的镜像仓库，包也从镜像下载，给连不上 VRChat、GitHub 的人用。
const officialMirrorRepo = "https://vpm.hazyshore.com/vpm/official/vpm.json"

var mirrorRepos = []string{
	officialMirrorRepo,
	"https://vpm.hazyshore.com/vpm/curated/vpm.json",
	"https://vpm.hazyshore.com/vpm/lilxyzw/vpm.json",
	"https://vpm.hazyshore.com/vpm/nadena/vpm.json",
	"https://vpm.hazyshore.com/vpm/poiyomi/vpm.json",
	"https://vpm.hazyshore.com/vpm/vrcfury/vpm.json",
}

// mirrorEntry：镜像目录里的一个仓库（vpm.hazyshore.com/data/repositories.json）。
type mirrorEntry struct {
	Name         string          `json:"name"`
	Display      string          `json:"displayName"`
	Provider     string          `json:"provider"`
	Upstream     string          `json:"upstream"`
	Mirror       string          `json:"mirror"`
	Packages     int             `json:"packages"`
	HaveUp       bool            `json:"haveUpstream,omitempty"` // 已经加了原站的这个仓库
	Summary      string          `json:"summary,omitempty"`
	PackageNotes []mirrorPackage `json:"packageNotes,omitempty"`
}

type mirrorPackage struct {
	Name string `json:"name"`
	packagePresentation
}

const mirrorBase = "https://vpm.hazyshore.com/vpm/"

// 2026-11-11 镜像索引中的仓库与包。断网时也可以查看中文用途。
//
//go:embed mirror_package_catalog.json
var mirrorBuiltinJSON []byte

var mirrorBuiltin = func() []mirrorEntry {
	var entries []mirrorEntry
	if err := json.Unmarshal(mirrorBuiltinJSON, &entries); err != nil {
		panic(err)
	}
	return entries
}()

var mirrorRepoNotes, mirrorPackageNotes = func() (map[string]string, map[string]packageNote) {
	repos := make(map[string]string, len(mirrorBuiltin))
	packages := map[string]packageNote{}
	for _, repo := range mirrorBuiltin {
		repos[repo.Name] = repo.Summary
		for _, pkg := range repo.PackageNotes {
			packages[pkg.Name] = packageNote{summary: pkg.Summary, documentation: pkg.DocumentationURL}
		}
	}
	return repos, packages
}()

var mirrorCatalogURL = "https://vpm.hazyshore.com/data/repositories.json"

var mirrorCache struct {
	sync.Mutex
	list []mirrorEntry
	at   time.Time
}

// mirrorCatalog：镜像上现在有哪些仓库。读镜像的目录（10 分钟内用上次的），读不到用内置的那份。
func mirrorCatalog() []mirrorEntry {
	mirrorCache.Lock()
	defer mirrorCache.Unlock()
	if mirrorCache.list != nil && time.Since(mirrorCache.at) < 10*time.Minute {
		return mirrorCache.list
	}
	list := mirrorBuiltin
	client := &http.Client{Timeout: 8 * time.Second}
	if res, err := client.Get(mirrorCatalogURL); err == nil {
		var d struct {
			Repositories []struct {
				Name, DisplayName, Provider, Upstream, Mirror, State string
				Packages                                             json.RawMessage
			} `json:"repositories"`
		}
		if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&d) == nil && len(d.Repositories) > 0 {
			var got []mirrorEntry
			for _, r := range d.Repositories {
				// 只认镜像自己域名下的地址
				if !strings.HasPrefix(r.Mirror, mirrorBase) || r.Name == "" {
					continue
				}
				count, notes := mirrorPackageList(r.Packages)
				got = append(got, mirrorEntry{
					Name: r.Name, Display: r.DisplayName, Provider: r.Provider,
					Upstream: r.Upstream, Mirror: r.Mirror, Summary: mirrorRepoNotes[r.Name],
					Packages: count, PackageNotes: notes,
				})
			}
			if len(got) > 0 {
				list = got
			}
		}
		res.Body.Close()
	}
	mirrorCache.list, mirrorCache.at = list, time.Now()
	return list
}

func mirrorPackageList(raw json.RawMessage) (int, []mirrorPackage) {
	var records []json.RawMessage
	var list []packageManifestInfo
	if json.Unmarshal(raw, &records) == nil {
		for _, record := range records {
			var info packageManifestInfo
			_ = json.Unmarshal(record, &info)
			list = append(list, info)
		}
	} else {
		// 旧镜像索引有时只给数量，或用包 ID 作为对象键。
		var byName map[string]json.RawMessage
		if json.Unmarshal(raw, &byName) != nil {
			var count int
			_ = json.Unmarshal(raw, &count)
			return count, nil
		}
		for name, record := range byName {
			var info packageManifestInfo
			_ = json.Unmarshal(record, &info)
			info.Name = name
			list = append(list, info)
		}
	}
	out := make([]mirrorPackage, 0, len(list))
	for _, info := range list {
		if !packageName.MatchString(info.Name) {
			continue
		}
		pkg := mirrorPackage{Name: info.Name, packagePresentation: info.presentation(info.Name)}
		if pkg.DisplayName == "" {
			pkg.DisplayName = pkg.Name
		}
		out = append(out, pkg)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].DisplayName) < strings.ToLower(out[j].DisplayName)
	})
	return len(list), out
}

// mirrorChoices：镜像目录里还没加的仓库；已经加了原站的标出来（再加镜像会有两份同样的包）。
func mirrorChoices(repos []vpmRepo) []mirrorEntry {
	have := map[string]bool{}
	for _, repo := range repos {
		have[strings.TrimRight(repo.URL, "/")] = true
	}
	out := []mirrorEntry{}
	for _, e := range mirrorCatalog() {
		if have[strings.TrimRight(e.Mirror, "/")] {
			continue
		}
		e.HaveUp = e.Upstream != "" && have[strings.TrimRight(e.Upstream, "/")]
		out = append(out, e)
	}
	return out
}

// missingMirrors：还没加的镜像。
func missingMirrors(repos []vpmRepo) []string {
	have := map[string]bool{}
	for _, repo := range repos {
		have[strings.TrimRight(repo.URL, "/")] = true
	}
	var out []string
	for _, mirror := range mirrorRepos {
		if !have[mirror] {
			out = append(out, mirror)
		}
	}
	return out
}

func listRepos() ([]vpmRepo, error) {
	data, err := os.ReadFile(vccSettingsPath())
	if err != nil {
		return nil, err
	}
	var s struct {
		UserRepos []struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			URL       string `json:"url"`
			LocalPath string `json:"localPath"`
		} `json:"userRepos"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	out := make([]vpmRepo, 0, len(s.UserRepos))
	for _, r := range s.UserRepos {
		repo := vpmRepo{ID: r.ID, Name: r.Name, URL: r.URL}
		if cache, err := os.ReadFile(r.LocalPath); err == nil {
			var c struct {
				Repo struct {
					Packages map[string]json.RawMessage `json:"packages"`
				} `json:"repo"`
			}
			if json.Unmarshal(cache, &c) == nil {
				repo.Packages = len(c.Repo.Packages)
			}
		}
		out = append(out, repo)
	}
	return out, nil
}

// handleRepoAPI：/api/repos（GET 列表）、/api/repos/add（POST {url, headers}）、/api/repos/remove（POST {id}）。
func handleRepoAPI(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/repos":
		repos, err := listRepos()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "读不了 VCC / ALCOM 的设置：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"repos": repos, "mirrors": len(missingMirrors(repos))})
	case r.Method == http.MethodGet && r.URL.Path == "/api/repos/catalog":
		// 镜像目录要联网读，单独一个请求，仓库列表不用等它
		repos, err := listRepos()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "读不了 VCC / ALCOM 的设置：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"catalog": mirrorChoices(repos)})
	case r.Method == http.MethodPost && r.URL.Path == "/api/repos/mirrors":
		repos, err := listRepos()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "读不了 VCC / ALCOM 的设置：" + err.Error()})
			return true
		}
		vrcGetBusy.Lock()
		defer vrcGetBusy.Unlock()
		added, failed := 0, []string{}
		for _, mirror := range missingMirrors(repos) {
			if _, err := runVrcGet(r.Context(), 2*time.Minute, "repo", "add", mirror); err != nil {
				failed = append(failed, mirror)
				continue
			}
			added++
		}
		if added == 0 && len(failed) > 0 {
			writeJSON(w, 502, map[string]string{"error": "镜像仓库也连不上，检查网络或代理后再试"})
			return true
		}
		writeJSON(w, 200, map[string]any{"added": added, "failed": failed})
	case r.Method == http.MethodPost && (r.URL.Path == "/api/repos/add" || r.URL.Path == "/api/repos/remove"):
		var body struct {
			URL, ID string
			Headers map[string]string
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
		var args []string
		if r.URL.Path == "/api/repos/add" {
			u, err := url.Parse(strings.TrimSpace(body.URL))
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				writeJSON(w, 400, map[string]string{"error": "请填仓库的网址（https://…/index.json 或 vpm.json 之类）"})
				return true
			}
			args = []string{"repo", "add", u.String()}
			for k, v := range body.Headers {
				// 有的仓库要带鉴权头（比如私有仓库的 token）
				if k = strings.TrimSpace(k); k != "" && !strings.ContainsAny(k, ":\r\n") && !strings.ContainsAny(v, "\r\n") {
					args = append(args, "--header", k+":"+v)
				}
			}
		} else {
			if body.ID == "" {
				writeJSON(w, 400, map[string]string{"error": "缺少仓库 ID"})
				return true
			}
			args = []string{"repo", "remove", "--id", body.ID}
		}
		vrcGetBusy.Lock()
		_, err := runVrcGet(r.Context(), 2*time.Minute, args...)
		vrcGetBusy.Unlock()
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		return false
	}
	return true
}
