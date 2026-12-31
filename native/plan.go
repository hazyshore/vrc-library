package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// 分类方案：设置 → 分类方案。一张可编辑的表：顺序（从上往下，第一个符合就放）、分类名、一眼判断、
// 建议用的关键词、由哪些旧分类合并。每个文件夹各一份（settings.Plans）；没存过的文件夹按名字给内置方案：
// 名字里有 FullSet 的用衣服方案，有「发型」/ Hair 的用发型方案。可以按方案一键合并分类：
//   - 目标文件夹不存在时，把素材最多的那个旧分类直接改名成目标（不留空文件夹）；
//   - 其余旧分类里的文件、文件夹逐个移进目标；目标里已有同名的，这一行整行不动；
//   - 只用 os.Rename，不删除任何东西；移空的旧文件夹保留，可以自己在文件管理里删；
//   - 每一行记成一批移动记录，可以在「移动记录」里撤销。

type planRow struct {
	Tier     string   `json:"tier"`
	Name     string   `json:"name"`
	Rule     string   `json:"rule,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	Sources  []string `json:"sources,omitempty"`
}

type categoryPlan struct {
	Parent string    `json:"parent"` // 树路径，如 0/多模型适配衣服 FullSet
	Rows   []planRow `json:"rows"`
}

// defaultPlanRows：根据资源库实际情况整理的默认方案（多模型适配衣服）。
func defaultPlanRows() []planRow {
	r := func(tier, name, rule, kw string, sources ...string) planRow {
		var keywords []string
		for _, k := range strings.Split(kw, " ") {
			if k != "" {
				keywords = append(keywords, k)
			}
		}
		return planRow{Tier: tier, Name: name, Rule: rule, Keywords: keywords, Sources: sources}
	}
	const job, fan, style, body, daily = "1 职业 / 角色", "2 奇幻 / 节日", "3 鲜明风格", "4 贴身 / 场景", "5 日常"
	return []planRow{
		r(job, "女仆、围裙", "女仆装、围裙、厨房", "メイド maid エプロン apron", "女仆服", "围裙、厨房", "✧❤レディーズメイド❤✧"),
		r(job, "兔女郎、魅魔", "兔耳加紧身衣、魅魔", "バニー bunny サキュバス succubus", "兔女郎、魅魔"),
		r(job, "学院制服、JK风、水手服", "水手服、西装校服、JK", "制服 セーラー ブレザー 学生 スクール sailor school", "学院制服、JK风、水手服"),
		r(job, "上班OL制服", "衬衫、西装裙、职场", "オフィス スーツ 秘書 office suit", "上班OL制服"),
		r(job, "护士、警察", "有明确职业的制服", "ナース nurse ポリス police 警察", "护士", "警察制服"),
		r(job, "修女、巫女", "宗教服饰", "シスター 修道 巫女 nun miko", "修女、教会服饰", "巫女"),
		r(job, "偶像、舞台、乐队", "打歌服、舞台装、乐队", "アイドル ステージ ライブ バンド idol", "偶像、打歌服", "乐队"),
		r(job, "角色扮演、小丑、僵尸", "Cosplay、小丑、僵尸", "コスプレ cosplay ピエロ キョンシー ゾンビ", "角色扮演", "小丑", "僵尸"),
		r(job, "兽娘、龙娘、玩偶", "动物耳尾、龙娘、玩偶装、着ぐるみ", "ケモ 着ぐるみ きぐるみ ドラゴン kigurumi", "兽娘类", "龙娘", "玩偶套装"),
		r(fan, "天使、魔女、魔法少女", "天使翅膀、魔女、魔法少女", "天使 エンジェル 魔女 魔法少女 angel witch", "天使", "魔女", "魔法少女"),
		r(fan, "吸血鬼、恶魔、恶堕", "吸血鬼礼服、恶魔、堕天", "悪魔 デビル ヴァンパイア 吸血鬼 堕天 悪堕ち devil vampire", "吸血鬼礼服、恶魔", "恶堕"),
		r(fan, "圣诞、万圣节、情人节", "节日服装", "クリスマス サンタ ハロウィン バレンタイン christmas halloween", "圣诞服装", "万圣节、圣诞节、很厚的", "情人节"),
		r(style, "哥特、lolita", "黑色、荷叶边、王子系", "ゴシック ロリータ ゴス 王子 gothic lolita", "哥特、lolita"),
		r(style, "地雷系", "粉黑、甜美带病娇、量产型", "地雷 量産", "地雷系"),
		r(style, "朋克、赛博、战术、机甲", "铆钉、护目镜、机能风、机甲、外骨骼", "パンク サイバー テック タクティカル ミリタリー メカ punk cyber tactical", "战术、朋克、赛博", "机甲、机娘", "外骨骼"),
		r(style, "和服、浴衣", "和服、浴衣", "着物 浴衣 和服 和装 kimono yukata", "和服、浴衣"),
		r(style, "旗袍、古装", "旗袍、汉服、古装", "チャイナ 旗袍 漢服 中華 china", "旗袍类", "古装"),
		r(style, "异域风情", "民族、舞娘", "エスニック アラビアン 踊り子 ethnic", "异域风情"),
		r(style, "辣妹", "晒肤、亮片、夸张", "ギャル gyaru", "辣妹"),
		r(body, "泳装、比基尼、潜水", "比基尼、泳衣、潜水服、人鱼", "水着 ビキニ スク水 bikini swim", "泳装、比基尼", "潜水装备", "海洋、人鱼"),
		r(body, "内衣露出", "衣服本身露出内衣的款式", "見せブラ 下着見え", "内衣露出"),
		r(body, "内衣、丝袜、袜子", "胸罩、内裤、胖次、丝袜、袜子", "ランジェリー 下着 タイツ ストッキング ソックス 靴下 lingerie", "内衣、内裤、胖次、丝袜", "袜子"),
		r(body, "情趣、透视、极少布料", "半透明、极少布料、丝带、可脱", "シースルー 透け マイクロ セクシー sexy", "半透明、情趣", "丝带、极少布料", "可脱"),
		r(body, "紧身衣、胶衣、连体衣", "连体紧身、乳胶", "ボディスーツ ラバー latex bodysuit", "胶衣", "连体衣？"),
		r(body, "睡衣、居家 Home", "睡衣、家居服、浴室毛巾", "パジャマ ルームウェア 部屋着 ネグリジェ pajama", "居家 Home", "室内常服", "睡衣", "浴室、毛巾"),
		r(body, "竞速制服、运动、体操服", "运动服、体操服、赛车服", "ジャージ スポーツ 体操服 レースクイーン sports", "竞速制服、运动、体操服"),
		r(body, "礼服、长裙、婚纱", "长礼服、长裙、婚纱、纯白", "ドレス ウェディング 花嫁 gown wedding", "礼服、礼裙、长裙", "花嫁、纯白"),
		r(daily, "街头、户外 Street", "卫衣、帽衫、工装、宽松、城市户外", "パーカー ストリート カーゴ スタジャン デニム ジーンズ ヤンキー 不良 hoodie street denim jeans", "街头 Street", "户外、城市"),
		r(daily, "甜美少女、可爱", "粉色、蝴蝶结、蓬松荷叶边（但不是 lolita）", "ガーリー キュート リボン girly", "可爱风格"),
		r(daily, "常服、衬衫、短裙 Casual", "衬衫配裙子、短裙、裤子、日常", "カジュアル 私服 シャツ スカート casual", "常服 Casual", "一半普通、常服", "衬衫", "超短裙", "裤子"),
		r(daily, "连衣裙", "日常连衣裙", "ワンピース onepiece", "连衣裙"),
		r(daily, "冬装、毛衣、外套", "毛衣、外套、羽绒服、雨衣", "ニット セーター コート ジャケット ダウン knit coat", "毛衣、外套", "羽绒服", "雨衣"),
		r(daily, "夏装、夏日", "夏天的日常服（不是泳装）", "サマー 夏 summer", "夏日风格"),
	}
}

// defaultHairPlanRows：发型的内置方案（按真实素材库里 697 个发型素材的标题和标签整理，2026-11-03）。
// 从上往下：先看扎没扎起来，再看长度。「合并自」写的是当时库里已有的子分类。
func defaultHairPlanRows() []planRow {
	r := func(tier, name, rule, kw string, sources ...string) planRow {
		return planRow{Tier: tier, Name: name, Rule: rule, Keywords: strings.Fields(kw), Sources: sources}
	}
	const tied, length, other = "1 扎起来的", "2 按长度和样子", "3 其他"
	return []planRow{
		r(tied, "双马尾 Twintail", "两边各扎一束，低双马尾、胸前双马尾也放这里", "ツインテール ツインテ ローツイン twintail", "双马尾", "胸前 双马尾"),
		r(tied, "单马尾 Ponytail", "扎成一束，高马尾、低马尾、侧马尾", "ポニーテール ポニテ サイドテール ponytail", "单马尾", "侧马尾辫"),
		r(tied, "辫子 Braid", "麻花辫、编发、双辫", "三つ編み みつあみ 編み込み おさげ braid"),
		r(tied, "丸子头、盘发 Bun & Updo", "丸子头、半扎、盘起来的", "お団子 団子 シニヨン ハーフアップ bun", "团子头 长发"),
		r(length, "短发 Short", "到肩以内的短发、波波头", "ショート ボブ short bob", "短发"),
		r(length, "长发 Long", "披着的直长发、中长发", "ロングヘア ストレート セミロング long straight", "散发"),
		r(length, "卷发、蓬松 Wavy", "大波浪、卷发、蓬松感", "ウェーブ カール パーマ ふわふわ wavy curl"),
		r(length, "狼尾、层次 Wolf & Layered", "狼尾、层次剪、偏酷的", "ウルフ レイヤー wolf layer"),
		r(other, "男生、中性 Boy", "男生和中性发型", "メンズ 男性 boy men"),
		r(other, "刘海、配件 Parts", "单独卖的刘海、呆毛、接发", "前髪 アホ毛 エクステ bangs"),
	}
}

// defaultShaderPlanRows：着色器的内置方案（按真实素材库里 105 个着色器素材整理，2026-11-05）。
// 库里多半是 lilToon / Poiyomi 的各个版本和皮肤材质预设；不是着色器的特效、工具单独一行，最好挪到模型插件。
func defaultShaderPlanRows() []planRow {
	r := func(tier, name, rule, kw string, sources ...string) planRow {
		return planRow{Tier: tier, Name: name, Rule: rule, Keywords: strings.Fields(kw), Sources: sources}
	}
	const core, light, preset, other = "1 着色器本体", "2 光影扩展", "3 材质预设", "4 其他"
	return []planRow{
		r(core, "lilToon", "lilToon 本体的各个版本（不是预设材质）", "liltoon"),
		r(core, "Poiyomi", "Poiyomi Toon / Pro 本体的各个版本", "poiyomi poi poiyomitoon"),
		r(core, "其他着色器 Other Shaders", "UTS2、UnlitWF、Sunao、arktoon、ACLS、MToon 和单独的特殊着色器（水晶、玻璃、液体、发光、溶解）", "uts2 unlitwf sunaoshader arktoon acls mtoon reflexshader crystal matteshader vectorflow raindrop motchiri cyber cosmic"),
		r(light, "光影、阴影 Lighting", "PCSS、SSAO、SSRT、逆光、补光、亮度限制等光影效果和设置工具", "pcss ssao ssrt 影 逆光 ライティング lightlimitchanger realight monolit lilshadow 白目"),
		r(preset, "皮肤材质 Skin", "皮肤质感预设：白肌、褐色肌、光泽、肉感、写实（lilToon / Poiyomi 预设）", "肌 skin スキン 褐色 白肌 美肌 テカ ぬるてか むっちり やわ肌 陶器肌"),
		r(preset, "其他材质 Material", "宝石、夜空、熔岩 matcap、描边、轮廓光等非皮肤的材质和预设", "宝石 クリスタル 夜空 matcap マットキャップ outline アウトライン rim リム ガラス aorin 液体"),
		r(other, "特效、工具 Effects & Tools", "溶解编辑器、故障特效、音频联动描边、全息投影等，不是着色器本身（最好挪到模型插件）", "dissolve glitch audiolink hologram osc questtools ギミック"),
	}
}

// defaultPluginPlanRows：模型插件的内置方案（按真实素材库里 215 个模型插件整理，2026-11-05）。
// 先分「在 Unity 里改模用的工具」和「VRChat 里用的功能（Gimmick）」，成人向单独一组。「合并自」写的是当时库里已有的子分类。
func defaultPluginPlanRows() []planRow {
	r := func(tier, name, rule, kw string, sources ...string) planRow {
		return planRow{Tier: tier, Name: name, Rule: rule, Keywords: strings.Fields(kw), Sources: sources}
	}
	const tools, gimmick, adult = "1 改模工具（在 Unity 里用）", "2 VRChat 里的功能（Gimmick）", "3 成人向"
	return []planRow{
		r(tools, "改模必备 Essentials", "Avatar Optimizer、MA、性能检查、换头、VRM / PMX 转换、Hierarchy 增强等常用工具", "optimizer avataroptimizer modularavatar ndmf univrm vrmtopmx qhierarchy kimera 首すげ替え 換頭 performance", "改模必备"),
		r(tools, "SDK", "VRChat SDK 和其他基础包的各个版本", "vrcsdk sdk", "SDK"),
		r(tools, "网格、体型编辑 Mesh & Body", "改体型、缩放、形态键、网格变形、衣服破洞、もちふぃった～ 数据", "bodymorph スケール scale 体型 シェイプキー blendshape meshdeformer もちふぃった mochifitter やぶれ", "网格编辑"),
		r(tools, "贴图、眼睛工具 Texture Tools", "眼睛贴图转换、贴纸、调色等贴图相关工具", "アイテクスチャ eyetexture texsticker texcoloradjuster 色合わせ eyeexchanger"),
		r(tools, "表情、面捕 Face", "面捕设置、表情改造、眨眼 / 口型修正", "facetracking フェイストラッキング 表情 morphcanvas blink mouth 顔トラ", "简单面捕与表情"),
		r(tools, "拍照、相机、灯光 Camera & Light", "VRCLens、VirtualLens、自拍杆、补光、Unity 里拍照摆姿势的工具", "カメラ camera virtuallens vrclens 撮影 写真 自撮り ライト avapo ポーズ nightmode ambient", "拍照相机 灯光类", "【GIFT】_ AvaPo！（Unityでポーズ作成&撮影ツール）v3.1.3"),
		r(gimmick, "动骨、物理 PhysBone", "PhysBone 抓取、胸部 / 脚趾物理、布娃娃、挤压", "physbone ましゅまろ breast 胸揺れ toe ragdoll grab 物理 bindsystem collider コライダー", "动骨功能及优化类"),
		r(gimmick, "互动、摸头、亲亲 Interaction", "摸头、亲吻、击掌、蹭蹭、吸血等和别人互动的", "なでなで kiss キス ハイタッチ すりすり 吸血 nade", "RealKissSystem"),
		r(gimmick, "声音、音效 Sound", "音效、心跳、音乐播放器、变声", "sound サウンド 心音 音楽 ボイス 音響", "声音 音效类类"),
		r(gimmick, "姿势、移动、睡眠 Locomotion", "GoGoLoco、换姿势、飞行、睡眠、AFK", "gogoloco locomotion 姿勢 睡眠 sleeping 寝返り flying afk hangsystem"),
		r(gimmick, "道具、宠物、小玩意 Props", "笔、宠物、烟、武器、HUD、天气、小游戏等拿在手里或跟着走的", "ペン pen ペット pet タバコ glock smg prop hud weather ゲーム game minecraft fishing udon"),
		r(gimmick, "OSC、外部联动 OSC", "OSC、心率计、电击设备、桌面操作等和外部程序联动的", "osc 心拍 pishock dg-lab desktop"),
		r(adult, "R18、DPS、SPS", "DPS、SPS、口水、爆衣等成人向", "dps sps penetration r18 r-18 yodare 唾液 ばくぬぎ 淫紋", "R18 DPS"),
	}
}

// planDefaults：没存过方案的文件夹，按名字给内置方案；认不出的没有（空表）。
func planDefaults(name string) []planRow {
	id := identifyCategory(name)
	n := strings.ToLower(id.key)
	var rows []planRow
	switch {
	case strings.Contains(n, "fullset"):
		rows = defaultPlanRows()
	case strings.Contains(n, "hair") || strings.Contains(n, "发型"):
		rows = defaultHairPlanRows()
	case strings.Contains(n, "shader") || strings.Contains(n, "着色器"):
		rows = defaultShaderPlanRows()
	case strings.Contains(n, "avatarplugin") || strings.Contains(n, "模型插件"): // 不能只看 plugin：「地图插件 MapPlugins」不是这个
		rows = defaultPluginPlanRows()
	}
	for i := range rows {
		rows[i].Name = categoryName(rows[i].Name, id.lang)
	}
	return rows
}

// 切换语言后，旧的父分类下可能有其他语言的新子分类。按真实目录匹配默认方案。
func planDefaultsForNode(node *treeNode) []planRow {
	rows := planDefaults(node.Name)
	if len(rows) == 0 {
		return nil
	}
	children := make(map[string]bool, len(node.Children))
	for _, child := range node.Children {
		children[child.Name] = true
	}
	for i := range rows {
		rows[i].Name = existingCategory(rows[i].Name, children)
	}
	return rows
}

var (
	planKeywordsMu sync.RWMutex
	planKeywords   = map[string][]string{} // 分类名 → 关键词（给整理建议用，所有文件夹的方案合在一起）
)

func setPlanKeywords(plans []categoryPlan) {
	m := map[string][]string{}
	for _, plan := range plans {
		for _, r := range plan.Rows {
			key := foldText(r.Name)
			m[key] = append(m[key], r.Keywords...)
		}
	}
	planKeywordsMu.Lock()
	planKeywords = m
	planKeywordsMu.Unlock()
}

func planTermsFor(name string) []string {
	planKeywordsMu.RLock()
	defer planKeywordsMu.RUnlock()
	return planKeywords[foldText(name)]
}

// savedPlans：保存过的方案，按父文件夹（旧版只存一份的 Plan 也算进来）。调用方需持有读锁。
func (lib *library) savedPlans() map[string]*categoryPlan {
	out := map[string]*categoryPlan{}
	if p := lib.settings.Plan; p != nil && p.Parent != "" {
		out[p.Parent] = p
	}
	for parent, p := range lib.settings.Plans {
		if p != nil {
			out[parent] = p
		}
	}
	return out
}

// planFor：这个文件夹的方案：保存过的；没有就按名字给内置方案。调用方需持有读锁。
func (lib *library) planFor(parent string) (categoryPlan, bool) {
	if p := lib.savedPlans()[parent]; p != nil {
		plan := *p
		plan.Parent = parent
		return plan, true
	}
	plan := categoryPlan{Parent: parent, Rows: []planRow{}}
	if node := findNode(lib.tree, parent); node != nil && parent != "" {
		if rows := planDefaultsForNode(node); rows != nil {
			plan.Rows = rows
		}
	}
	return plan, false
}

// currentPlan：分类方案页默认显示的方案：上次看的文件夹；没有时取名字里有 FullSet 的顶层分类。调用方需持有读锁。
func (lib *library) currentPlan() categoryPlan {
	parent := lib.settings.PlanParent
	if parent == "" && lib.settings.Plan != nil {
		parent = lib.settings.Plan.Parent
	}
	if parent == "" && lib.tree != nil {
		for _, root := range lib.tree.Children {
			for _, c := range root.Children {
				if strings.Contains(strings.ToLower(identifyCategory(c.Name).key), "fullset") {
					parent = c.Path
				}
			}
		}
	}
	plan, _ := lib.planFor(parent)
	return plan
}

// allPlans：所有生效的方案：保存过的，加上没存过、但按名字有内置方案的顶层分类。调用方需持有读锁。
func (lib *library) allPlans() []categoryPlan {
	saved := lib.savedPlans()
	var out []categoryPlan
	for _, p := range saved {
		out = append(out, *p)
	}
	if lib.tree != nil {
		for _, root := range lib.tree.Children {
			for _, c := range root.Children {
				if saved[c.Path] == nil {
					if rows := planDefaultsForNode(c); rows != nil {
						out = append(out, categoryPlan{Parent: c.Path, Rows: rows})
					}
				}
			}
		}
	}
	return out
}

type mergeSource struct {
	Name    string `json:"name"`
	Exists  bool   `json:"exists"`
	Entries int    `json:"entries"` // 文件夹里要移动的文件 / 文件夹数
	Items   int    `json:"items"`   // 素材数
	Rename  bool   `json:"rename,omitempty"`
}

type mergePlanResult struct {
	Target       string        `json:"target"`
	TargetExists bool          `json:"targetExists"`
	Sources      []mergeSource `json:"sources"`
	Conflicts    []string      `json:"conflicts,omitempty"`
	NoOp         bool          `json:"noop"`
	Error        string        `json:"error,omitempty"`
	BatchID      string        `json:"batchId,omitempty"`
	Moved        int           `json:"moved,omitempty"`
}

// planMerge：计算（dryRun）或执行一行的合并。调用方持有 fileOpsMu。
func (lib *library) planMerge(parent string, row planRow, dryRun bool) mergePlanResult {
	res := mergePlanResult{Target: row.Name, Sources: []mergeSource{}}
	lib.mu.RLock()
	root, parentRel, err := lib.parseTreePath(parent)
	var rootDir string
	if err == nil {
		rootDir = lib.rootPaths()[root]
	}
	tree := lib.tree
	lib.mu.RUnlock()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if err := validFolderName(row.Name); err != nil {
		res.Error = "分类名「" + row.Name + "」不能用作文件夹名：" + err.Error()
		return res
	}
	targetRel := path.Join(parentRel, row.Name)
	res.TargetExists = exists(displayPath(rootDir, targetRel))
	targetNames := map[string]bool{}
	if res.TargetExists {
		entries, _ := os.ReadDir(displayPath(rootDir, targetRel))
		for _, e := range entries {
			targetNames[e.Name()] = true
		}
	}
	type src struct {
		name    string
		entries []string
	}
	var srcs []src
	for _, name := range row.Sources {
		if name == row.Name || strings.ContainsAny(name, "/\\") || name == "" {
			continue
		}
		s := mergeSource{Name: name}
		dir := displayPath(rootDir, path.Join(parentRel, name))
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			s.Exists = true
			entries, _ := os.ReadDir(dir)
			var names []string
			for _, e := range entries {
				if !skipName(e.Name()) {
					names = append(names, e.Name())
				}
			}
			s.Entries = len(names)
			if node := findNode(tree, treePath(root, path.Join(parentRel, name))); node != nil {
				s.Items = node.Count
			}
			if len(names) > 0 { // 已经移空的旧文件夹不用再合并
				srcs = append(srcs, src{name, names})
			}
		}
		res.Sources = append(res.Sources, s)
	}
	// 目标还不存在：素材最多的旧分类直接改名成目标；其余的并入（同名子文件夹会继续往里合并）
	renameIdx := -1
	if !res.TargetExists && len(srcs) > 0 {
		best := 0
		for i, s := range srcs {
			if len(s.entries) > len(srcs[best].entries) {
				best = i
			}
		}
		renameIdx = best
		for i := range res.Sources {
			if res.Sources[i].Name == srcs[best].name {
				res.Sources[i].Rename = true
			}
		}
	}
	// 合并时目标的实际位置：已存在就是目标；否则先用要改名的那个旧分类代替计算
	base := targetRel
	if renameIdx >= 0 {
		base = path.Join(parentRel, srcs[renameIdx].name)
	}
	plans := make([][]mergeOp, len(srcs))
	for i, s := range srcs {
		if i == renameIdx {
			continue
		}
		ops, conflicts, err := planDirMerge(rootDir, path.Join(parentRel, s.name), base)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		plans[i] = retarget(ops, base, targetRel)
		res.Conflicts = append(res.Conflicts, conflicts...)
	}
	res.NoOp = len(srcs) == 0 // 没有要并入的旧分类：目标已在或根本没有对应文件夹，都不动（不凭空新建空文件夹）
	if dryRun || res.NoOp || len(res.Conflicts) > 0 {
		if len(res.Conflicts) > 0 {
			res.Error = fmt.Sprintf("目标里已有同名文件 %d 个，这一行没有合并", len(res.Conflicts))
		}
		return res
	}

	// 执行：先改名，再逐个并入；记录按执行的倒序存，撤销时按顺序搬回即可
	var records []moveItemRecord
	moved := 0
	if renameIdx >= 0 {
		from := path.Join(parentRel, srcs[renameIdx].name)
		if err := os.Rename(displayPath(rootDir, from), displayPath(rootDir, targetRel)); err != nil {
			res.Error = describeRenameError(err, row.Name).Error()
			return res
		}
		records = append(records, moveItemRecord{Title: "「" + srcs[renameIdx].name + "」改名为「" + row.Name + "」", Entries: []moveEntry{{From: from, To: targetRel}}})
		moved += len(srcs[renameIdx].entries)
	}
	var partial error
	for i, s := range srcs {
		if i == renameIdx || partial != nil {
			continue
		}
		done, err := execDirMerge(rootDir, plans[i])
		if len(done) > 0 {
			records = append(records, moveItemRecord{Title: "「" + s.name + "」并入「" + row.Name + "」", Entries: done})
			moved += len(done)
		}
		partial = err
	}
	for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
		records[i], records[j] = records[j], records[i]
	}
	if len(records) > 0 {
		batch := &moveBatch{ID: newBatchID(), Time: time.Now(), Root: root, Target: targetRel, Items: records}
		if partial != nil {
			batch.Partial = partial.Error()
		}
		if err := lib.saveMoves(append(lib.loadMoves(), batch)); err != nil {
			log.Printf("移动记录保存失败：%v", err)
		}
		res.BatchID = batch.ID
	}
	res.Moved = moved
	if partial != nil {
		res.Error = "中途停止：" + describeRenameError(partial, row.Name).Error() + "（已移动的可以在移动记录里撤销）"
	}
	log.Printf("按方案合并「%s」：移动 %d 项", row.Name, moved)
	return res
}

// createPlanFolders：在 parent 下建出方案里有、还不存在的分类文件夹（空的）。返回建了哪些。
func (lib *library) createPlanFolders(parent string) ([]string, error) {
	lib.mu.RLock()
	plan, _ := lib.planFor(parent)
	root, rel, err := lib.parseTreePath(parent)
	rootDir := ""
	if err == nil {
		rootDir = lib.rootPaths()[root]
	}
	single := lib.singleDir != "" && parent == treePath(lib.singleRoot, lib.singleDir)
	lib.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	if single {
		return nil, errors.New("单模型适配下面是一个个模型，不按分类方案建文件夹")
	}
	if len(plan.Rows) == 0 {
		return nil, errors.New("这个文件夹还没有分类方案")
	}
	created := []string{}
	for _, row := range plan.Rows {
		name := strings.TrimSpace(row.Name)
		if validFolderName(name) != nil {
			continue
		}
		target := displayPath(rootDir, path.Join(rel, name))
		if exists(target) {
			continue
		}
		if err := os.Mkdir(target, 0o775); err != nil {
			if errors.Is(err, fs.ErrPermission) {
				return created, errors.New("没有写入权限：请在应用设置的「授权目录」里把资源库改为「读写」")
			}
			return created, fmt.Errorf("新建「%s」失败：%v", name, err)
		}
		lib.noteEmptyDir(treePath(root, path.Join(rel, name)))
		created = append(created, name)
	}
	if len(created) > 0 {
		log.Printf("按方案建分类文件夹「%s」：%s", parent, strings.Join(created, "、"))
	}
	return created, nil
}

// handlePlan：GET ?parent= 读取某个文件夹的方案（不填是上次看的）；POST 保存（空表 = 恢复内置）；
// POST ?merge=1 预览或执行合并（{parent, rows:[下标], dryRun}）。
func (lib *library) handlePlan(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet:
		lib.mu.RLock()
		plan := lib.currentPlan()
		if parent := r.URL.Query().Get("parent"); parent != "" {
			plan, _ = lib.planFor(parent)
		}
		_, saved := lib.planFor(plan.Parent)
		rules := map[string]string{} // 所有方案的「一眼判断」，分类树悬停用
		for _, p := range lib.allPlans() {
			for _, row := range p.Rows {
				if row.Rule != "" {
					rules[row.Name] = row.Rule
				}
			}
		}
		defaults := defaultPlanRows()
		if node := findNode(lib.tree, plan.Parent); node != nil {
			if rows := planDefaultsForNode(node); rows != nil {
				defaults = rows
			}
		}
		var children []map[string]any
		if node := findNode(lib.tree, plan.Parent); node != nil {
			for _, c := range node.Children {
				children = append(children, map[string]any{"name": c.Name, "count": c.Count})
			}
		}
		var parents []string
		if lib.tree != nil {
			for _, root := range lib.tree.Children {
				for _, c := range root.Children {
					parents = append(parents, c.Path)
				}
			}
		}
		lib.mu.RUnlock()
		sort.Strings(parents)
		single := "" // 「单模型适配」下面是一个个模型，不用分类方案，页面提示去「模型子分类」
		if lib.singleDir != "" {
			single = treePath(lib.singleRoot, lib.singleDir)
		}
		writeJSON(w, 200, map[string]any{"plan": plan, "saved": saved, "children": children, "parents": parents, "defaults": defaults, "rules": rules, "single": single})
	case r.Method == http.MethodPost && r.URL.Query().Get("create") == "1":
		// 方案里有、文件夹里还没有的分类：建成空文件夹（之后靠整理建议、AI 兜底往里分）
		var body struct {
			Parent string `json:"parent"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Parent == "" {
			writeJSON(w, 400, map[string]string{"error": "请先选文件夹"})
			return
		}
		created, err := lib.createPlanFolders(body.Parent)
		if err != nil {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "created": created})
			return
		}
		writeJSON(w, 200, map[string]any{"created": created})
	case r.Method == http.MethodPost && r.URL.Query().Get("merge") == "":
		var plan categoryPlan
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&plan); err != nil {
			writeJSON(w, 400, map[string]string{"error": "方案格式错误"})
			return
		}
		lib.mu.Lock()
		if plan.Parent == "" {
			plan.Parent = lib.currentPlan().Parent
		}
		if lib.settings.Plan != nil { // 旧版存的那一份挪进 Plans
			if lib.settings.Plans == nil {
				lib.settings.Plans = map[string]*categoryPlan{}
			}
			if old := lib.settings.Plan; old.Parent != "" && lib.settings.Plans[old.Parent] == nil {
				lib.settings.Plans[old.Parent] = old
			}
			lib.settings.Plan = nil
		}
		if len(plan.Rows) == 0 {
			delete(lib.settings.Plans, plan.Parent) // 恢复内置
		} else {
			if lib.settings.Plans == nil {
				lib.settings.Plans = map[string]*categoryPlan{}
			}
			lib.settings.Plans[plan.Parent] = &plan
		}
		lib.settings.PlanParent = plan.Parent
		all := lib.allPlans()
		lib.mu.Unlock()
		setPlanKeywords(all)
		if err := lib.saveSettings(); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
			return
		}
		go lib.buildSuggestions()
		writeJSON(w, 200, map[string]bool{"ok": true})
	case r.Method == http.MethodPost:
		var body struct {
			Parent string `json:"parent"`
			Rows   []int  `json:"rows"`
			DryRun bool   `json:"dryRun"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		fileOpsMu.Lock()
		lib.mu.RLock()
		plan := lib.currentPlan()
		if body.Parent != "" {
			plan, _ = lib.planFor(body.Parent)
		}
		scanning := lib.scanning
		lib.mu.RUnlock()
		if scanning && !body.DryRun {
			fileOpsMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "正在扫描资源库，扫描完成后再合并"})
			return
		}
		if plan.Parent == "" {
			fileOpsMu.Unlock()
			writeJSON(w, 400, map[string]string{"error": errors.New("没有设置方案作用的文件夹").Error()})
			return
		}
		var results []mergePlanResult
		changed := false
		for _, i := range body.Rows {
			if i < 0 || i >= len(plan.Rows) {
				continue
			}
			res := lib.planMerge(plan.Parent, plan.Rows[i], body.DryRun)
			if res.Moved > 0 || res.BatchID != "" {
				changed = true
			}
			results = append(results, res)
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
			lib.note(r, "organize", fmt.Sprintf("按分类方案合并文件夹：移动 %d 项", moved))
			go lib.rescan()
		}
		writeJSON(w, 200, map[string]any{"results": results})
	default:
		writeJSON(w, 405, map[string]string{"error": "不支持"})
	}
}
