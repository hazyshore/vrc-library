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
	{Name: "manage_packages", Label: "管理包", Actions: []string{"list_packages", "status", "add_package", "remove_package"}, Auto: set("list_packages", "status"), Description: "查看和安装 Unity 包。list_packages 返回任务号，用 status 查结果。", Props: map[string]string{"package": "包名", "job_id": "任务号"}},
	{Name: "manage_build", Label: "打包构建", Description: "打包构建。", Props: map[string]string{"target": "目标平台"}},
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

func toolSummary(name string, args map[string]any) string {
	tool := findTool(name)
	if tool == nil {
		return name
	}
	parts := []string{tool.Label}
	for _, key := range []string{"action", "target", "file", "path", "name", "componentType", "menuPath", "package", "searchTerm"} {
		if v, ok := args[key]; ok {
			parts = append(parts, fmt.Sprint(v))
		}
	}
	return strings.Join(parts, " · ")
}

func toolSchema(t aiTool) map[string]any {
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
