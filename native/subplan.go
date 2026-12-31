package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// 模型子分类：统一「单模型适配」下每个模型里的类型文件夹名。
// 每个标准名（如「衣服 Clothes」）列出常见的别的写法（衣服、clothes、Tops…），
// 按方案把各模型下写法不同的子文件夹改名或合并成标准名；同名子文件夹会继续往里合并，只有同名文件算冲突。
// 认不出的子文件夹（往往是直接放在模型下的商品文件夹）只列出来，不动。

type subRow struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Rule    string   `json:"rule,omitempty"`
}

type subPlan struct {
	Rows []subRow `json:"rows"`
}

func defaultSubRows() []subRow {
	r := func(name, rule string, aliases ...string) subRow {
		return subRow{Name: name, Rule: rule, Aliases: aliases}
	}
	return []subRow{
		r("本体 Base", "模型本体、素体", "本体", "base", "本体 base", "avatar", "avatars", "模型", "模型 avatar", "model", "素体"),
		r("衣服 Clothes", "衣服、袜子、手套", "衣服", "clothes", "clothing", "cloth", "outfit", "outfits", "tops", "服装", "衣装", "leg wear", "袜子", "手套"),
		r("发型 Hair", "发型、假发", "发型", "hair", "hairs", "头发", "发型 hair", "髪型", "hairstyle", "wig"),
		r("饰品 Accessories", "饰品、配饰、小道具", "饰品", "accessory", "accessories", "配饰", "道具", "props"),
		r("贴图 Texture", "皮肤、妆容、眼睛、材质", "贴图", "texture", "textures", "tex", "贴图 tex", "材质", "material", "materials", "makeup", "妆容", "皮肤", "skin", "shader settings", "shader", "着色器", "poiyomi", "liltoon"),
		r("表情 Expression", "表情、动态表情", "表情", "expression", "expressions", "emote", "emotes", "动态表情", "dynamic expression", "动态表情 dynamic expression"),
		r("动画 Animation", "动画、动作", "动画", "animation", "animations", "anim", "动作"),
		r("姿势 Pose", "姿势", "姿势", "pose", "poses", "动作 pose", "姿势 pose"),
		r("面捕 FT", "面部追踪", "面捕", "ft", "face tracking", "facetracking", "facial tracking", "面部追踪"),
		r("插件 Plugins", "插件、工具、Gimmick", "插件", "plugin", "plugins", "tools", "tool", "工具", "gimmick"),
		r("特效 Effect", "粒子、特效", "特效", "effect", "effects", "粒子"),
		r("Q版 Chibi", "Q 版小号本体（おちび）和它专用的东西", "chibi", "おちび", "ちび", "q版", "小号"),
		r("H", "R18 相关", "h", "r18", "r-18", "nsfw", "18+"),
		r("其他 Other", "其余杂项", "其他", "其余杂项", "杂项", "misc", "other", "others"),
	}
}

// subKey：比较用的写法（折叠大小写与全半角，空白合成一个）。
func subKey(name string) string { return strings.Join(strings.Fields(foldText(name)), " ") }

func localizedSubRows(lang string) []subRow {
	rows := defaultSubRows()
	for i := range rows {
		row := &rows[i]
		key := row.Name
		row.Name = categoryName(key, lang)
		if names, ok := categoryNames[key]; ok {
			seen := map[string]bool{subKey(row.Name): true}
			for _, a := range row.Aliases {
				seen[subKey(a)] = true
			}
			for _, alias := range []string{key, names[0], names[1]} {
				if !seen[subKey(alias)] {
					row.Aliases = append(row.Aliases, alias)
					seen[subKey(alias)] = true
				}
			}
		}
	}
	return rows
}

func (lib *library) currentSubPlan() subPlan {
	if lib.settings.SubPlan != nil {
		return *lib.settings.SubPlan
	}
	return subPlan{Rows: localizedSubRows(identifyCategory(lib.singleDir).lang)}
}

type subAction struct {
	From      string   `json:"from"` // 子文件夹名
	To        string   `json:"to"`
	Mode      string   `json:"mode"` // rename | merge
	Files     int      `json:"files"`
	Conflicts []string `json:"conflicts,omitempty"`
}

type subResult struct {
	Model   string      `json:"model"`
	Actions []subAction `json:"actions"`
	Unknown []string    `json:"unknown,omitempty"` // 认不出的子文件夹
	Empty   []string    `json:"empty,omitempty"`   // 已经移空、可以删除的旧子文件夹
	Error   string      `json:"error,omitempty"`
	BatchID string      `json:"batchId,omitempty"`
	Moved   int         `json:"moved,omitempty"`
}

