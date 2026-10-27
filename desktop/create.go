package main

// 新建 Unity 工程（和 ALCOM 的「新建工程」一样）：
//   1. 复制模板：third_party/alcom-templates（ALCOM 仓库 gui-v1.1.9 的 vrc-get-gui/project-templates，MIT），
//      Avatars / Worlds 各有 2022.3.22f1、2022.3.6f1、2019.4.31f1；「空白」只建 Assets、Packages、ProjectSettings/ProjectVersion.txt。
//   2. ProjectSettings.asset 里的 productGUID 换成新的随机值、productName 换成工程名（模板里是全 0 和占位符）。
//   3. 把工程路径加进 VCC / ALCOM 共用的 settings.json 的 userProjects——ALCOM 启动时以它为准同步自己的数据库，所以 ALCOM 里也看得到。
//      只做最小的文字插入（其余字段、顺序原样不动），先备份成 settings.json.vrclib-bak，写临时文件再改名。
//   4. vrc-get resolve：按模板的 vpm-manifest.json 装 VRChat SDK（要联网下载）。这一步失败时工程照样建好了，提示去「管理」里补。

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unsafe"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

//go:embed all:third_party/alcom-templates
var templateFiles embed.FS

const templateRoot = "third_party/alcom-templates"

var (
	// 模板目录名：avatars-2022.3.22f1
	templateDir  = regexp.MustCompile(`^(avatars|worlds)-(\d{4}\.\d+\.\d+f\d+)$`)
	unityVersion = regexp.MustCompile(`^\d{4}\.\d+\.\d+[abfp]\d+$`)
	versionInDir = regexp.MustCompile(`\d{4}\.\d+\.\d+[abfp]\d+`)
	badNameChars = `\/:*?"<>|`
)

type projectTemplate struct {
	Kind  string `json:"kind"` // avatars | worlds | blank
	Unity string `json:"unity"`
}

// templates：内置的模板（Avatars / Worlds × Unity 版本），新的版本排前面。
func templates() []projectTemplate {
	entries, _ := fs.ReadDir(templateFiles, templateRoot)
	var out []projectTemplate
	for _, e := range entries {
		if m := templateDir.FindStringSubmatch(e.Name()); e.IsDir() && m != nil {
			out = append(out, projectTemplate{Kind: m[1], Unity: m[2]})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Unity > out[j].Unity })
	return out
}

// vccSettings：settings.json 里新建工程要用的几项。
type vccSettings struct {
	UserProjects       []string `json:"userProjects"`
	UnityEditors       []string `json:"unityEditors"`
	DefaultProjectPath string   `json:"defaultProjectPath"`
	ProjectBackupPath  string   `json:"projectBackupPath"`
}

func readVccSettings() (vccSettings, []byte, error) {
	var s vccSettings
	data, err := os.ReadFile(vccSettingsPath())
	if err != nil {
		return s, nil, err
	}
	err = json.Unmarshal(data, &s)
	return s, data, err
}

// installedUnity：Unity Hub 装了哪些版本（从 unityEditors 里的路径认版本号）。
func installedUnity(s vccSettings) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range s.UnityEditors {
		if v := versionInDir.FindString(p); v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// defaultProjectDir：ALCOM 的默认位置（设置里有就用设置里的，否则 用户目录\ALCOM\Projects）。
func defaultProjectDir(s vccSettings) string {
	if s.DefaultProjectPath != "" {
		return s.DefaultProjectPath
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "ALCOM", "Projects")
}

// processRunning：有没有叫这个名字的进程（ALCOM 开着时，新工程要重开 ALCOM 才看得到）。
func processRunning(name string) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) {
			return true
		}
	}
	return false
}

// validProjectName：工程名就是文件夹名，不能有 Windows 不允许的字符。
func validProjectName(name string) error {
	switch {
	case name == "":
		return errors.New("请填写工程名")
	case len([]rune(name)) > 80:
		return errors.New("工程名太长了")
	case strings.ContainsAny(name, badNameChars) || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " "):
		return errors.New(`工程名不能有 \ / : * ? " < > |，也不能以点或空格结尾`)
	}
	for _, r := range name {
		if r < 32 {
			return errors.New("工程名里有控制字符")
		}
	}
	return nil
}

