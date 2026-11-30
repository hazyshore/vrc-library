package main

// 管理 Unity 工程里的 VPM 包（和 ALCOM 的「管理」页一样的事），全部交给附带的 vrc-get 去做：
//   查看：vrc-get info project（装了什么）、vrc-get outdated（有什么能升级）；
//   可添加的包：直接读 VCC / ALCOM 共用的仓库缓存 %LOCALAPPDATA%\VRChatCreatorCompanion\Repos\*.json（搜索不用每次联网）；
//   改动：vrc-get install / remove / upgrade（都带 -y，不在命令行里等确认——确认在页面上做）、vrc-get update（刷新仓库缓存）。
// 只认 ALCOM / VCC 工程清单里的工程，包名、版本号都先检查格式；同一时间只跑一个改动（vrc-get 会写共用的缓存）。

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

var (
	packageName    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,120}$`)
	packageVersion = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,40}$`)
	vrcGetBusy     sync.Mutex // 同一时间只跑一个会改东西的 vrc-get
)

// runVrcGet：跑 vrc-get，返回标准输出；出错时把它的输出（去掉颜色控制符）当错误信息。
func runVrcGet(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), vrcGetExe), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(ansi.ReplaceAllString(stderr.String()+"\n"+string(out), ""))
		if ctx.Err() == context.DeadlineExceeded {
			msg = "vrc-get 超时没有完成。" + msg
		}
		if msg == "" {
			msg = err.Error()
		}
		return out, errors.New(msg)
	}
	return out, nil
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// repoUnreachable：vrc-get 改动前会先刷新所有仓库，连不上时就算本机缓存里有也失败。
var repoUnreachable = regexp.MustCompile(`(?i)client error \(Connect\)|error sending request|fetching remote repo`)

type vrcGetRunner func(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error)

// packageOp：跑会改工程的命令。连不上仓库时不刷新、用本机缓存再试一次，cached 表示是这样做成的。
// 包文件还要下载，下载地址也连不上时第二次也会失败，返回第二次的错误，它说的才是真正的原因。
func packageOp(ctx context.Context, run vrcGetRunner, args []string) (out []byte, cached bool, err error) {
	out, err = run(ctx, 10*time.Minute, args...)
	if err == nil || ctx.Err() != nil || !repoUnreachable.MatchString(err.Error()) {
		return out, false, err
	}
	out, err = run(ctx, 10*time.Minute, append(args[:len(args):len(args)], "--no-update")...)
	return out, err == nil, err
}

// knownProject：只允许操作 ALCOM / VCC 工程清单里的工程（页面传来的路径要和清单里的一模一样）。
func knownProject(path string) bool {
	data, err := os.ReadFile(vccSettingsPath())
	if err != nil {
		return false
	}
	var settings struct {
		UserProjects []string `json:"userProjects"`
	}
	if json.Unmarshal(data, &settings) != nil {
		return false
	}
	for _, p := range settings.UserProjects {
		if p == path {
			return true
		}
	}
	return false
}

// unityHasProjectOpen：Unity 打开工程时会锁住 Temp/UnityLockFile。锁着时改包也行（Unity 会自动重新导入），页面上提示一下。
func unityHasProjectOpen(path string) bool {
	lock := filepath.Join(path, "Temp", "UnityLockFile")
	if _, err := os.Stat(lock); err != nil {
		return false
	}
	f, err := os.OpenFile(lock, os.O_RDWR, 0)
	if err != nil {
		return true
	}
	f.Close()
	return false
}

// requiredBy：工程里哪些包依赖哪个包（读 Packages/vpm-manifest.json 的 locked）。
// vrc-get remove 带 -y 时会照删被依赖的包（比如删掉 VRChat SDK Base，Avatars 就坏了），所以卸载前自己先查，
// 用户在页面上确认过才带 force 卸。卸了以后「缺依赖」那一栏可以补装。
func requiredBy(path string) map[string][]string {
	out, _ := dependencyInfo(path)
	return out
}

// dependencyInfo：被谁依赖，以及缺了的依赖（被依赖、却不在 locked 里：之前被单独删掉了，工程会报错）。
func dependencyInfo(path string) (map[string][]string, map[string][]string) {
	out, missing := map[string][]string{}, map[string][]string{}
	data, err := os.ReadFile(filepath.Join(path, "Packages", "vpm-manifest.json"))
	if err != nil {
		return out, missing
	}
	var m struct {
		Dependencies map[string]json.RawMessage `json:"dependencies"`
		Locked       map[string]struct {
			Dependencies map[string]string `json:"dependencies"`
		} `json:"locked"`
	}
	if json.Unmarshal(data, &m) != nil {
		return out, missing
	}
	for name, pkg := range m.Locked {
		for dep := range pkg.Dependencies {
			out[dep] = append(out[dep], name)
		}
	}
	for dep := range out {
		sort.Strings(out[dep])
		if _, ok := m.Locked[dep]; !ok {
			missing[dep] = out[dep]
		}
	}
	// 工程自己要的包还没装（比如新建工程时 VRChat SDK 没下载成功）
	for dep := range m.Dependencies {
		if _, ok := m.Locked[dep]; !ok {
			missing[dep] = append(missing[dep], "这个工程")
		}
	}
	return out, missing
}

