package main

import (
	"net/http"
	"regexp"
	"strings"
)

// 整理建议：给「还没分到子分类」的素材推荐一个子分类。打分与回测见 suggest_knn.go；
// 这里是建议的数据结构、子分类名关键词词典（女仆 → メイド / maid 等）和「按建议整理」接口。

type suggestion struct {
	Path  string   `json:"path"`
	Name  string   `json:"name"`
	Score float64  `json:"score"`
	Why   []string `json:"why,omitempty"` // 依据：命中的词
	AI    bool     `json:"ai,omitempty"`  // AI 兜底给的（suggest_ai.go），Score 是 AI 说的把握
}

// 中文分类关键词 → 日文 / 英文写法。分类名里含这个关键词就用这些词匹配。
var suggestDict = map[string][]string{
	"女仆": {"メイド", "maid"}, "泳装": {"水着", "スク水", "swimsuit", "swimwear", "bikini", "ビキニ"}, "比基尼": {"ビキニ", "bikini"},
	"护士": {"ナース", "nurse"}, "旗袍": {"チャイナ", "qipao", "cheongsam"}, "和服": {"着物", "和服", "和装", "kimono"},
	"浴衣": {"浴衣", "yukata"}, "兔女郎": {"バニー", "bunny", "うさ", "rabbit"}, "魅魔": {"サキュバス", "succubus"}, "修女": {"シスター", "nun", "修道", "sister", "聖女"},
	"教会": {"シスター", "修道", "教会"}, "花嫁": {"花嫁", "ウェディング", "wedding", "bride", "ブライダル"}, "婚纱": {"ウェディング", "wedding", "花嫁"},
	"睡衣": {"パジャマ", "pajama", "ネグリジェ", "nightwear", "sleepwear"}, "内衣": {"ランジェリー", "下着", "lingerie", "underwear"},
	"丝袜": {"タイツ", "ストッキング", "tights", "stocking", "ガーター"}, "袜子": {"ソックス", "靴下", "socks", "ニーハイ"},
	"毛衣": {"ニット", "セーター", "knit", "sweater", "カーディガン", "cardigan"}, "外套": {"コート", "ジャケット", "coat", "jacket", "パーカー", "hoodie"},
	"羽绒服": {"ダウン", "puffer"}, "学院": {"スクール", "学園", "学生", "school"}, "jk": {"セーラー", "ブレザー", "sailor", "blazer"},
	"水手服": {"セーラー", "sailor"}, "体操服": {"体操服", "ブルマ", "gym"}, "运动": {"スポーツ", "ジャージ", "sports", "jersey"},
	"竞速": {"レースクイーン", "racing"}, "赛博": {"サイバー", "cyber", "テック", "techwear"}, "朋克": {"パンク", "punk"},
	"战术": {"タクティカル", "tactical", "ミリタリー", "military"}, "哥特": {"ゴシック", "gothic", "goth"}, "lolita": {"ロリータ", "lolita"},
	"礼服": {"ドレス", "gown", "パーティー"}, "长裙": {"ロングスカート", "ドレス"},
	"超短裙": {"ミニスカ", "miniskirt"}, "衬衫": {"シャツ", "ブラウス", "shirt", "blouse"}, "圣诞": {"クリスマス", "サンタ", "christmas", "xmas", "santa"},
	"万圣节": {"ハロウィン", "halloween"}, "天使": {"天使", "エンジェル", "angel"}, "恶魔": {"悪魔", "デビル", "devil", "demon"},
	"恶堕": {"悪堕ち", "堕天", "fallen"}, "巫女": {"巫女", "miko"}, "魔女": {"魔女", "witch"}, "魔法少女": {"魔法少女", "magical"},
	"吸血鬼": {"ヴァンパイア", "吸血鬼", "vampire"}, "僵尸": {"キョンシー", "ゾンビ", "zombie", "jiangshi"}, "警察": {"ポリス", "警察", "police"},
	"偶像": {"アイドル", "idol"}, "胶衣": {"ラバー", "ボディスーツ", "latex", "bodysuit"}, "机甲": {"メカ", "アーマー", "mecha", "armor"},
	"机娘": {"メカ", "mecha"}, "龙娘": {"ドラゴン", "dragon"}, "兽娘": {"ケモ", "kemono", "獣", "ドラゴン", "dragon", "竜", "ねこ", "猫", "cat", "くま", "熊", "bear", "うさぎ", "羊", "狼", "wolf", "犬", "dog", "狐", "fox", "魚", "fish", "恐竜", "dino"}, "古装": {"漢服", "中華", "hanfu"},
	"围裙": {"エプロン", "apron"}, "厨房": {"キッチン", "kitchen"}, "浴室": {"バスタオル", "バスルーム", "お風呂", "bathroom"},
	"毛巾": {"タオル", "towel"}, "人鱼": {"マーメイド", "人魚", "mermaid"}, "潜水": {"ダイバー", "ウェットスーツ", "diver", "wetsuit"},
	"小丑": {"ピエロ", "ジョーカー", "clown", "joker"}, "乐队": {"バンド", "ギター", "band"}, "玩偶": {"着ぐるみ", "kigurumi", "ぬいぐるみ", "plush"},
	"雨衣": {"レインコート", "raincoat"}, "户外": {"アウトドア", "outdoor", "ストリート", "street"}, "城市": {"ストリート", "street", "シティ"},
	"夏日": {"サマー", "summer"}, "半透明": {"シースルー", "透け", "seethrough", "sheer"}, "情趣": {"セクシー", "sexy"},
	"地雷系": {"地雷系", "量産型", "jirai"}, "可爱": {"キュート", "ガーリー", "cute"}, "常服": {"カジュアル", "私服", "casual"},
	"室内": {"ルームウェア", "部屋着", "roomwear"}, "上班": {"オフィス", "office", "スーツ", "suit"}, "ol": {"オフィス", "office"},
	"异域": {"エスニック", "アラビアン", "踊り子", "ethnic", "arabian", "dancer"}, "丝带": {"リボン", "ribbon"}, "极少布料": {"マイクロ", "micro"},
	"情人节": {"バレンタイン", "valentine"}, "辣妹": {"ギャル", "gyaru"}, "角色扮演": {"コスプレ", "cosplay"}, "警察制服": {"ポリス", "police"},
	"偶像服": {"アイドル", "idol"}, "打歌": {"ステージ", "ライブ", "stage"}, "花嫁纯白": {"花嫁"}, "外骨骼": {"exoskeleton"},
	// 单模型下的资源种类
	"衣服": {"衣装", "outfit", "clothes"}, "发型": {"髪型", "ヘア", "ウィッグ", "hair", "wig"}, "头发": {"髪型", "ヘア", "hair"},
	"饰品": {"アクセ", "アクセサリー", "ピアス", "イヤリング", "ネックレス", "accessory"}, "鞋": {"シューズ", "ブーツ", "ヒール", "shoes", "boots"},
	"贴图": {"テクスチャ", "メイク", "texture", "makeup", "make up"}, "纹理": {"テクスチャ", "texture"}, "尾巴": {"しっぽ", "尻尾", "tail"},
	"表情": {"表情", "expression", "emote"}, "姿势": {"ポーズ", "pose"}, "动作": {"モーション", "アニメーション", "motion", "animation"},
	"翅膀": {"翼", "wing"}, "帽子": {"帽子", "ハット", "キャップ", "hat", "cap"}, "眼镜": {"眼鏡", "メガネ", "glasses"},
	// 发型（按真实素材库的「发型」分类补的，2026-11-03）
	"单马尾": {"ポニーテール", "ポニテ", "ponytail", "pony"}, "双马尾": {"ツインテール", "ツインテ", "ローツイン", "ツイン", "twintail", "twin"},
	"侧马尾": {"サイドテール", "サイドポニー", "sidetail", "三つ編み", "みつあみ", "braid"}, "辫": {"三つ編み", "みつあみ", "編み込み", "braid"},
	"散发": {"ロングヘア", "ロング", "ストレート", "セミロング", "ウェーブ", "ウルフ", "long", "straight", "wavy"},
	"短发": {"ショート", "ボブ", "short", "bob"}, "团子": {"お団子", "団子", "おだんご", "bun"},
	"丸子": {"お団子", "団子", "おだんご", "シニヨン", "bun"}, "盘发": {"ハーフアップ", "アップ", "シニヨン", "halfup", "updo"}, "半扎": {"ハーフアップ", "halfup"},
	"长发": {"ロングヘア", "ロング", "ストレート", "long", "straight"}, "卷发": {"ウェーブ", "カール", "パーマ", "ふわふわ", "wave", "wavy", "curl"},
	"狼尾": {"ウルフ", "レイヤー", "wolf", "layer"}, "层次": {"レイヤー", "layer"}, "男生": {"メンズ", "男性", "boy", "men"}, "刘海": {"前髪", "アホ毛", "bangs"},
	// 衣服
	"舞台":  {"ステージ", "stage", "live"},
	"紧身衣": {"ボディスーツ", "bodysuit", "全身タイツ"},
	"冬装":  {"冬", "winter", "コート", "ダウン", "ニット", "セーター", "マフラー"}, "夏装": {"夏", "summer", "サマー"},
	"甜美": {"ガーリー", "girly", "フリル", "frill", "スウィート", "sweet"}, "街头": {"ストリート", "street", "スケーター", "skater"},
	"居家": {"ルームウェア", "部屋着", "roomwear"}, "连衣裙": {"ワンピース", "onepiece"}, "紧身": {"ボディスーツ", "bodysuit"},
	// 饰品
	"光环": {"ヘイロー", "ヘイロ", "光輪", "天使の輪", "halo"}, "发卡": {"ヘアピン", "ヘアクリップ", "髪飾り", "hairpin"},
	"头饰": {"髪飾り", "ヘッドドレス", "カチューシャ", "headdress"}, "嘴里": {"咥え", "くわえ", "ロリポップ", "キャンディ", "lollipop"},
	"角": {"ツノ", "horn"}, "王冠": {"王冠", "crown", "ティアラ", "tiara"}, "戒指": {"リング", "指輪", "ring"}, "耳钉": {"ピアス", "イヤリング", "earring"},
	"武器": {"武器", "剣", "ソード", "sword", "銃", "gun", "weapon", "刀"}, "手枪": {"銃", "ハンドガン", "pistol", "gun"},
	"弓": {"アーチェリー", "archery"}, "眼罩": {"眼帯", "eyepatch", "アイマスク"}, "美甲": {"ネイル", "nail"},
	"耳朵": {"ケモミミ", "けもみみ", "ear"}, "耳机": {"ヘッドホン", "ヘッドフォン", "headphone"}, "舌头": {"舌", "tongue"},
	"牙齿": {"八重歯", "牙", "fang", "teeth"}, "蝴蝶结": {"リボン", "ribbon"}, "面具": {"マスク", "仮面", "mask"},
	"项链": {"ネックレス", "necklace", "チョーカー", "choker"}, "手套": {"手袋", "グローブ", "glove"},
	"手表": {"時計", "watch", "ブレスレット", "bracelet"}, "伞": {"傘", "umbrella"}, "扇子": {"扇", "fan"},
	// 贴图、特效
	"眼睛": {"瞳", "アイテクスチャ", "eye", "iris"}, "妆容": {"メイク", "makeup", "チーク"}, "纹身": {"タトゥー", "tattoo"},
	"皮肤": {"スキン", "肌", "skin"}, "拖尾": {"トレイル", "trail"}, "激光": {"レーザー", "laser"}, "烟花": {"花火", "firework"},
}

