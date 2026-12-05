package main

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// 精简标题：卡片上只显示商品名，去掉促销、适配人数、FULL SET、商品号、装饰符号等。
// 只影响显示；文件名、搜索、排序仍用原名，详情里同时显示原名。
//   「✨OPEN SALE✨ 【PB】 🌴Beach Maid Cafe💗 【19Avatars】」→「Beach Maid Cafe」
//   「『16アバター対応』 Reverie 【3D衣装モデル】_ [FULL SET GIFT]」→「Reverie」

const (
	discountPercent = `\d{1,3}(?:\.\d+)?(?:\s*%?\s*[-~〜–]\s*\d{1,3}(?:\.\d+)?)?\s*%`
	discountLabel   = `(?:off\b(?:\s+sale\b)?|sale\b|割引)`
)

var (
	// 有折扣标记或 SALE 的黑五促销。单独的百分号可以是商品名的一部分。
	titleSale = regexp.MustCompile(`(?i)(?:\bblack[\s_-]+friday\b[\s:|]*` +
		`(?:` + discountPercent + `(?:\s*` + discountLabel + `)?|(?:(?:special|flash|limited(?:\s+time)?)\s+)?sale\b)` +
		`|\b` + discountPercent + `\s*` + discountLabel + `)(?:\s*!+)?`)
	// 明确标出的新增适配，例「[25Avatars] +SiuSiu [UPDATE]」。
	avatarUpdateSuffix = regexp.MustCompile(`(?i)\[\s*\d+\s*avatars?\s*\]\s*\+[\p{L}\p{N}_-]+\s*\[\s*update\s*\]\s*$`)
	// 括号对：内容整段判断是不是噪声
	bracketGroup = regexp.MustCompile(`【[^【】]*】|『[^『』]*』|「[^「」]*」|〔[^〔〕]*〕|〖[^〖〗]*〗|〘[^〘〙]*〙|〈[^〈〉]*〉|《[^《》]*》|\[[^\[\]]*\]|\([^()]*\)`)
	// 括号里出现这些就整段去掉
	noiseInBracket = regexp.MustCompile(`(?i)アバター|avatar|対応|full\s*set|full\s*pack|fullpack|gift|sale|セール|限定|発売|新作|3d\s*衣装|衣装モデル|3d\s*モデル|vrc|update|アップデート|ギミック|付き|^\s*id\s*\d+\s*$|^\s*\d{5,8}\s*$|^\s*[a-z]{1,3}\s*$|^\s*\d{1,2}\s*$`)
	// 括号外的噪声词
	noiseOutside = []*regexp.Regexp{
		regexp.MustCompile(`-\d{8}T\d{6}Z(-\d+)*`),                      // Google Drive 打包下载：-20251108T173323Z-1-001
		regexp.MustCompile(`(?i)\s+-\s+(コピー|副本|copy)(\s*\(\d+\))?\s*$`), // 复制出来的：「 - コピー」「 - 副本 (2)」
		regexp.MustCompile(`(?i)^copy\s+of\s+`),
		regexp.MustCompile(`(?i)\d{4}[./-]\d{1,2}[./-]\d{1,2}\s*(update\s*(ver(sion)?)?)?`),
		regexp.MustCompile(`(?i)\bupdate\s*ver(sion)?\b`),
		regexp.MustCompile(`(?i)\d+\s*(アバター|avatars?)\s*(対応)?`),
		regexp.MustCompile(`(?i)(?:(?:新作\s*)?発売(?:開始)?(?:\s*記念)?|(?:販売(?:開始|再開)?|リリース|オープン)記念|初日限定|(?:^|[\s|/])[\p{Han}\p{Hiragana}\p{Katakana}ー・]{1,24}記念)\s*(?:セール|sale\b)(?:\s*を)?\s*(?:開催中|実施中|開催|実施|中)?[!！]*`),
		regexp.MustCompile(`^\s*[\p{Katakana}ー]+(?:・[\p{Katakana}ー]+)+\s*セール(?:開催中|実施中|中)`), // 多模型促销前缀
		regexp.MustCompile(`(?i)\b(?:(?:open|big)\s*)?sale\b\s*!*|(?:(?:限定|ビッグ|big)\s*)?セール(?:を?(?:開催|実施))?中?\s*!*|\d*日間限定|三日間限定|期間限定|発売間近|新作`),
		regexp.MustCompile(`(?i)full\s*set|fullset|full\s*package|full\s*pack|fullpack|\bgift\b`),
		regexp.MustCompile(`(?i)\bid\s*\d{5,8}\b`),
		regexp.MustCompile(`^\s*\d{5,8}(\s|_|-|$)`), // 开头的商品号
		regexp.MustCompile(`(\s|_|-)\d{6,8}(\s|_|$)`),
	}
	strayBrackets = regexp.MustCompile(`[【】『』「」〔〕〖〗〘〙〈〉《》\[\]()]`)
	underscoreGap = regexp.MustCompile(`\s+_+\s*|\s*_+\s+`)
	spaces        = regexp.MustCompile(`\s{2,}`)
	edgeJunk      = " \t_-–—|/:：・~〜,、.。!！"
)

func cleanTitle(title string) string {
	s := norm.NFKC.String(title)
	s = stripSymbols(s)
	s = titleSale.ReplaceAllString(s, " ")
	s = avatarUpdateSuffix.ReplaceAllString(s, " ")

	// 括号整段：噪声去掉；其余先摘出来
	var kept []string
	s = bracketGroup.ReplaceAllStringFunc(s, func(group string) string {
		inner := strings.TrimSpace(group[len(firstRune(group)) : len(group)-len(lastRune(group))])
		if inner == "" || noiseInBracket.MatchString(inner) {
			return " "
		}
		kept = append(kept, group)
		return string(rune(0xE000 + len(kept) - 1)) // 私用区字符做占位，之后放回去
	})
	for _, re := range noiseOutside {
		s = re.ReplaceAllString(s, " ")
	}
	s = strayBrackets.ReplaceAllString(s, " ")

	outside := strings.TrimSpace(trimEdges(placeholders.ReplaceAllString(s, " ")))
	if outside == "" && len(kept) > 0 {
		// 括号外什么都不剩：用第一个非噪声括号里的内容当商品名
		g := kept[0]
		s = strings.TrimSpace(g[len(firstRune(g)) : len(g)-len(lastRune(g))])
	} else {
		s = placeholders.ReplaceAllStringFunc(s, func(m string) string {
			return kept[[]rune(m)[0]-0xE000]
		})
	}
	s = underscoreGap.ReplaceAllString(s, " ")
	s = spaces.ReplaceAllString(s, " ")
	s = trimEdges(s)
	if len([]rune(s)) < 2 {
		return title
	}
	return s
}

var placeholders = regexp.MustCompile(`[\x{E000}-\x{E0FF}]`)

// stripSymbols：去掉 emoji 和装饰符号（✨ ♡ ● ⚓ 🐾 等），换成空格。
func stripSymbols(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.Is(unicode.So, r), r == 0xFE0F, r == 0x200D, r >= 0x1F000:
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func trimEdges(s string) string { return strings.Trim(strings.TrimSpace(s), edgeJunk) }

func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}

func lastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return ""
	}
	return string(r[len(r)-1])
}