type outdatedPackage struct {
	Name      string `json:"package_name"`
	Installed string `json:"installed_version"`
	Newer     string `json:"newer_version"`
}

type availablePackage struct {
	Name    string `json:"name"`
	Version string `json:"version"` // 最新的正式版（没有正式版时用最新的预览版）
	Author  string `json:"author,omitempty"`
	Repo    string `json:"repo,omitempty"`
	packagePresentation
}

type recommendedPackage struct {
	mirrorPackage
	Repo string `json:"repo"`
}

// 推荐顺序按用途编排，名称、说明和原始文档沿用内置目录。
var recommendedPackages = func() map[string][]recommendedPackage {
	ids := map[string][]string{
		"avatars": {
			"nadena.dev.modular-avatar",
			"jp.lilxyzw.liltoon",
			"com.anatawa12.avatar-optimizer",
			"vrchat.blackstartx.gesture-manager",
			"com.vrcfury.vrcfury",
		},
		"worlds": {"com.llealloo.audiolink", "dev.onevr.vrworldtoolkit"},
	}
	byName := map[string]recommendedPackage{}
	for _, repo := range mirrorBuiltin {
		for _, pkg := range repo.PackageNotes {
			byName[pkg.Name] = recommendedPackage{mirrorPackage: pkg, Repo: repo.Display}
		}
	}
	out := map[string][]recommendedPackage{}
	for kind, names := range ids {
		for _, name := range names {
			if pkg, ok := byName[name]; ok {
				out[kind] = append(out[kind], pkg)
			}
		}
	}
	return out
}()

// availablePackages：读仓库缓存，每个包取最新的正式版（pre：预览版也算）。同一个包出现在几个仓库里时取版本高的。
func availablePackages(pre bool) ([]availablePackage, error) {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "VRChatCreatorCompanion", "Repos")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	best := map[string]availablePackage{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var cache struct {
			Repo struct {
				Name     string `json:"name"`
				Packages map[string]struct {
					Versions map[string]struct {
						packageManifestInfo
						Author json.RawMessage `json:"author"`
					} `json:"versions"`
				} `json:"packages"`
			} `json:"repo"`
		}
		if json.Unmarshal(data, &cache) != nil {
			continue
		}
		for name, pkg := range cache.Repo.Packages {
			latest := ""
			for v := range pkg.Versions {
				if !pre && isPrerelease(v) {
					continue
				}
				if latest == "" || newerVersion(v, latest) {
					latest = v
				}
			}
			if latest == "" { // 只有预览版
				for v := range pkg.Versions {
					if latest == "" || newerVersion(v, latest) {
						latest = v
					}
				}
			}
			if latest == "" {
				continue
			}
			if old, ok := best[name]; ok && !newerVersion(latest, old.Version) {
				continue
			}
			m := pkg.Versions[latest]
			best[name] = availablePackage{Name: name, Version: latest, Author: authorName(m.Author), Repo: cache.Repo.Name, packagePresentation: m.presentation(name)}
		}
	}
	out := make([]availablePackage, 0, len(best))
	for _, p := range best {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(displayOr(out[i])) < strings.ToLower(displayOr(out[j])) })
	return out, nil
}

func displayOr(p availablePackage) string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Name
}

// authorName：author 可能是字符串，也可能是 {name, email, url}。
func authorName(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct{ Name string }
	if json.Unmarshal(raw, &o) == nil {
		return o.Name
	}
	return ""
}

// newerVersion：a 比 b 新吗（语义化版本：先比主.次.修订，同号时正式版比预览版新）。
func newerVersion(a, b string) bool {
	pa, preA := splitVersion(a)
	pb, preB := splitVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	if (preA == "") != (preB == "") {
		return preA == ""
	}
	return preA > preB
}

func isPrerelease(v string) bool {
	_, pre := splitVersion(v)
	return pre != ""
}

// packageVersions：某个包在仓库缓存里的所有版本，新的在前。
func packageVersions(name string) []string {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "VRChatCreatorCompanion", "Repos")
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	seen := map[string]bool{}
	var out []string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var cache struct {
			Repo struct {
				Packages map[string]struct {
					Versions map[string]json.RawMessage `json:"versions"`
				} `json:"packages"`
			} `json:"repo"`
		}
		if json.Unmarshal(data, &cache) != nil {
			continue
		}
		for v := range cache.Repo.Packages[name].Versions {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return newerVersion(out[i], out[j]) })
	return out
}

func splitVersion(v string) ([3]int, string) {
	v = strings.SplitN(v, "+", 2)[0]
	core, pre, _ := strings.Cut(v, "-")
	var n [3]int
	for i, part := range strings.SplitN(core, ".", 3) {
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			n[i] = n[i]*10 + int(r-'0')
		}
	}
	return n, pre
}