var categorySplit = regexp.MustCompile(`[、,，/／|｜\s()（）]+`)

// itemFeatures：标题、BOOTH 商品名与标签的折叠文本、词集合、标签集合。
// title / titleWords 只有标题和 BOOTH 商品名：关键词出现在这里比只出现在标签里可靠得多（标签常常一大串、互相矛盾）。
type itemFeatures struct {
	text       string
	words      map[string]bool
	title      string
	titleWords []string // 标题里的英文词（连写的也在，如 kururipony）
}

func suggestFeatures(item *Item, info *boothInfo, archive string) itemFeatures {
	parts := []string{item.Title, archive}
	if info != nil && info.Status == "ok" {
		parts = append(parts, info.Name)
		parts = append(parts, info.Tags...)
		if info.Category != "" {
			parts = append(parts, info.Category)
		}
	}
	text := foldText(strings.Join(parts, " \n "))
	words := map[string]bool{}
	for _, w := range splitWords(text, true) {
		r := []rune(w)
		if isASCIIWord(w) {
			if len(r) >= 3 && !suggestStop[w] {
				words[w] = true
			}
			continue
		}
		if len(r) >= 2 {
			words[w] = true
			for i := 0; i+2 <= len(r) && len(r) > 2; i++ {
				words[string(r[i:i+2])] = true // 连写的日文 / 中文按两个字切开，「ビーチメイドカフェ」也能命中「メイ」「イド」
			}
		}
	}
	if info != nil {
		for _, tag := range info.Tags {
			words["#"+foldText(tag)] = true
		}
	}
	title := item.Title
	if info != nil && info.Status == "ok" {
		title += " | " + info.Name
	}
	title = foldText(title)
	var titleWords []string
	for _, w := range splitWords(title, false) {
		if isASCIIWord(w) && len(w) >= 3 {
			titleWords = append(titleWords, w)
		}
	}
	return itemFeatures{text: text, words: words, title: title, titleWords: titleWords}
}

