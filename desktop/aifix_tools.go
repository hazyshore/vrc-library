package main

// AI 改模能用的工具：大部分转给工程里的 MCP for Unity（third_party/unity-mcp，只用 C# 端，桌面版直接连它的本机 TCP 桥），
// read_file / edit_script / read_compile_errors 由桌面版自己做（安全模式下也能用，改脚本走 aifix_apply.go 的备份）。
// 分级：auto 直接执行；confirm 每次问用户；工具表里没有的不开放（Unity 端另有白名单 VrcLibraryToolAllowlist）。

import (
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

//go:embed all:third_party/unity-mcp
var mcpFiles embed.FS

const (
	mcpRoot   = "third_party/unity-mcp"
	mcpName   = "com.coplaydev.unity-mcp"
	mcpMarker = "Editor/Services/Transport/VrcLibraryToolAllowlist.cs" // 有它才是我们改过的副本
)

func mcpInstalled(project string) bool {
	_, err := os.Stat(filepath.Join(project, "Packages", mcpName, filepath.FromSlash(mcpMarker)))
	return err == nil
}

// installMCP：和 installPlugin 一样，先写临时文件夹再换上去。别人自己装的同名包不覆盖。依赖由 Unity 按 package.json 解析。
func installMCP(project string) error {
	pkgs := filepath.Join(project, "Packages")
	if info, err := os.Stat(pkgs); err != nil || !info.IsDir() {
		return errors.New("这个工程没有 Packages 文件夹")
	}
	dest := filepath.Join(pkgs, mcpName)
	if _, err := os.Stat(dest); err == nil && !mcpInstalled(project) {
		return errors.New("Packages 里已经有一份你自己装的 MCP for Unity，没有覆盖")
	}
	tmp, err := os.MkdirTemp(pkgs, "."+mcpName+"-")
	if err != nil {
		return err
	}
	err = fs.WalkDir(mcpFiles, mcpRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, mcpRoot), "/")
		if rel == "" {
			return nil
		}
		target := filepath.Join(tmp, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := mcpFiles.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err == nil {
		if _, statErr := os.Stat(dest); statErr == nil {
			err = os.RemoveAll(dest)
		}
	}
	if err == nil {
		err = os.Rename(tmp, dest)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		return errors.New("安装失败：" + err.Error())
	}
	return nil
}

// mcpOutdated：装的是旧版（白名单和桌面版带的不一样，比如还没有 AI 捏脸），页面提示更新
func mcpOutdated(project string) bool {
	if !mcpInstalled(project) {
		return false
	}
	want, err := mcpFiles.ReadFile(mcpRoot + "/" + mcpMarker)
	if err != nil {
		return false
	}
	have, err := os.ReadFile(filepath.Join(project, "Packages", mcpName, filepath.FromSlash(mcpMarker)))
	return err != nil || string(have) != string(want)
}

func removeMCP(project string) error {
	if !mcpInstalled(project) {
		return errors.New("这个工程没装 AI 工具")
	}
	dest := filepath.Join(project, "Packages", mcpName)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	_ = os.Remove(dest + ".meta")
	return nil
}

// ---------- 分级 ----------

type aiTool struct {
	Name, Label, Description string
	Actions                  []string          // 给 AI 看的 action 列表
	Auto                     map[string]bool   // 这些 action 自动执行，其余都要确认；nil 且 AllAuto 时全部自动
	AllAuto                  bool              // 没有 action 的工具
	Props                    map[string]string // 参数说明
	Local                    bool              // 桌面版自己执行
	Schema                   map[string]any    // 素材库的工具（librarymcp.go）：参数定义由素材库给
}

func set(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

var aiTools = []aiTool{
	{Name: "read_compile_errors", Label: "读编译错误", Local: true, AllAuto: true, Description: "读 Unity 日志里的编译错误。Unity 没开、连不上或在安全模式时也能用。"},
	{Name: "read_packages", Label: "查看包", Local: true, AllAuto: true, Description: "查看工程装了哪些 VPM 包和版本，以及 Unity 版本。问工程装了什么时用这个。"},
	{Name: "load_skill", Label: "读技能", Local: true, AllAuto: true, Description: "读一篇改模技能的全文（系统提示里列了有哪些）。任务对得上某篇技能时，先读再动手。", Props: map[string]string{"name": "技能名，如 outfit"}},
	{Name: "read_file", Label: "读脚本", Local: true, AllAuto: true, Description: "读工程里的脚本或着色器。", Props: map[string]string{"file": "工程相对路径，如 Assets/Scripts/A.cs"}},
	{Name: "edit_script", Label: "改脚本", Local: true, AllAuto: true, Description: "替换脚本或着色器里的一段文本，改之前自动备份。find 必须逐字存在且只出现一次。改完要调用 refresh_unity 让 Unity 重新编译。",
		Props: map[string]string{"file": "工程相对路径", "find": "要替换的原文", "replace": "替换后的文本", "why": "为什么这样改"}},
	{Name: "read_console", Label: "读 Console", Actions: []string{"get"}, Auto: set("get"), Description: "读 Unity Console。",
		Props: map[string]string{"types": `数组，可含 error、warning、log`, "count": "条数", "filterText": "过滤文字", "includeStacktrace": "是否带调用栈"}},
	{Name: "refresh_unity", Label: "刷新 Unity", AllAuto: true, Description: "刷新资源并重新编译。会触发脚本重载，之后用 read_console 或 read_compile_errors 看结果。", Props: map[string]string{"wait_for_ready": "是否等编译结束"}},
	{Name: "find_gameobjects", Label: "查找物体", AllAuto: true, Description: "在已打开的场景里查找物体。", Props: map[string]string{"searchTerm": "搜索内容", "searchMethod": "by_name、by_tag、by_layer、by_component、by_path 等", "includeInactive": "是否包含未启用的物体"}},
	{Name: "manage_scene", Label: "场景", Actions: []string{"get_hierarchy", "get_active", "get_loaded_scenes", "get_build_settings", "validate", "save", "load"}, Auto: set("get_hierarchy", "get_active", "get_loaded_scenes", "get_build_settings", "validate"),
		Description: "查看场景层级和状态。修改物体后不要保存场景，由用户决定。", Props: map[string]string{"path": "场景路径", "parent": "get_hierarchy 的父物体", "maxNodes": "最多返回的节点数"}},
	{Name: "manage_gameobject", Label: "物体", Actions: []string{"create", "modify", "duplicate", "move_relative", "look_at", "delete"}, Auto: set("create", "modify", "duplicate", "move_relative", "look_at"),
		Description: "创建、修改、复制、删除物体。", Props: map[string]string{"target": "物体名、路径或实例 ID", "searchMethod": "by_name、by_path、by_id", "name": "新名字", "parent": "父物体", "position": "[x,y,z]", "rotation": "[x,y,z]", "scale": "[x,y,z]", "setActive": "启用或停用", "tag": "标签", "layer": "层"}},
	{Name: "manage_components", Label: "组件", Actions: []string{"add", "set_property", "remove"}, Auto: set("add", "set_property"), Description: "添加、修改、移除组件。",
		Props: map[string]string{"target": "物体", "searchMethod": "by_name、by_path、by_id", "componentType": "组件类型名", "property": "属性名", "value": "属性值", "properties": "多个属性的对象"}},
	{Name: "manage_material", Label: "材质", Actions: []string{"get_material_info", "create", "set_material_shader_property", "set_material_color", "assign_material_to_renderer", "set_renderer_color"},
		Auto: set("get_material_info", "create", "set_material_shader_property", "set_material_color", "assign_material_to_renderer", "set_renderer_color"), Description: "查看和修改材质。",
		Props: map[string]string{"materialPath": "材质路径", "property": "属性名", "value": "属性值", "color": "[r,g,b,a]", "target": "物体", "searchMethod": "by_name、by_path", "slot": "材质槽"}},
	{Name: "manage_asset", Label: "资源", Actions: []string{"search", "get_info", "get_components", "create_folder", "import", "modify", "duplicate", "move", "rename", "delete"}, Auto: set("search", "get_info", "get_components", "create_folder"),
		Description: "查找和管理工程资源。", Props: map[string]string{"path": "资源路径", "searchPattern": "搜索内容", "destination": "目标路径", "properties": "属性对象"}},
	{Name: "manage_prefabs", Label: "Prefab", Actions: []string{"get_info", "get_hierarchy", "create_from_gameobject", "modify_contents", "open_prefab_stage", "save_prefab_stage", "close_prefab_stage"}, Auto: set("get_info", "get_hierarchy"),
		Description: "查看和修改 Prefab 资源。修改 Prefab 资源不能撤销。", Props: map[string]string{"prefabPath": "Prefab 路径", "target": "物体", "unlinkIfInstance": "是否解除实例"}},
	{Name: "run_tests", Label: "运行测试", AllAuto: true, Description: "运行 Unity 测试，返回任务号，用 get_test_job 查结果。", Props: map[string]string{"mode": "EditMode 或 PlayMode"}},
	{Name: "get_test_job", Label: "查测试结果", AllAuto: true, Description: "查询测试结果。", Props: map[string]string{"job_id": "任务号"}},
	{Name: "execute_menu_item", Label: "执行菜单", Description: "执行 Unity 菜单项。", Props: map[string]string{"menuPath": "菜单路径，如 GameObject/Align With View"}},
	{Name: "manage_packages", Label: "管理包", Actions: []string{"add_package", "remove_package", "status"}, Auto: set("status"), Description: "安装或卸载 Unity 包。查看已装的包用 read_packages。add_package 返回 job_id，用 status 带上 job_id 查一次结果。", Props: map[string]string{"package": "包名", "job_id": "任务号"}},
	{Name: "manage_build", Label: "打包构建", Description: "打包构建。", Props: map[string]string{"target": "目标平台"}},
	{Name: "vrc_avatar", Label: "模型报告", Actions: []string{"info", "check", "fix_pose"}, Auto: set("info", "check", "fix_pose"),
		Description: "只读。info：一次给出模型的完整情况——有没有 Avatar Descriptor、FX 等动画层、菜单和参数（占了多少位）、装了哪些改模插件（MA、VRCFury、AAO、lilToon……）、模型下面每个子物体（衣服、头发、身体）有哪些网格和 MA 组件、网格 / 材质 / 骨骼 / PhysBone 数量和电脑版性能等级、用到的着色器。check：检查丢失的脚本、粉材质、空材质槽、丢了的骨骼、参数超 256 位、菜单用了没定义的参数、动画路径指向不存在的物体、MA Merge Armature 没设目标、性能 Very Poor。fix_pose：模型停在某个动作的姿势里（不是 T-Pose / A-Pose）时，把身体骨骼恢复成导入时的姿势（只改旋转和 Hips 位置，Ctrl+Z 可撤销）；先带 dry_run: true 看差多少，只差几度的多半是手指本来的摆法，不用修。场景里有多个模型时用 target 指定。",
		Props:       map[string]string{"target": "模型名，场景里只有一个模型时可以不填", "dry_run": "fix_pose 用：true 时只看差多少、不改"}},
	{Name: "vrc_face", Label: "AI 捏脸", Actions: []string{"list", "set", "capture"}, Auto: set("list", "set", "capture"),
		Description: "捏脸：list 列出场景里模型脸部网格的形态键和当前数值（口型、vrc.* 不列），每个键带 hint：程序按网格算出的「部位 · 哪侧 · 怎么动 · 幅度」（如「眼 · 两侧 · 变大 · 中」「身体（不是脸）」），按 hint 挑键，不要只看名字猜；set 设置形态键，weights 写 {形态键名: 0～100}，可以用 Ctrl+Z 撤销；capture 从正面拍一张脸部截图，有参考图时程序会把参考图和截图拼成一张带刻度线的对比图，作为下一条用户消息发来。场景里有多个模型时用 target 指定。",
		Props:       map[string]string{"target": "模型名，场景里只有一个模型时可以不填", "weights": "set 用：对象，{形态键名: 0～100}", "angle": "capture 用：front（默认）、three_quarter 或 side", "ref_box": "capture 用，第一次拍时给：参考图里角色脸的位置 [x, y, w, h]（占整张图的比例 0～1，从左上角算，框住额头到下巴、左右耳之间），对比图就只取这块；之后不用再给"}},
}

func findTool(name string) *aiTool {
	for i := range aiTools {
		if aiTools[i].Name == name {
			return &aiTools[i]
		}
	}
	return nil
}

// classifyTool：auto 自动执行；confirm 要问用户；deny 不开放。拿不准的动作一律 confirm。
func classifyTool(name string, args map[string]any) string {
	tool := findTool(name)
	if tool == nil {
		return "deny"
	}
	if tool.AllAuto {
		return "auto"
	}
	action, _ := args["action"].(string)
	if !tool.Auto[strings.ToLower(action)] {
		return "confirm"
	}
	// modify 能顺带移除组件
	if _, removing := args["componentsToRemove"]; removing {
		return "confirm"
	}
	return "auto"
}

// toolTitle：给人看的步骤名和类别（read 读取 / write 修改 / danger 有风险）。
func toolTitle(name string, args map[string]any) (string, string) {
	str := func(key string) string {
		if v, ok := args[key]; ok {
			return fmt.Sprint(v)
		}
		return ""
	}
	base := func(key string) string { return path.Base(strings.ReplaceAll(str(key), `\\`, "/")) }
	join := func(text, value string) string {
		if value == "" {
			return text
		}
		return text + " " + value
	}
	action := strings.ToLower(str("action"))
	titles := map[string]map[string][2]string{
		"manage_scene":      {"get_hierarchy": {"read", "查看场景层级"}, "get_active": {"read", "查看当前场景"}, "get_loaded_scenes": {"read", "查看已打开的场景"}, "get_build_settings": {"read", "查看构建设置"}, "validate": {"read", "检查场景"}, "save": {"danger", "保存场景"}, "load": {"danger", join("打开场景", str("path"))}},
		"manage_gameobject": {"create": {"write", join("创建物体", str("name"))}, "modify": {"write", join("修改物体", str("target"))}, "duplicate": {"write", join("复制物体", str("target"))}, "move_relative": {"write", join("移动物体", str("target"))}, "look_at": {"write", join("调整朝向", str("target"))}, "delete": {"danger", join("删除物体", str("target"))}},
		"manage_components": {"add": {"write", join("添加组件", str("componentType"))}, "set_property": {"write", join("修改组件", str("componentType"))}, "remove": {"danger", join("移除组件", str("componentType"))}},
		"manage_material":   {"get_material_info": {"read", join("查看材质", base("materialPath"))}, "create": {"write", join("创建材质", base("materialPath"))}, "set_material_shader_property": {"write", join("修改材质", base("materialPath"))}, "set_material_color": {"write", join("修改材质颜色", base("materialPath"))}, "assign_material_to_renderer": {"write", join("更换材质", base("materialPath"))}, "set_renderer_color": {"write", join("修改颜色", str("target"))}},
		"manage_asset":      {"search": {"read", join("搜索资源", str("searchPattern"))}, "get_info": {"read", join("查看资源", base("path"))}, "get_components": {"read", join("查看资源组件", base("path"))}, "create_folder": {"write", join("新建文件夹", base("path"))}, "import": {"danger", join("重新导入", base("path"))}, "modify": {"danger", join("修改资源", base("path"))}, "duplicate": {"danger", join("复制资源", base("path"))}, "move": {"danger", join("移动资源", base("path"))}, "rename": {"danger", join("重命名资源", base("path"))}, "delete": {"danger", join("删除资源", base("path"))}},
		"manage_prefabs":    {"get_info": {"read", join("查看 Prefab", base("prefabPath"))}, "get_hierarchy": {"read", join("查看 Prefab 层级", base("prefabPath"))}},
		"vrc_avatar":        {"info": {"read", "查看模型整体情况"}, "check": {"read", "检查模型有没有问题"}, "fix_pose": {"write", "修复 T-Pose"}},
		"vrc_face":          {"list": {"read", "读取捏脸用的形态键"}, "set": {"write", "调整脸部形态键"}, "capture": {"read", "拍脸部截图"}},
		"manage_packages":   {"status": {"read", "查询包操作结果"}, "add_package": {"danger", join("安装包", str("package"))}, "remove_package": {"danger", join("卸载包", str("package"))}},
	}
	if t, ok := titles[name][action]; ok {
		return t[1], t[0]
	}
	switch name {
	case "read_compile_errors":
		return "读取编译错误", "read"
	case "read_packages":
		return "查看工程装了哪些包", "read"
	case "load_skill":
		return join("读技能", str("name")), "read"
	case "read_file":
		return join("读取脚本", base("file")), "read"
	case "edit_script":
		return join("修改脚本", base("file")), "write"
	case "read_console":
		return "读取 Console", "read"
	case "refresh_unity":
		return "让 Unity 重新编译", "read"
	case "find_gameobjects":
		return join("查找物体", str("searchTerm")), "read"
	case "run_tests":
		return "运行测试", "read"
	case "get_test_job":
		return "查询测试结果", "read"
	case "execute_menu_item":
		return join("执行菜单", str("menuPath")), "danger"
	case "manage_build":
		return "打包构建", "danger"
	case "manage_prefabs":
		return join("修改 Prefab", base("prefabPath")), "danger"
	}
	if tool := findTool(name); tool != nil {
		return strings.TrimSpace(tool.Label + " " + action), "danger"
	}
	return name, "danger"
}

// readPackages：工程装了哪些包。读 VPM 清单就够，不用走 MCP 那边要轮询的异步查询。
func readPackages(project string) (string, error) {
	data, err := os.ReadFile(filepath.Join(project, "Packages", "vpm-manifest.json"))
	if err != nil {
		return "", errors.New("这个工程没有 VPM 清单")
	}
	var manifest struct {
		Locked map[string]struct {
			Version string `json:"version"`
		} `json:"locked"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return "", errors.New("VPM 清单读不懂")
	}
	packages := map[string]string{}
	for name, p := range manifest.Locked {
		packages[name] = p.Version
	}
	out, _ := json.Marshal(map[string]any{"packages": packages, "unity": func() string { v, _ := projectUnityVersion(project); return v }()})
	return string(out), nil
}

func toolSchema(t aiTool) map[string]any {
	if t.Schema != nil {
		return t.Schema
	}
	props := map[string]any{}
	for name, desc := range t.Props {
		props[name] = map[string]string{"description": desc}
	}
	required := []string{}
	if len(t.Actions) > 0 {
		props["action"] = map[string]any{"type": "string", "enum": t.Actions}
		required = append(required, "action")
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

// ---------- 连接 Unity ----------

// mcpPort：MCP 把端口写在用户目录的 .unity-mcp 里，按工程路径找。
func mcpPort(project string) (int, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0, false
	}
	files, _ := filepath.Glob(filepath.Join(home, ".unity-mcp", "unity-mcp-status-*.json"))
	want := strings.ToLower(filepath.ToSlash(filepath.Join(project, "Assets")))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var s struct {
			Port    int    `json:"unity_port"`
			Project string `json:"project_path"`
		}
		if json.Unmarshal(data, &s) == nil && strings.ToLower(filepath.ToSlash(s.Project)) == want && s.Port > 0 {
			return s.Port, true
		}
	}
	return 0, false
}

const mcpHandshake = "WELCOME UNITY-MCP 1 FRAMING=1"

func writeFrame(w io.Writer, payload []byte) error {
	var header [8]byte
	binary.BigEndian.PutUint64(header[:], uint64(len(payload)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint64(header[:])
	if size == 0 || size > 64<<20 {
		return nil, errors.New("Unity 返回的数据长度不对")
	}
	payload := make([]byte, size)
	_, err := io.ReadFull(r, payload)
	return payload, err
}

// callUnityPort：一次调用一条连接。脚本重载时桥会断开，由调用方决定要不要重试。
func callUnityPort(port int, name string, args map[string]any, timeout time.Duration) (string, error) {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 3*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	line := make([]byte, 0, 64)
	for {
		var b [1]byte
		if _, err := conn.Read(b[:]); err != nil {
			return "", err
		}
		if b[0] == '\n' {
			break
		}
		if line = append(line, b[0]); len(line) > 256 {
			return "", errors.New("Unity 端不是 AI 工具")
		}
	}
	if !strings.HasPrefix(string(line), mcpHandshake) {
		return "", errors.New("Unity 端不是 AI 工具")
	}
	payload, _ := json.Marshal(map[string]any{"type": name, "params": args})
	if err := writeFrame(conn, payload); err != nil {
		return "", err
	}
	reply, err := readFrame(conn)
	return string(reply), err
}

// callUnity：连不上时等一会儿（编译、脚本重载期间桥是关的）。
func callUnity(project, name string, args map[string]any) (string, error) {
	var lastErr error = errors.New("Unity 没有连上：请打开工程，并确认已安装 AI 工具")
	for i := 0; i < 16; i++ {
		if i > 0 {
			time.Sleep(3 * time.Second)
		}
		port, ok := mcpPort(project)
		if !ok {
			continue
		}
		out, err := callUnityPort(port, name, args, 3*time.Minute)
		if err == nil {
			return out, nil
		}
		lastErr = err
		var netErr *net.OpError
		if !errors.As(err, &netErr) || netErr.Op != "dial" {
			break // 连上后才断：可能已经执行了，不能重试
		}
	}
	return "", lastErr
}
