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
}

// 中文分类关键词 → 日文 / 英文写法。分类名里含这个关键词就用这些词匹配。
var suggestDict = map[string][]string{
	"女仆": {"メイド", "maid"}, "泳装": {"水着", "スク水", "swimsuit", "swimwear", "bikini", "ビキニ"}, "比基尼": {"ビキニ", "bikini"},
	"护士": {"ナース", "nurse"}, "旗袍": {"チャイナ", "qipao", "cheongsam"}, "和服": {"着物", "和服", "和装", "kimono"},
	"浴衣": {"浴衣", "yukata"}, "兔女郎": {"バニー", "bunny"}, "魅魔": {"サキュバス", "succubus"}, "修女": {"シスター", "nun", "修道"},
	"教会": {"シスター", "修道", "教会"}, "花嫁": {"花嫁", "ウェディング", "wedding", "bride", "ブライダル"}, "婚纱": {"ウェディング", "wedding", "花嫁"},
	"睡衣": {"パジャマ", "pajama", "ネグリジェ", "nightwear", "sleepwear"}, "内衣": {"ランジェリー", "下着", "lingerie", "underwear"},
	"丝袜": {"タイツ", "ストッキング", "tights", "stocking", "ガーター"}, "袜子": {"ソックス", "靴下", "socks", "ニーハイ"},
	"毛衣": {"ニット", "セーター", "knit", "sweater", "カーディガン", "cardigan"}, "外套": {"コート", "ジャケット", "coat", "jacket", "パーカー", "hoodie"},
	"羽绒服": {"ダウン", "puffer"}, "学院": {"スクール", "学園", "学生", "school"}, "jk": {"セーラー", "ブレザー", "sailor", "blazer"},
	"水手服": {"セーラー", "sailor"}, "体操服": {"体操服", "ブルマ", "gym"}, "运动": {"スポーツ", "ジャージ", "sports", "jersey"},
	"竞速": {"レースクイーン", "racing"}, "赛博": {"サイバー", "cyber", "テック", "techwear"}, "朋克": {"パンク", "punk"},
	"战术": {"タクティカル", "tactical", "ミリタリー", "military"}, "哥特": {"ゴシック", "gothic", "goth"}, "lolita": {"ロリータ", "lolita"},
	"连衣裙": {"ワンピース", "onepiece"}, "礼服": {"ドレス", "gown", "パーティー"}, "长裙": {"ロングスカート", "ドレス"},
	"超短裙": {"ミニスカ", "miniskirt"}, "衬衫": {"シャツ", "ブラウス", "shirt", "blouse"}, "圣诞": {"クリスマス", "サンタ", "christmas", "xmas", "santa"},
	"万圣节": {"ハロウィン", "halloween"}, "天使": {"天使", "エンジェル", "angel"}, "恶魔": {"悪魔", "デビル", "devil", "demon"},
	"恶堕": {"悪堕ち", "堕天", "fallen"}, "巫女": {"巫女", "miko"}, "魔女": {"魔女", "witch"}, "魔法少女": {"魔法少女", "magical"},
	"吸血鬼": {"ヴァンパイア", "吸血鬼", "vampire"}, "僵尸": {"キョンシー", "ゾンビ", "zombie", "jiangshi"}, "警察": {"ポリス", "警察", "police"},
	"偶像": {"アイドル", "idol"}, "胶衣": {"ラバー", "ボディスーツ", "latex", "bodysuit"}, "机甲": {"メカ", "アーマー", "mecha", "armor"},
	"机娘": {"メカ", "mecha"}, "龙娘": {"ドラゴン", "dragon"}, "兽娘": {"ケモ", "kemono"}, "古装": {"漢服", "中華", "hanfu"},
	"围裙": {"エプロン", "apron"}, "厨房": {"キッチン", "kitchen"}, "浴室": {"バスタオル", "バスルーム", "お風呂", "bathroom"},
	"毛巾": {"タオル", "towel"}, "人鱼": {"マーメイド", "人魚", "mermaid"}, "潜水": {"ダイバー", "ウェットスーツ", "diver", "wetsuit"},
	"小丑": {"ピエロ", "ジョーカー", "clown", "joker"}, "乐队": {"バンド", "ギター", "band"}, "玩偶": {"着ぐるみ", "kigurumi"},
	"雨衣": {"レインコート", "raincoat"}, "户外": {"アウトドア", "outdoor", "ストリート", "street"}, "城市": {"ストリート", "street", "シティ"},
	"夏日": {"サマー", "summer"}, "半透明": {"シースルー", "透け", "seethrough", "sheer"}, "情趣": {"セクシー", "sexy"},
	"地雷系": {"地雷系", "量産型", "jirai"}, "可爱": {"キュート", "ガーリー", "cute"}, "常服": {"カジュアル", "私服", "casual"},
	"室内": {"ルームウェア", "部屋着", "roomwear"}, "上班": {"オフィス", "office", "スーツ"}, "ol": {"オフィス", "office"},
	"异域": {"エスニック", "アラビアン", "踊り子", "ethnic", "arabian", "dancer"}, "丝带": {"リボン", "ribbon"}, "极少布料": {"マイクロ", "micro"},
	"情人节": {"バレンタイン", "valentine"}, "辣妹": {"ギャル", "gyaru"}, "角色扮演": {"コスプレ", "cosplay"}, "警察制服": {"ポリス", "police"},
	"偶像服": {"アイドル", "idol"}, "打歌": {"ステージ", "ライブ", "stage"}, "花嫁纯白": {"花嫁"}, "外骨骼": {"exoskeleton"},
	// 单模型下的资源种类
	"衣服": {"衣装", "outfit", "clothes"}, "发型": {"髪型", "ヘア", "ウィッグ", "hair", "wig"}, "头发": {"髪型", "ヘア", "hair"},
	"饰品": {"アクセ", "アクセサリー", "ピアス", "イヤリング", "ネックレス", "accessory"}, "鞋": {"シューズ", "ブーツ", "ヒール", "shoes", "boots"},
	"贴图": {"テクスチャ", "メイク", "texture", "makeup"}, "纹理": {"テクスチャ", "texture"}, "尾巴": {"しっぽ", "尻尾", "tail"},
	"表情": {"表情", "expression", "emote"}, "姿势": {"ポーズ", "pose"}, "动作": {"モーション", "アニメーション", "motion", "animation"},
	"翅膀": {"翼", "wing"}, "帽子": {"帽子", "ハット", "キャップ", "hat", "cap"}, "眼镜": {"眼鏡", "メガネ", "glasses"},
}

var categorySplit = regexp.MustCompile(`[、,，/／|｜\s()（）]+`)

// itemFeatures：标题、BOOTH 商品名与标签的折叠文本、词集合、标签集合。
type itemFeatures struct {
	text  string
	words map[string]bool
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
	return itemFeatures{text: text, words: words}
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

func termHit(f itemFeatures, term string) bool {
	if isASCIIWord(term) {
		if len(term) < 3 {
			return false
		}
		return f.words[term] || f.words["#"+term]
	}
	if len([]rune(term)) < 2 {
		return false
	}
	return strings.Contains(f.text, term)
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
	if lib.index != nil {
		for _, item := range lib.index.Items {
			s := lib.suggestions[item.ID]
			if len(s) == 0 || (dir != "" && treePath(item.Root, item.Dir) != dir) {
				continue
			}
			rw := row{ID: item.ID, Title: item.Title, Cover: item.Cover, Root: item.Root, Base: item.Base, MTime: item.MTime, Target: s[0]}
			if clean := cleanTitle(item.Title); clean != item.Title {
				rw.Display = clean
			}
			rows = append(rows, rw)
		}
	}
	writeJSON(w, 200, map[string]any{"items": rows})
}