var suggestStop = map[string]bool{"the": true, "and": true, "for": true, "set": true, "ver": true, "vrc": true, "vrchat": true, "full": true,
	"avatar": true, "avatars": true, "gift": true, "sale": true, "unity": true, "zip": true, "pack": true, "package": true, "new": true}

func isASCIIWord(w string) bool {
	for _, r := range w {
		if r >= 0x80 {
			return false
		}
	}
	return true
}

// dictTerms：子分类名对应的匹配词（词典 + 分类名本身的英文单词与中文片段）。
func dictTerms(name string) []string {
	folded := foldText(name)
	if key := identifyCategory(name).key; key != name {
		folded += " " + foldText(key)
	}
	var terms []string
	seen := map[string]bool{}
	add := func(t string) {
		t = foldText(t)
		if t != "" && !seen[t] {
			seen[t] = true
			terms = append(terms, t)
		}
	}
	for key, syns := range suggestDict {
		if strings.Contains(folded, key) {
			for _, s := range syns {
				add(s)
			}
		}
	}
	for _, k := range planTermsFor(name) {
		add(k)
	}
	for _, part := range categorySplit.Split(folded, -1) {
		if len([]rune(part)) >= 2 && !suggestStop[part] {
			add(part)
		}
	}
	return terms
}

