package main

// VPM 仓库管理（和 ALCOM 的「仓库」设置一样）：列表直接读 settings.json 的 userRepos（只读），
// 添加、删除交给 vrc-get（repo add / repo remove --id），它会改 settings.json 并下载 / 删除对应的缓存。
// VRChat 官方和精选仓库是 vrc-get / ALCOM 内置的，不在 userRepos 里，这里也不管。

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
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
var mirrorRepos = []string{
	"https://vpm.hazyshore.com/vpm/official/vpm.json",
	"https://vpm.hazyshore.com/vpm/curated/vpm.json",
	"https://vpm.hazyshore.com/vpm/lilxyzw/vpm.json",
	"https://vpm.hazyshore.com/vpm/nadena/vpm.json",
	"https://vpm.hazyshore.com/vpm/poiyomi/vpm.json",
	"https://vpm.hazyshore.com/vpm/vrcfury/vpm.json",
}

// mirrorEntry：镜像目录里的一个仓库（vpm.hazyshore.com/data/repositories.json）。
type mirrorEntry struct {
	Name     string `json:"name"`
	Display  string `json:"displayName"`
	Provider string `json:"provider"`
	Upstream string `json:"upstream"`
	Mirror   string `json:"mirror"`
	Packages int    `json:"packages"`
	HaveUp   bool   `json:"haveUpstream,omitempty"` // 已经加了原站的这个仓库
}

const mirrorBase = "https://vpm.hazyshore.com/vpm/"