// copyTemplate：把内置模板复制到 dest（dest 已经建好、是空的）。
func copyTemplate(kind, unity, dest string) error {
	if kind == "blank" {
		for _, d := range []string{"Assets", "Packages", "ProjectSettings"} {
			if err := os.MkdirAll(filepath.Join(dest, d), 0o755); err != nil {
				return err
			}
		}
		return os.WriteFile(filepath.Join(dest, "ProjectSettings", "ProjectVersion.txt"), []byte("m_EditorVersion: "+unity+"\n"), 0o644)
	}
	root := templateRoot + "/" + kind + "-" + unity
	if _, err := fs.Stat(templateFiles, root); err != nil {
		return errors.New("没有这个模板：" + kind + " " + unity)
	}
	return fs.WalkDir(templateFiles, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dest, filepath.FromSlash(strings.TrimPrefix(p, root)))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Name() == ".gitkeep" {
			return nil // 模板仓库里占位用的
		}
		data, err := templateFiles.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// setProjectNameAndGUID：和 ALCOM 一样，改 ProjectSettings.asset 里 productGUID、productName 两行的值。
func setProjectNameAndGUID(dest, name string) error {
	path := filepath.Join(dest, "ProjectSettings", "ProjectSettings.asset")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // 空白工程没有这个文件，Unity 第一次打开时自己生成
		}
		return err
	}
	guid := make([]byte, 16)
	_, _ = rand.Read(guid)
	quoted := `"` + strings.NewReplacer(`"`, `\"`, "\n", `\n`, "\r", `\r`).Replace(name) + `"`
	data = setYAMLValue(data, "productGUID: ", hex.EncodeToString(guid))
	data = setYAMLValue(data, "productName: ", quoted)
	return os.WriteFile(path, data, 0o644)
}

func setYAMLValue(data []byte, key, value string) []byte {
	i := bytes.Index(data, []byte(key))
	if i < 0 || (i > 0 && data[i-1] != ' ' && data[i-1] != '\n' && data[i-1] != '\t') {
		return data
	}
	start := i + len(key)
	end := bytes.IndexByte(data[start:], '\n')
	if end < 0 {
		return data
	}
	end += start
	if end > start && data[end-1] == '\r' {
		end--
	}
	return append(append(append([]byte{}, data[:start]...), value...), data[end:]...)
}

// addUserProject：把 path 加到 settings.json 的 userProjects 最前面（ALCOM 新建工程后也排在最前）。
// 只插入这一段文字，其余内容一个字节不动；插完必须还是合法 JSON、而且读得出这个路径，才写回去。
func addUserProject(path string) error {
	settingsPath := vccSettingsPath()
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		return err
	}
	var s vccSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return errors.New("VCC / ALCOM 的设置文件读不懂：" + err.Error())
	}
	for _, p := range s.UserProjects {
		if strings.EqualFold(filepath.Clean(p), filepath.Clean(path)) {
			return nil
		}
	}
	key := bytes.Index(data, []byte(`"userProjects"`))
	if key < 0 {
		return errors.New("设置文件里没有 userProjects（新版 ALCOM 只用自己的数据库）：工程已经建好，请在 ALCOM 里用「添加现有工程」加进去")
	}
	open := bytes.IndexByte(data[key:], '[')
	if open < 0 {
		return errors.New("设置文件的 userProjects 格式不对")
	}
	open += key + 1
	quoted, _ := json.Marshal(path)
	rest := data[open:]
	trimmed := bytes.TrimLeft(rest, " \t\r\n")
	var insert []byte
	if len(trimmed) > 0 && trimmed[0] == ']' {
		insert = quoted
	} else {
		ws := rest[:len(rest)-len(trimmed)] // 沿用原来第一项前面的换行和缩进
		insert = append(append(append([]byte{}, ws...), quoted...), ',')
	}
	out := append(append(append([]byte{}, data[:open]...), insert...), data[open:]...)
	var check vccSettings
	if err := json.Unmarshal(out, &check); err != nil || len(check.UserProjects) != len(s.UserProjects)+1 || check.UserProjects[0] != path {
		return errors.New("改设置文件时出了意外，没有写回去：工程已经建好，请在 ALCOM 里用「添加现有工程」加进去")
	}
	_ = os.WriteFile(settingsPath+".vrclib-bak", data, 0o600)
	tmp := settingsPath + ".vrclib-tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, settingsPath)
}