// handlePackageAPI：/api/project（GET 详情）、/api/project/outdated（GET 能升级的）、/api/packages（GET 可添加的）、
// /api/project/op（POST 改动）、/api/repos/update（POST 刷新仓库缓存）。返回 false 表示不是这些地址。
func handlePackageAPI(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/project":
		path := r.URL.Query().Get("path")
		if !knownProject(path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		p := unityProject{Name: filepath.Base(path), Path: path, Exists: true}
		exe, _ := os.Executable()
		projectInfo(r.Context(), filepath.Join(filepath.Dir(exe), vrcGetExe), &p)
		loadProjectPackageNotes(&p)
		deps, missing := dependencyInfo(path)
		writeJSON(w, 200, map[string]any{"project": p, "unityOpen": unityHasProjectOpen(path), "requiredBy": deps, "missing": missing})
	case r.Method == http.MethodGet && r.URL.Path == "/api/project/outdated":
		path := r.URL.Query().Get("path")
		if !knownProject(path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		args := []string{"outdated", "-p", path, "--json-format", "1"}
		if r.URL.Query().Get("pre") == "1" {
			args = append(args, "--prerelease")
		}
		if r.URL.Query().Get("online") != "1" {
			args = append(args, "--no-update") // 默认用本地缓存，快；「检查更新」时才联网刷新
		}
		out, err := runVrcGet(r.Context(), 2*time.Minute, args...)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return true
		}
		var list []outdatedPackage
		if err := json.Unmarshal(out, &list); err != nil {
			writeJSON(w, 502, map[string]string{"error": "vrc-get 的输出读不懂：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"outdated": list})
	case r.Method == http.MethodGet && r.URL.Path == "/api/packages":
		list, err := availablePackages(r.URL.Query().Get("pre") == "1")
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"packages": list, "recommendations": recommendedPackages})
	case r.Method == http.MethodGet && r.URL.Path == "/api/packages/versions":
		name := r.URL.Query().Get("name")
		if !packageName.MatchString(name) {
			writeJSON(w, 400, map[string]string{"error": "包名格式不对"})
			return true
		}
		writeJSON(w, 200, map[string]any{"versions": packageVersions(name)})
	case r.Method == http.MethodPost && r.URL.Path == "/api/repos/update":
		vrcGetBusy.Lock()
		defer vrcGetBusy.Unlock()
		if _, err := runVrcGet(r.Context(), 3*time.Minute, "update"); err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case r.Method == http.MethodPost && r.URL.Path == "/api/project/op":
		var body struct {
			Path, Op, Name, Version string
			Pre                     bool // 「显示预览版」开着：升级、检查更新也算预览版
			Force                   bool
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
		if !knownProject(body.Path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		if !packageName.MatchString(body.Name) {
			writeJSON(w, 400, map[string]string{"error": "包名格式不对"})
			return true
		}
		if body.Version != "" && !packageVersion.MatchString(body.Version) {
			writeJSON(w, 400, map[string]string{"error": "版本号格式不对"})
			return true
		}
		var args []string
		switch body.Op {
		case "install", "install-import-dependency":
			if body.Op == "install-import-dependency" && isProjectSDK(body.Name) {
				writeJSON(w, 400, map[string]string{"error": "素材导入不能安装或切换工程 SDK，请在工程管理中核对"})
				return true
			}
			args = []string{"install", "-p", body.Path, "-y", body.Name}
			if body.Version != "" {
				args = append(args, body.Version)
			}
		case "remove":
			if deps := requiredBy(body.Path)[body.Name]; len(deps) > 0 && !body.Force {
				writeJSON(w, 409, map[string]string{"error": "这个包被 " + strings.Join(deps, "、") + " 依赖，要确认后才能卸载"})
				return true
			}
			args = []string{"remove", "-p", body.Path, "-y", body.Name}
		case "reinstall":
			args = []string{"reinstall", "-p", body.Path, "-y", body.Name}
		case "upgrade":
			args = []string{"upgrade", "-p", body.Path, "-y", body.Name}
			if body.Version != "" {
				args = append(args, body.Version)
			}
		case "downgrade":
			if body.Version == "" {
				writeJSON(w, 400, map[string]string{"error": "降级要指定版本"})
				return true
			}
			args = []string{"downgrade", "-p", body.Path, "-y", body.Name, body.Version}
		default:
			writeJSON(w, 400, map[string]string{"error": "不支持的操作"})
			return true
		}
		if args[0] != "reinstall" && args[0] != "remove" && (body.Pre || isPrerelease(body.Version)) {
			args = append(args, "--prerelease")
		}
		vrcGetBusy.Lock()
		defer vrcGetBusy.Unlock()
		out, cached, err := projectPackageOp(r.Context(), runVrcGet, args, body.Path, body.Name, body.Version, body.Pre)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"ok": true, "cached": cached, "output": strings.TrimSpace(ansi.ReplaceAllString(string(out), ""))})
	default:
		return false
	}
	return true
}