// mirrorBuiltin：镜像目录读不到时用的（2026-11-05 镜像上的 34 个仓库）。
var mirrorBuiltin = func() []mirrorEntry {
	rows := []struct {
		name, display, provider, upstream string
		packages                          int
	}{
		{"official", "VRChat Official SDK", "VRChat", "https://packages.vrchat.com/official?download", 4},
		{"curated", "VRChat Curated Packages", "VRChat", "https://packages.vrchat.com/curated?download", 8},
		{"lilxyzw", "lilToon / lilxyzw", "lilxyzw", "https://lilxyzw.github.io/vpm-repos/vpm.json", 11},
		{"nadena", "Modular Avatar / nadena", "bd_ / nadena", "https://vpm.nadena.dev/vpm.json", 4},
		{"poiyomi", "Poiyomi Shaders", "Poiyomi", "https://poiyomi.github.io/vpm/index.json", 3},
		{"vrcfury", "VRCFury", "VRCFury", "https://vcc.vrcfury.com", 1},
		{"anatawa12", "Avatar Optimizer / anatawa12", "anatawa12", "https://vpm.anatawa12.com/vpm.json", 14},
		{"avatar-pose-library", "Avatar Pose Library", "hhotatea", "https://hhotatea.github.io/AvatarPoseLibrary/index.json", 1},
		{"azukimochi", "Azukimochi Tools", "Azukimochi", "https://azukimochi.github.io/vpm-repos/index.json", 2},
		{"blendshape-filter", "BlendShape Filter", "roasun", "https://raw.githubusercontent.com/roasunda/blendshapefilter-vpm/main/index.json", 1},
		{"chocopoi", "Chocopoi Tools", "poi", "https://raw.githubusercontent.com/poi-vrc/vpm-listing/main/source.json", 3},
		{"cyantrigger", "CyanTrigger", "CyanLaser", "https://cyanlaser.github.io/CyanTrigger/index.json", 2},
		{"d4rk", "d4rk Avatar Optimizer", "d4rkpl4y3r", "https://d4rkc0d3r.github.io/vpm-repos/main.json", 1},
		{"facs", "FACS Utilities", "FACS01", "https://facs01-01.github.io/FACS-VPM-Listing/index.json", 1},
		{"guribo", "Guribo TLP", "Guribo", "https://Guribo.github.io/TLP/index.json", 8},
		{"hai-vr", "Hai-vr Tools", "Haï~", "https://hai-vr.github.io/vpm-listing/index.json", 28},
		{"hoyotoon", "HoyoToon", "HoyoToon / Meliodas", "https://hoyotoon.github.io/vpm/index.json", 1},
		{"jlchntoz", "Explosive Theorem Lab", "JLChnToZ / Vistanz", "https://xtlcdn.github.io/vpm/index.json", 14},
		{"kawaii-posing", "Kawaii Posing", "UniSaki Studio", "https://unisakistudio.github.io/KawaiiPosing/index.json", 2},
		{"kurotu", "Kurotu Packages", "kurotu", "https://kurotu.github.io/vpm-repos/vpm.json", 4},
		{"lastation", "Lastation NSFW Locomotion", "Lastation VRChat (NSFW)", "https://lastationvrchat.github.io/Lastation-Package-Listing/index.json", 1},
		{"limitex", "Avatar Compressor / Limitex", "Limitex", "https://vpm.limitex.dev/", 2},
		{"narazaka", "Narazaka Tools", "Narazaka", "https://vpm.narazaka.net/index.json", 83},
		{"ramtype0", "Ram.Type-0 Packages", "Ram.Type-0", "https://ramtype0.github.io/VpmRepository/index.json", 1},
		{"razgriz", "Raz's VPM Repo", "Razgriz", "https://vpm.razgriz.one/index.json", 2},
		{"redsim", "RED_SIM VRChat Assets", "RED_SIM", "https://redsim.github.io/vpmlisting/index.json", 3},
		{"sps-configurator", "SPS Configurator", "wholesomevr", "https://wholesomevr.github.io/SPS-Configurator/index.json", 1},
		{"suzuryg", "FaceEmo / suzuryg", "suzuryg", "https://suzuryg.github.io/vpm-repos/vpm.json", 1},
		{"textranstool", "TexTransTool", "ReinaSakiria", "https://raw.githubusercontent.com/ReinaS-64892/vpm.rs64.net/main/vpm.json", 9},
		{"thry", "Thry's VPM Listing", "Thryrallo", "https://vpm.thry.dev/index.json", 1},
		{"tliks", "Ao_425 Tools", "Ao_425 / Tliks", "https://tliks.github.io/vpm-repos/index.json", 9},
		{"vrcft-templates", "VRCFT - Jerry's Templates", "Adjerry91 / VRCFaceTracking", "https://adjerry91.github.io/VRCFaceTracking-Templates/index.json", 1},
		{"whiteflare", "Whiteflare Tools", "whiteflare", "https://whiteflare.github.io/vpm-repos/vpm.json", 4},
		{"z3y", "z3y's Packages", "z3y", "https://z3y.github.io/vpm-package-listing/index.json", 8},
	}
	out := make([]mirrorEntry, len(rows))
	for i, r := range rows {
		out[i] = mirrorEntry{Name: r.name, Display: r.display, Provider: r.provider, Upstream: r.upstream, Mirror: mirrorBase + r.name + "/vpm.json", Packages: r.packages}
	}
	return out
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
				Packages                                         json.RawMessage
			} `json:"repositories"`
		}
		if res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&d) == nil && len(d.Repositories) > 0 {
			var got []mirrorEntry
			for _, r := range d.Repositories {
				// 只认镜像自己域名下的地址
				if !strings.HasPrefix(r.Mirror, mirrorBase) || r.Name == "" {
					continue
				}
				e := mirrorEntry{Name: r.Name, Display: r.DisplayName, Provider: r.Provider, Upstream: r.Upstream, Mirror: r.Mirror}
				var pkgs []json.RawMessage
				var obj map[string]json.RawMessage
				if json.Unmarshal(r.Packages, &pkgs) == nil {
					e.Packages = len(pkgs)
				} else if json.Unmarshal(r.Packages, &obj) == nil {
					e.Packages = len(obj)
				} else {
					json.Unmarshal(r.Packages, &e.Packages)
				}
				got = append(got, e)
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
