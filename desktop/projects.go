package main

// Unity 工程列表（只读）：工程清单读 VCC / ALCOM 共用的 %LOCALAPPDATA%\VRChatCreatorCompanion\settings.json 里的 userProjects，
// 每个工程装了哪些包问附带的 vrc-get（`vrc-get info project -p 工程 --json-format 1`）。
// vrc-get 的「列出工程」（vcc project list）是实验功能，官方发布的程序里没有，所以清单自己读。
// 这里不改任何东西：不写 settings.json，不装包。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const vrcGetExe = "vrc-get.exe"

type projectPackage struct {
	Name      string `json:"name"`
	Installed string `json:"installed,omitempty"` // Packages 文件夹里实际装着的版本
	Locked    string `json:"locked,omitempty"`    // vpm-manifest.json 里锁定的版本
	packagePresentation
}

type unityProject struct {
	Name     string           `json:"name"`
	Path     string           `json:"path"`
	Exists   bool             `json:"exists"`
	Unity    string           `json:"unity,omitempty"`
	Kind     string           `json:"kind,omitempty"` // avatars | worlds | 空：看不出来
	Packages []projectPackage `json:"packages,omitempty"`
	Error    string           `json:"error,omitempty"`
	Open     bool             `json:"open,omitempty"` // Unity 正开着这个工程
	// 工程要的 Unity 没装时，可以升到的已安装版本（unityUpgradeTarget）
	UnityUpgrade string `json:"unityUpgrade,omitempty"`
	// LastOpened：最近一次在 Unity 里打开的时间（Unix 毫秒，projectLastOpened）；0 = 看不出来
	LastOpened int64 `json:"lastOpened,omitempty"`
}

// projectLastFiles：Unity 打开、用着、关掉工程时会更新的文件，取最新的修改时间当「最近打开」。
// 不靠 Unity Hub 或 ALCOM 的记录，所以从哪里打开的都算。
var projectLastFiles = []string{
	`Library\LastSceneManagerSetup.txt`,     // 关工程时写
	`Library\ArtifactDB`,                    // 打开后导入资源时写
	`UserSettings\EditorUserSettings.asset`, // 关工程时写
	`Library\EditorUserBuildSettings.asset`,
}

// projectLastOpened：取上面几个文件里最新的修改时间（Unity 正开着的工程，页面上直接排最前、显示「正在用」）。
func projectLastOpened(path string) int64 {
	var last time.Time
	for _, f := range projectLastFiles {
		if info, err := os.Stat(filepath.Join(path, f)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	if last.IsZero() {
		return 0
	}
	return last.UnixMilli()
}

// vccSettingsPath：VCC 和 ALCOM 共用的设置文件。
func vccSettingsPath() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "VRChatCreatorCompanion", "settings.json")
}

// listProjects：读工程清单，再并行问 vrc-get 每个工程的信息（同时最多 4 个，每个最多 20 秒）。
func listProjects(ctx context.Context) ([]unityProject, error) {
	data, err := os.ReadFile(vccSettingsPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("没找到 VCC / ALCOM 的设置文件，请先用 ALCOM（或 VCC）建立或添加 Unity 工程")
		}
		return nil, err
	}
	var settings struct {
		UserProjects []string `json:"userProjects"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, errors.New("VCC / ALCOM 的设置文件读不懂：" + err.Error())
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	vrcGet := filepath.Join(filepath.Dir(exe), vrcGetExe)
	if _, err := os.Stat(vrcGet); err != nil {
		return nil, errors.New("找不到 " + vrcGetExe + "，请把它和桌面程序放在同一个文件夹")
	}

	out := make([]unityProject, len(settings.UserProjects))
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, path := range settings.UserProjects {
		out[i] = unityProject{Name: filepath.Base(path), Path: path}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			out[i].Error = "文件夹不在了（被移动或删除）"
			continue
		}
		out[i].Exists = true
		out[i].Open = unityHasProjectOpen(path)
		out[i].LastOpened = projectLastOpened(path)
		wg.Add(1)
		go func(p *unityProject) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			projectInfo(ctx, vrcGet, p)
		}(&out[i])
	}
	wg.Wait()
	editors := unityEditors()
	for i := range out {
		if out[i].Unity != "" {
			out[i].UnityUpgrade = unityUpgradeTarget(out[i].Unity, editors)
		}
	}
	return out, nil
}

// orderProjects：按保存的顺序排，没排过的（新加的）接在后面，保持 ALCOM / VCC 清单里的先后。
func orderProjects(list []unityProject, order []string) {
	key := func(path string) string { return strings.ToLower(filepath.Clean(path)) }
	rank := make(map[string]int, len(order))
	for i, path := range order {
		rank[key(path)] = i
	}
	at := func(p unityProject) int {
		if i, ok := rank[key(p.Path)]; ok {
			return i
		}
		return len(order)
	}
	sort.SliceStable(list, func(i, j int) bool { return at(list[i]) < at(list[j]) })
}

func projectInfo(ctx context.Context, vrcGet string, p *unityProject) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, vrcGet, "info", "project", "-p", p.Path, "--json-format", "1")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	data, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			p.Error = "vrc-get 读不了这个工程：" + firstLine(string(exitErr.Stderr))
		} else {
			p.Error = "vrc-get 读不了这个工程：" + err.Error()
		}
		return
	}
	var info struct {
		UnityVersion string           `json:"unity_version"`
		Packages     []projectPackage `json:"packages"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		p.Error = "vrc-get 的输出读不懂：" + err.Error()
		return
	}
	p.Unity, p.Packages = info.UnityVersion, info.Packages
	for _, pkg := range info.Packages {
		switch pkg.Name {
		case "com.vrchat.avatars":
			p.Kind = "avatars"
		case "com.vrchat.worlds":
			p.Kind = "worlds"
		}
	}
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' || r == '\r' {
			return s[:i]
		}
	}
	return s
}