// handleCreateAPI：/api/create/options（GET）、/api/create/pick-folder（POST）、/api/create（POST）。
func (a *desktopApp) handleCreateAPI(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/create/options":
		s, _, err := readVccSettings()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "读不了 VCC / ALCOM 的设置：" + err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]any{"templates": templates(), "installed": installedUnity(s), "location": defaultProjectDir(s), "alcomRunning": processRunning("ALCOM.exe")})
	case r.Method == http.MethodPost && r.URL.Path == "/api/create/pick-folder":
		var body struct{ From string }
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body)
		opts := wailsruntime.OpenDialogOptions{Title: "新工程放在哪个文件夹"}
		if info, err := os.Stat(body.From); err == nil && info.IsDir() {
			opts.DefaultDirectory = body.From
		}
		dir, err := wailsruntime.OpenDirectoryDialog(a.ctx, opts)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return true
		}
		writeJSON(w, 200, map[string]string{"location": dir})
	case r.Method == http.MethodPost && r.URL.Path == "/api/create":
		var body struct{ Kind, Unity, Name, Location string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
		body.Name = strings.TrimSpace(body.Name)
		if err := validProjectName(body.Name); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return true
		}
		if body.Kind != "avatars" && body.Kind != "worlds" && body.Kind != "blank" {
			writeJSON(w, 400, map[string]string{"error": "工程类型不对"})
			return true
		}
		if !unityVersion.MatchString(body.Unity) {
			writeJSON(w, 400, map[string]string{"error": "Unity 版本格式不对"})
			return true
		}
		if !filepath.IsAbs(body.Location) {
			writeJSON(w, 400, map[string]string{"error": "请选择新工程放在哪个文件夹"})
			return true
		}
		if err := os.MkdirAll(body.Location, 0o755); err != nil {
			writeJSON(w, 400, map[string]string{"error": "建不了这个文件夹：" + err.Error()})
			return true
		}
		dest := filepath.Join(body.Location, body.Name)
		// 先单独建工程文件夹：已经有同名的就停（不往别人的文件夹里写东西）
		if err := os.Mkdir(dest, 0o755); err != nil {
			if errors.Is(err, os.ErrExist) {
				writeJSON(w, 409, map[string]string{"error": "那里已经有一个叫「" + body.Name + "」的文件夹了，换个名字"})
			} else {
				writeJSON(w, 500, map[string]string{"error": "建不了工程文件夹：" + err.Error()})
			}
			return true
		}
		err := copyTemplate(body.Kind, body.Unity, dest)
		if err == nil {
			err = setProjectNameAndGUID(dest, body.Name)
		}
		if err != nil {
			_ = os.RemoveAll(dest) // 刚建的、还没登记的半成品
			writeJSON(w, 500, map[string]string{"error": "建工程失败：" + err.Error()})
			return true
		}
		result := map[string]any{"path": dest}
		if err := addUserProject(dest); err != nil {
			result["warning"] = err.Error()
			writeJSON(w, 200, result)
			return true
		}
		if body.Kind != "blank" {
			vrcGetBusy.Lock()
			_, err := runVrcGet(r.Context(), 10*time.Minute, "resolve", "-p", dest)
			vrcGetBusy.Unlock()
			if err != nil {
				result["warning"] = "工程建好了，但 VRChat SDK 没装上（" + firstLine(err.Error()) + "）。可以在「管理」里点「补装」重试。"
			}
		}
		writeJSON(w, 200, result)
	default:
		return false
	}
	return true
}
