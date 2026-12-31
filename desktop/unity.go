package main

// 在 Unity 中打开、添加现有工程、从列表移除（都和 ALCOM 一样）：
//   打开：按工程 ProjectSettings/ProjectVersion.txt 里的版本找 Unity——settings.json 的 unityEditors、
//         Unity Hub 的默认安装位置（C:\Program Files\Unity\Hub\Editor\版本\Editor\Unity.exe）和它的「其他安装位置」
//         （%APPDATA%\UnityHub\secondaryInstallPath.json）；启动 Unity.exe -projectPath 工程（ALCOM 默认也不加别的参数）。
//         Unity 已经开着这个工程（Temp/UnityLockFile 被锁）时不再开第二个。
//   添加现有工程：选文件夹，要有 ProjectSettings/ProjectVersion.txt，加进 settings.json 的 userProjects（addUserProject）。
//   从列表移除：只从 userProjects 里拿掉这一项，不删任何文件。和 addUserProject 一样只改这一处文字，先备份、写临时文件再改名。

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"regexp"
	"strconv"
)

// projectUnityVersion：工程要的 Unity 版本（ProjectVersion.txt 的 m_EditorVersion）。
func projectUnityVersion(project string) (string, error) {
	f, err := os.Open(filepath.Join(project, "ProjectSettings", "ProjectVersion.txt"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "m_EditorVersion:"); ok {
			return strings.TrimSpace(v), nil
		}
	}
	return "", errors.New("ProjectVersion.txt 里没有 Unity 版本")
}

var unityRelease = regexp.MustCompile(`^(\d+\.\d+)\.(\d+)f(\d+)$`)

// unityUpgradeTarget：工程要的版本没装时，能安全升到的版本：同一大版本里（2022.3.x）已安装的最新正式版，而且要比工程新。
// 跨大版本要走迁移，这里不给；工程要的版本装了就不用升。
func unityUpgradeTarget(version string, editors map[string]string) string {
	if editors[version] != "" {
		return ""
	}
	from := unityRelease.FindStringSubmatch(version)
	if from == nil {
		return ""
	}
	rank := func(m []string) int {
		patch, _ := strconv.Atoi(m[2])
		build, _ := strconv.Atoi(m[3])
		return patch*1000 + build
	}
	best, bestRank := "", rank(from)
	for candidate := range editors {
		if m := unityRelease.FindStringSubmatch(candidate); m != nil && m[1] == from[1] && rank(m) > bestRank {
			best, bestRank = candidate, rank(m)
		}
	}
	return best
}

// unityEditors：本机装了的 Unity，版本 → Unity.exe。
func unityEditors() map[string]string {
	out := map[string]string{}
	add := func(exe string) {
		v := versionInDir.FindString(exe)
		if v == "" || out[v] != "" {
			return
		}
		if info, err := os.Stat(exe); err == nil && !info.IsDir() {
			out[v] = exe
		}
	}
	if s, _, err := readVccSettings(); err == nil {
		for _, exe := range s.UnityEditors {
			add(exe)
		}
	}
	dirs := []string{filepath.Join(os.Getenv("ProgramFiles"), "Unity", "Hub", "Editor")}
	if data, err := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), "UnityHub", "secondaryInstallPath.json")); err == nil {
		var p string
		if json.Unmarshal(data, &p) == nil && p != "" {
			dirs = append(dirs, p)
		}
	}
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				add(filepath.Join(dir, e.Name(), "Editor", "Unity.exe"))
			}
		}
	}
	return out
}