// applySubPlan：对一个模型文件夹计算（dryRun）或执行统一。调用方持有 fileOpsMu。
func (lib *library) applySubPlan(rootIdx int, rootDir, modelRel string, plan subPlan, dryRun bool) subResult {
	res := subResult{Model: path.Base(modelRel), Actions: []subAction{}}
	match := map[string]string{}
	for _, row := range plan.Rows {
		match[subKey(row.Name)] = row.Name
		for _, a := range row.Aliases {
			if k := subKey(a); k != "" {
				if _, taken := match[k]; !taken {
					match[k] = row.Name
				}
			}
		}
	}
	entries, err := os.ReadDir(displayPath(rootDir, modelRel))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !skipName(e.Name()) {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	present := map[string]bool{}
	for _, d := range dirs {
		present[d] = true
	}
	// 目标的实际位置：已存在就是自己；dry-run 时被前一个改名「占用」的，用那个旧文件夹代替计算
	base := map[string]string{}
	var records []moveItemRecord
	var partial error
	for _, d := range dirs {
		target, ok := match[subKey(d)]
		if !ok {
			res.Unknown = append(res.Unknown, d)
			continue
		}
		if d == target || partial != nil {
			continue
		}
		from, to := path.Join(modelRel, d), path.Join(modelRel, target)
		act := subAction{From: d, To: target, Mode: "merge"}
		var ops []mergeOp
		switch {
		case present[target]:
			ops, act.Conflicts, err = planDirMerge(rootDir, from, to)
		case base[target] != "":
			b := path.Join(modelRel, base[target])
			ops, act.Conflicts, err = planDirMerge(rootDir, from, b)
			ops = retarget(ops, b, to)
		default:
			act.Mode = "rename"
			ops = []mergeOp{{from, to}}
			if dryRun {
				base[target] = d
			} else {
				present[target] = true
			}
		}
		if err != nil {
			res.Error = err.Error()
			return res
		}
		if len(ops) == 0 && len(act.Conflicts) == 0 {
			res.Empty = append(res.Empty, d) // 已经移空的旧子文件夹：没什么要做的
			continue
		}
		act.Files = len(ops)
		res.Actions = append(res.Actions, act)
		if dryRun || len(act.Conflicts) > 0 {
			continue
		}
		done, err := execDirMerge(rootDir, ops)
		if len(done) > 0 {
			title := "「" + d + "」并入「" + target + "」"
			if act.Mode == "rename" {
				title = "「" + d + "」改名为「" + target + "」"
			}
			records = append(records, moveItemRecord{Title: res.Model + "：" + title, Entries: done})
			res.Moved += len(done)
		}
		partial = err
	}
	if len(records) > 0 {
		for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
			records[i], records[j] = records[j], records[i]
		}
		batch := &moveBatch{ID: newBatchID(), Time: time.Now(), Root: rootIdx, Target: modelRel, Items: records}
		if partial != nil {
			batch.Partial = partial.Error()
		}
		if err := lib.saveMoves(append(lib.loadMoves(), batch)); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
		res.BatchID = batch.ID
	}
	if partial != nil {
		res.Error = "中途停止：" + describeRenameError(partial, res.Model).Error()
	}
	return res
}

// handleSubPlan：GET 读取；POST 保存；POST ?apply=1 预览或执行（{models:[模型名，空为全部], dryRun}）。
func (lib *library) handleSubPlan(w http.ResponseWriter, r *http.Request) {
	lib.mu.RLock()
	plan := lib.currentSubPlan()
	saved := lib.settings.SubPlan != nil
	singleRoot, singleDir := lib.singleRoot, lib.singleDir
	var rootDir string
	if singleRoot >= 0 && singleRoot < len(lib.rootPaths()) {
		rootDir = lib.rootPaths()[singleRoot]
	}
	lib.mu.RUnlock()
	switch {
	case r.Method == http.MethodGet:
		// 新建分类的预设跟随当前界面，已有的自定义方案不翻译。
		if lang := r.URL.Query().Get("language"); !saved && lang != "" {
			plan.Rows = localizedSubRows(lang)
		}
		writeJSON(w, 200, map[string]any{"plan": plan, "saved": saved, "defaults": localizedSubRows(identifyCategory(singleDir).lang), "single": singleDir, "singleRoot": singleRoot})
	case r.Method == http.MethodPost && r.URL.Query().Get("apply") == "":
		var body subPlan
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "方案格式错误"})
			return
		}
		lib.mu.Lock()
		if len(body.Rows) == 0 {
			lib.settings.SubPlan = nil
		} else {
			lib.settings.SubPlan = &body
		}
		setResourceTypes(lib.currentSubPlan())
		lib.mu.Unlock()
		if err := lib.saveSettings(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	case r.Method == http.MethodPost:
		var body struct {
			Models []string `json:"models"`
			DryRun bool     `json:"dryRun"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if singleDir == "" || rootDir == "" {
			writeJSON(w, 400, map[string]string{"error": "没有找到「单模型适配」文件夹"})
			return
		}
		fileOpsMu.Lock()
		lib.mu.RLock()
		scanning := lib.scanning
		lib.mu.RUnlock()
		if scanning && !body.DryRun {
			fileOpsMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "正在扫描资源库，扫描完成后再统一"})
			return
		}
		want := map[string]bool{}
		for _, m := range body.Models {
			want[m] = true
		}
		entries, err := os.ReadDir(displayPath(rootDir, singleDir))
		if err != nil {
			fileOpsMu.Unlock()
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		results := []subResult{}
		changed := false
		for _, e := range entries {
			if !e.IsDir() || skipName(e.Name()) || (len(want) > 0 && !want[e.Name()]) {
				continue
			}
			res := lib.applySubPlan(singleRoot, rootDir, path.Join(singleDir, e.Name()), plan, body.DryRun)
			if res.Moved > 0 {
				changed = true
			}
			if len(res.Actions) > 0 || len(res.Unknown) > 0 || len(res.Empty) > 0 || res.Error != "" {
				results = append(results, res)
			}
		}
		fileOpsMu.Unlock()
		if changed {
			var ids []string
			moved := 0
			for _, res := range results {
				ids = append(ids, res.BatchID)
				moved += res.Moved
			}
			lib.tagMoves(r, ids...)
			lib.note(r, "organize", fmt.Sprintf("统一单模型适配的子文件夹：移动 %d 项", moved))
			go lib.rescan()
		}
		writeJSON(w, 200, map[string]any{"results": results})
	default:
		writeJSON(w, 405, map[string]string{"error": "不支持"})
	}
}
