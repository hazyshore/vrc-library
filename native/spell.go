package main

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// 魔法小咒语：有「下载原文件」权限的账号可以给某个素材念一句咒语（四个小词，如「星光·猫耳·奶茶·流星」），
// 复制给访客；访客在「念咒语」里输入后，这个素材的原文件就能下载了。
//   - 咒语 7 天内有效，可以给好几个人用；念成功后，这个账号对这个素材的下载权限保留 7 天；
//   - 只对念咒语的人能看到的素材生效：访客看不到的（成人内容、屏蔽的分类）照样看不到、不能下；
//   - 念错次数有限制（同一账号 10 分钟内 10 次），四个词从 256 个里选，约 43 亿种组合，猜不出来；
//   - 记在 accounts.json：咒语（spells）、各账号解锁的素材（unlocks，按 bindKey，移动后仍认得）。

const (
	spellTTL       = 7 * 24 * time.Hour
	unlockTTL      = 7 * 24 * time.Hour
	maxSpellFails  = 10
	spellFailLock  = 10 * time.Minute
	spellWordCount = 4
)

// 256 个两字小词（不含「魔法」「咒语」等提示文字里会出现的词，方便从整段粘贴里认出来）
var spellWords = strings.Fields(`
星光 月亮 彩虹 流星 云朵 晚霞 晨露 微风 雪花 花瓣 樱花 蘑菇 柳枝 薄荷 玫瑰 铃兰
猫耳 兔耳 狐尾 熊掌 小鹿 企鹅 海豚 鲸鱼 水母 海星 贝壳 珍珠 羽毛 蝴蝶 蜻蜓 萤石
奶茶 布丁 蛋糕 饼干 糖果 果冻 抹茶 可可 草莓 蓝莓 柠檬 蜜桃 椰子 芒果 西瓜 葡萄
发卡 丝带 领结 铃铛 手套 围巾 毛衣 裙摆 披风 皇冠 王冠 戒指 项链 耳环 手链 发箍
钢琴 竖琴 长笛 小鼓 风铃 口琴 唱片 音符 旋律 和弦 节拍 歌谣 舞步 芭蕾 旋转 跳跃
城堡 塔楼 花园 森林 湖泊 溪流 山谷 草原 沙滩 灯塔 港口 小岛 雪山 冰川 温泉 瀑布
魔杖 水晶 宝石 符文 卷轴 药水 星盘 罗盘 沙漏 钥匙 宝箱 地图 信封 邮票 书签 羽笔
晴天 雨滴 雷声 极光 银河 星座 日出 日落 黄昏 黎明 午后 深夜 春风 夏夜 秋叶 冬雪
气球 风筝 积木 拼图 陀螺 弹珠 魔方 玩偶 娃娃 木马 秋千 滑梯 跳绳 泡泡 烟花 灯笼
蜡烛 台灯 壁炉 摇椅 毯子 枕头 抱枕 窗帘 花瓶 茶杯 茶壶 果盘 餐巾 汤匙 叉子 筷子
画笔 颜料 画布 素描 剪纸 折纸 陶瓷 刺绣 编织 毛线 纽扣 针线 布偶 贴纸 印章 相框
火车 帆船 纸鹤 单车 滑板 雪橇 马车 飞艇 潜艇 火箭 卫星 星舰 列车 渡船 缆车 游轮
咖啡 红茶 牛奶 豆浆 汽水 果汁 蜂蜜 果酱 吐司 松饼 煎饼 甜筒 冰棒 雪糕 棉花 米糕
小猫 小狗 仓鼠 刺猬 松鼠 浣熊 考拉 熊猫 狐狸 小羊 小马 白鹤 飞龙 凤凰 麒麟 精灵
勇气 温柔 希望 梦想 奇迹 约定 秘密 心愿 回忆 微笑 拥抱 守护 陪伴 祝福 幸运 惊喜
钻石 琥珀 翡翠 珊瑚 玉石 月石 星砂 玻璃 镜子 泡沫 涟漪 光晕 影子 回声 足迹 灯火
`)

