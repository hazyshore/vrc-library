package main

// VPM 仓库管理（和 ALCOM 的「仓库」设置一样）：列表直接读 settings.json 的 userRepos（只读），
// 添加、删除交给 vrc-get（repo add / repo remove --id），它会改 settings.json 并下载 / 删除对应的缓存。
// VRChat 官方和精选仓库是 vrc-get / ALCOM 内置的，不在 userRepos 里，这里也不管。

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type vpmRepo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Packages int    `json:"packages"` // 缓存里有几个包（缓存还没下载时为 0）
}

// mirrorRepos：Hazyshore 的镜像仓库，包也从镜像下载，给连不上 VRChat、GitHub 的人用。
var mirrorRepos = []string{
	"https://vpm.hazyshore.com/vpm/official/vpm.json",
	"https://vpm.hazyshore.com/vpm/curated/vpm.json",
	"https://vpm.hazyshore.com/vpm/lilxyzw/vpm.json",
	"https://vpm.hazyshore.com/vpm/nadena/vpm.json",
	"https://vpm.hazyshore.com/vpm/poiyomi/vpm.json",
	"https://vpm.hazyshore.com/vpm/vrcfury/vpm.json",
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