func sortedVersions(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// removeUserProject：从 settings.json 的 userProjects 里拿掉 path 这一项（大小写不同也算同一个）。
// 只删这一项的文字和它旁边的一个逗号，其余一个字节不动；删完要还是合法 JSON、而且少了正好一项，才写回去。
func removeUserProject(path string) error {
	settingsPath := vccSettingsPath()
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	open, items, err := userProjectSpans(data)
	if err != nil {
		return err
	}
	idx := -1
	for i, it := range items {
		if strings.EqualFold(filepath.Clean(it.value), filepath.Clean(path)) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil
	}
	// 要删的范围：不是最后一项时删到下一项开头（连同逗号和换行缩进）；是最后一项时从上一项结尾删起；只有它一项时删掉中括号里的全部
	var from, to int
	switch {
	case len(items) == 1:
		from, to = open, closeBracket(data, items[0].end)
	case idx < len(items)-1:
		from, to = items[idx].start, items[idx+1].start
	default:
		from, to = items[idx-1].end, items[idx].end
	}
	out := append(append([]byte{}, data[:from]...), data[to:]...)
	var before, after vccSettings
	_ = json.Unmarshal(data, &before)
	if err := json.Unmarshal(out, &after); err != nil || len(after.UserProjects) != len(before.UserProjects)-1 {
		return errors.New("改设置文件时出了意外，没有写回去")
	}
	_ = os.WriteFile(settingsPath+".vrclib-bak", data, 0o600)
	tmp := settingsPath + ".vrclib-tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, settingsPath)
}

type stringSpan struct {
	start, end int // 引号在内
	value      string
}

// userProjectSpans：userProjects 数组里每个字符串在文件里的位置。open 是「[」后面一位。
func userProjectSpans(data []byte) (int, []stringSpan, error) {
	key := strings.Index(string(data), `"userProjects"`)
	if key < 0 {
		return 0, nil, errors.New("设置文件里没有 userProjects")
	}
	rel := strings.IndexByte(string(data[key:]), '[')
	if rel < 0 {
		return 0, nil, errors.New("设置文件的 userProjects 格式不对")
	}
	open := key + rel + 1
	var items []stringSpan
	for i := open; i < len(data); i++ {
		switch c := data[i]; {
		case c == ']':
			return open, items, nil
		case c == '"':
			j := i + 1
			for ; j < len(data) && data[j] != '"'; j++ {
				if data[j] == '\\' {
					j++
				}
			}
			if j >= len(data) {
				break
			}
			var v string
			if err := json.Unmarshal(data[i:j+1], &v); err != nil {
				return 0, nil, err
			}
			items = append(items, stringSpan{start: i, end: j + 1, value: v})
			i = j
		case c == ',' || c == ' ' || c == '\t' || c == '\r' || c == '\n':
		default:
			return 0, nil, errors.New("设置文件的 userProjects 格式不对")
		}
	}
	return 0, nil, errors.New("设置文件的 userProjects 没有结尾")
}

func closeBracket(data []byte, from int) int {
	for i := from; i < len(data); i++ {
		if data[i] == ']' {
			return i
		}
	}
	return from
}

// isUnityProject：有 ProjectSettings/ProjectVersion.txt 才算 Unity 工程。
func isUnityProject(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "ProjectSettings", "ProjectVersion.txt"))
	return err == nil
}

// handleUnityAPI：/api/project/open、/api/project/pick-existing、/api/project/add、/api/project/remove、/api/project/order（都是 POST）。
func (a *desktopApp) handleUnityAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	if r.URL.Path == "/api/project/order" {
		var order struct{ Paths []string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&order); err != nil || len(order.Paths) > 5000 {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
		if err := a.saveConfig(func(c *config) { c.ProjectOrder = order.Paths }); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return true
	}
	switch r.URL.Path {
	case "/api/project/open", "/api/project/pick-existing", "/api/project/add", "/api/project/remove":
	default:
		return false
	}
	var body struct{ Path string }
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body)
	switch r.URL.Path {
	case "/api/project/open":
		if !knownProject(body.Path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		if unityHasProjectOpen(body.Path) {
			writeJSON(w, 409, map[string]string{"error": "Unity 已经开着这个工程了"})
			return true
		}
		exe, version, msg := findUnity(body.Path)
		if version == "" {
			writeJSON(w, 400, map[string]string{"error": msg})
			return true
		}
		if exe == "" {
			writeJSON(w, 404, map[string]any{"error": msg, "missing": version})
			return true
		}
		cmd := exec.Command(exe, "-projectPath", body.Path)
		cmd.Dir = body.Path
		if err := cmd.Start(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "启动 Unity 失败：" + err.Error()})
			return true
		}
		go func() { _ = cmd.Wait() }()
		writeJSON(w, 200, map[string]string{"unity": version})
	case "/api/project/pick-existing":
		dir, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: a.text("选择要添加的 Unity 工程文件夹")})
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]string{"path": dir})
	case "/api/project/add":
		dir := filepath.Clean(strings.TrimSpace(body.Path))
		if !filepath.IsAbs(dir) || !isUnityProject(dir) {
			writeJSON(w, 400, map[string]string{"error": "这个文件夹不是 Unity 工程（里面没有 ProjectSettings\\ProjectVersion.txt）"})
			return true
		}
		if knownProject(dir) {
			writeJSON(w, 409, map[string]string{"error": "这个工程已经在列表里了"})
			return true
		}
		if err := addUserProject(dir); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		_, err := os.Stat(filepath.Join(dir, "Packages", "vpm-manifest.json"))
		writeJSON(w, 200, map[string]any{"path": dir, "vpm": err == nil})
	case "/api/project/remove":
		if !knownProject(body.Path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		if err := removeUserProject(body.Path); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
	return true
}