// termHit：0 没命中；1 在标签、文件名等处命中；2 在标题或 BOOTH 商品名里命中。
// 英文词在标题里也认连写的（kururipony 里的 pony），4 个字母以上才这样认，免得太短的词误中。
func termHit(f itemFeatures, term string) int {
	if isASCIIWord(term) && strings.Contains(term, " ") {
		if strings.Contains(" "+strings.Join(splitWords(f.title, false), " ")+" ", " "+term+" ") {
			return 2
		}
		if strings.Contains(" "+strings.Join(splitWords(f.text, false), " ")+" ", " "+term+" ") {
			return 1
		}
		return 0
	}
	if isASCIIWord(term) {
		if len(term) < 3 {
			return 0
		}
		for _, w := range f.titleWords {
			if w == term || len(term) >= 4 && strings.Contains(w, term) {
				return 2
			}
		}
		if f.words[term] || f.words["#"+term] {
			return 1
		}
		return 0
	}
	if r := []rune(term); len(r) < 2 && !(len(r) == 1 && r[0] >= 0x4e00) {
		return 0
	}
	if strings.Contains(f.title, term) {
		return 2
	}
	if len([]rune(term)) >= 2 && strings.Contains(f.text, term) {
		return 1
	}
	return 0
}

func suggestionPathExcluded(path string, dirs []string) bool {
	for _, dir := range dirs {
		if underPath(path, dir) {
			return true
		}
	}
	return false
}

