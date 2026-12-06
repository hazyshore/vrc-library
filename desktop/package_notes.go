package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type packagePresentation struct {
	DisplayName      string `json:"displayName,omitempty"`
	Description      string `json:"description,omitempty"`
	Summary          string `json:"summary,omitempty"`
	DocumentationURL string `json:"documentationUrl,omitempty"`
}

type packageManifestInfo struct {
	Name             string `json:"name"`
	DisplayName      string `json:"displayName"`
	Description      string `json:"description"`
	DocumentationURL string `json:"documentationUrl"`
	URL              string `json:"url"`
}

func (m packageManifestInfo) presentation(name string) packagePresentation {
	note, ok := packageNotes[name]
	if !ok {
		note = mirrorPackageNotes[name]
	}
	doc := packageWebURL(m.DocumentationURL)
	if doc == "" {
		doc = note.documentation
	}
	if doc == "" {
		// 包作者通过 GitHub Releases 发布时，仓库首页通常提供原版说明。
		// 只保留仓库路径，丢弃下载地址上的参数。
		if u, err := url.Parse(packageWebURL(m.URL)); err == nil && u.Host == "github.com" {
			parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
			if len(parts) >= 5 && parts[2] == "releases" && parts[3] == "download" &&
				parts[0] != "" && parts[1] != "" && parts[0] != "." && parts[1] != "." &&
				parts[0] != ".." && parts[1] != ".." {
				doc = (&url.URL{Scheme: "https", Host: "github.com", Path: "/" + strings.Join(parts[:2], "/")}).String()
			}
		}
	}
	return packagePresentation{
		DisplayName:      strings.TrimSpace(m.DisplayName),
		Description:      strings.TrimSpace(m.Description),
		Summary:          note.summary,
		DocumentationURL: doc,
	}
}

func packageWebURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return u.String()
}

// 只在打开管理抽屉时读取已装版本的 manifest，工程列表保持轻量。
func loadProjectPackageNotes(p *unityProject) {
	for i := range p.Packages {
		pkg := &p.Packages[i]
		var manifest packageManifestInfo
		if packageName.MatchString(pkg.Name) {
			data, err := os.ReadFile(filepath.Join(p.Path, "Packages", pkg.Name, "package.json"))
			if err == nil {
				if err := json.Unmarshal(data, &manifest); err != nil || manifest.Name != pkg.Name {
					manifest = packageManifestInfo{}
				}
			}
		}
		pkg.packagePresentation = manifest.presentation(pkg.Name)
	}
}

type packageNote struct {
	summary       string
	documentation string
}

// 镜像之外的包同样按包 ID 匹配用途，避免把同名插件或分支混为一谈。
var packageNotes = map[string]packageNote{
	"cc.moyuer.avatartoolkit":            {"VRChat Avatar 改模辅助工具箱，集中提供常用编辑工具。", ""},
	"com.coplaydev.unity-mcp":            {"让支持 MCP 的 AI 助手读取和操作 Unity 编辑器。", "https://github.com/CoplayDev/unity-mcp"},
	"com.dreadscripts.hierarchyplus":     {"增强 Unity 层级面板，提供组件图标、引导线、行配色等。", ""},
	"com.hazyshore.vrclib":               {"提供 MMD 本地播放器、Avatar 性能检查、工程瘦身、工作区增强和插件汉化。", ""},
	"com.pmx2vrc.converter":              {"把 PMX 模型转换为 FBX 并辅助配置为 VRChat Avatar。", ""},
	"com.triturbo.blendshare":            {"单独导出和应用形态键数据，方便分享改动。", ""},
	"com.triturbo.facetrackingframework": {"为 VRChat Avatar 模块化配置面捕形态键、动画和参数。", ""},
	"com.unity.formats.fbx":              {"将 Unity 场景里的网格和动画导出为 FBX，供建模软件继续编辑。", ""},
	"com.vrcfury.temp":                   {"VRCFury 生成的临时资源包，用于存放处理过程中的文件。", "https://vrcfury.com/"},
	"dev.hai-vr.prefabulous.universal":   {"为 Avatar 提供常用的模块化构建与网格处理组件。", ""},
	"gogoloco":                           {"给 Avatar 增加坐姿、躺姿和移动控制菜单。", ""},
	"satania.tools.nailsetup":            {"将美甲配件安装到 Avatar 的手指上。", ""},
	"yagihata.radialinventorysystem.v4":  {"生成 VRChat 表情菜单，让玩家切换衣服和道具的显示状态。", ""},
}