type spell struct {
	Key     string `json:"key"`   // 素材的 bindKey
	Title   string `json:"title"` // 念的时候的素材名（只用来提示）
	By      string `json:"by"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
}

var spellWordRe = func() *regexp.Regexp {
	return regexp.MustCompile(strings.Join(spellWords, "|"))
}()

func newSpellText() string {
	var buf [spellWordCount * 2]byte
	_, _ = rand.Read(buf[:])
	words := make([]string, spellWordCount)
	for i := range words {
		words[i] = spellWords[binary.BigEndian.Uint16(buf[i*2:])%uint16(len(spellWords))]
	}
	return strings.Join(words, "·")
}

// spellCandidates：从粘贴的整段文字里认出咒语（连续的四个词），可能有好几种切法都试一下。
func spellCandidates(text string) []string {
	words := spellWordRe.FindAllString(text, -1)
	var out []string
	for i := 0; i+spellWordCount <= len(words); i++ {
		out = append(out, strings.Join(words[i:i+spellWordCount], "·"))
	}
	return out
}

// pruneSpellsLocked：去掉过期的咒语和解锁。调用方持有锁。
func (s *accountStore) pruneSpellsLocked(now int64) {
	for k, sp := range s.Spells {
		if sp.Expires < now {
			delete(s.Spells, k)
		}
	}
	for _, a := range s.Accounts {
		for k, until := range a.Unlocks {
			if until < now {
				delete(a.Unlocks, k)
			}
		}
	}
}

// unlocked：这个账号对这个素材（bindKey）有没有念咒语解锁的下载。
func (a *account) unlocked(key string) bool {
	return a != nil && a.Unlocks[key] > time.Now().Unix()
}

// canDownloadItem：有「下载原文件」权限，或者念咒语解锁了这个素材。调用方持有 lib.mu 读锁（bindKey 读 Item）。
func canDownloadItem(a *account, item *Item) bool {
	return a.can(permDownload) || item != nil && a.unlocked(bindKey(item))
}

// handleSpell：POST /api/spell {id} 给素材念一句咒语（要有「下载原文件」权限，访客不行）。
func (lib *library) handleSpell(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	user := currentUser(r)
	if user == nil || user.Role == roleGuest || !user.can(permDownload) {
		writeJSON(w, 403, map[string]string{"error": "要有「下载原文件」权限才能念咒语"})
		return
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
		return
	}
	lib.mu.RLock()
	item := lib.item(body.ID)
	var key, title string
	if item != nil {
		key, title = bindKey(item), item.Title
	}
	lib.mu.RUnlock()
	if item == nil {
		writeJSON(w, 404, map[string]string{"error": "素材已不存在，请刷新后重试"})
		return
	}
	text, sp, err := lib.accounts.createSpell(user.Name, key, title)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
		return
	}
	lib.note(r, "spell", "给「"+title+"」念了一句魔法咒语")
	writeJSON(w, 200, map[string]any{"spell": text, "expires": sp.Expires, "title": title})
}

// createSpell：给素材（bindKey）生成一句新咒语并保存。网页念咒语和机器人接口（botshare.go）共用。
func (s *accountStore) createSpell(by, key, title string) (string, *spell, error) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneSpellsLocked(now.Unix())
	if s.Spells == nil {
		s.Spells = map[string]*spell{}
	}
	text := newSpellText()
	for s.Spells[text] != nil {
		text = newSpellText()
	}
	sp := &spell{Key: key, Title: title, By: by, Created: now.Unix(), Expires: now.Add(spellTTL).Unix()}
	s.Spells[text] = sp
	if err := s.saveLocked(); err != nil {
		delete(s.Spells, text)
		return "", nil, err
	}
	return text, sp, nil
}

// handleSpellCast：POST /api/spell/cast {text} 念咒语：认出咒语后，这个账号 7 天内可以下载对应素材。
func (lib *library) handleSpellCast(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	user := currentUser(r)
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || strings.TrimSpace(body.Text) == "" {
		writeJSON(w, 400, map[string]string{"error": "先把咒语粘贴进来"})
		return
	}
	s := lib.accounts
	now := time.Now()
	failKey := "spell:" + strings.ToLower(user.Name)
	s.mu.Lock()
	if f := s.fails[failKey]; f != nil && now.Before(f.until) {
		s.mu.Unlock()
		writeJSON(w, 429, map[string]string{"error": "念错太多次了，请 " + itoa(int64(time.Until(f.until).Minutes())+1) + " 分钟后再试"})
		return
	}
	s.pruneSpellsLocked(now.Unix())
	var sp *spell
	for _, c := range spellCandidates(body.Text) {
		if sp = s.Spells[c]; sp != nil {
			break
		}
	}
	if sp == nil {
		f := s.fails[failKey]
		if f == nil || !f.until.IsZero() && now.After(f.until) {
			f = &failure{}
			s.fails[failKey] = f
		}
		if f.count++; f.count >= maxSpellFails {
			f.until, f.count = now.Add(spellFailLock), 0
		}
		s.mu.Unlock()
		writeJSON(w, 404, map[string]string{"error": "咒语不对，或者已经过期了（咒语 7 天内有效）"})
		return
	}
	key := sp.Key
	s.mu.Unlock()

	// 找到素材，并且念咒语的人要能看到它
	lib.mu.RLock()
	var found *Item
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if bindKey(item) == key {
				found = item
				break
			}
		}
	}
	vis := lib.visibilityFor(r)
	visible := found != nil && vis.allows(lib, found)
	var id, title string
	if found != nil {
		id, title = found.ID, found.Title
	}
	lib.mu.RUnlock()
	if found == nil {
		writeJSON(w, 404, map[string]string{"error": "咒语对应的素材已经不在素材库里了"})
		return
	}
	if !visible {
		writeJSON(w, 403, map[string]string{"error": "这个账号看不到这个素材，咒语对它不起作用"})
		return
	}
	until := now.Add(unlockTTL).Unix()
	if err := s.update(user.Name, func(a *account) error {
		if a.Unlocks == nil {
			a.Unlocks = map[string]int64{}
		}
		a.Unlocks[key] = until
		return nil
	}); err != nil {
		writeJSON(w, 500, map[string]string{"error": "保存失败：" + err.Error()})
		return
	}
	s.mu.Lock()
	delete(s.fails, failKey)
	s.mu.Unlock()
	lib.note(r, "spell", "念对了魔法咒语，解锁「"+title+"」的下载")
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "title": title, "until": until, "already": user.can(permDownload)})
}

var errNoDownload = errors.New("这个账号没有「下载原文件」权限：可以找有权限的成员要这个素材的魔法咒语")