func suggestionItemExcluded(item *Item, dirs []string) bool {
	return len(dirs) != 0 && (suggestionPathExcluded(treePath(item.Root, item.Dir), dirs) ||
		suggestionPathExcluded(treePath(item.Root, item.Base), dirs))
}

func filterSuggestionPaths(options []suggestion, dirs []string) []suggestion {
	if len(dirs) == 0 {
		return options
	}
	var allowed []suggestion
	for _, option := range options {
		if !suggestionPathExcluded(option.Path, dirs) {
			allowed = append(allowed, option)
		}
	}
	return allowed
}

// Caller holds lib.mu. Filter cached suggestions immediately while a new model is building.
func (lib *library) suggestionsFor(item *Item) []suggestion {
	dirs := lib.settings.NoSuggestDirs
	if suggestionItemExcluded(item, dirs) {
		return nil
	}
	if suggestions := filterSuggestionPaths(lib.suggestions[item.ID], dirs); len(suggestions) > 0 {
		return suggestions
	}
	return filterSuggestionPaths(aiSuggestionFor(item), dirs)
}

// handleSuggestions：某个文件夹下全部有建议的素材（「按建议整理」用）。
func (lib *library) handleSuggestions(w http.ResponseWriter, r *http.Request) {
	dir := strings.Trim(r.URL.Query().Get("dir"), "/")
	type row struct {
		ID      string     `json:"id"`
		Title   string     `json:"title"`
		Display string     `json:"display,omitempty"`
		Cover   string     `json:"cover,omitempty"`
		Root    int        `json:"root"`
		Base    string     `json:"base"`
		MTime   int64      `json:"mtime"`
		Target  suggestion `json:"target"`
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	rows := []row{}
	pending := 0 // 这一层还没分、也没有建议的（AI 可以看）
	vis := lib.visibilityFor(r)
	tree := lib.treeFor(vis)
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if (dir != "" && treePath(item.Root, item.Dir) != dir) || suggestionItemExcluded(item, lib.settings.NoSuggestDirs) || !vis.allows(lib, item) {
				continue
			}
			s := streamSuggestions(lib.suggestionsFor(item), vis, tree)
			if len(s) == 0 {
				if dir != "" {
					pending++
				}
				continue
			}
			rw := row{ID: item.ID, Title: item.Title, Cover: item.Cover, Root: item.Root, Base: item.Base, MTime: item.MTime, Target: s[0]}
			if clean := cleanTitle(item.Title); clean != item.Title {
				rw.Display = clean
			}
			rows = append(rows, rw)
		}
	}
	// AI 兜底：这个文件夹下面有两个以上子分类、管理员填了 Key 时才能用
	canAI := false
	if node := findNode(tree, dir); node != nil && dir != "" && !suggestionPathExcluded(dir, lib.settings.NoSuggestDirs) && (inboxDir.MatchString(dir) || len(node.Children) >= 2) && (lib.singleDir == "" || !strings.HasPrefix(dir+"/", treePath(lib.singleRoot, lib.singleDir)+"/")) {
		lib.assistant.Lock()
		lib.assistantLoad()
		canAI = lib.assistant.conf.Key != ""
		lib.assistant.Unlock()
	}
	writeJSON(w, 200, map[string]any{"items": rows, "pending": pending, "ai": map[string]any{"ready": canAI, "job": aiSuggestStatus()}})
}
