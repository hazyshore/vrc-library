package main

// 内置的共通素体表。author 是作者在商品页或公告里写明的，默认开启；third 是第三方整理的，
// 没有逐个核对作者原文，默认关闭，在「设置 → 适配识别」里按组打开。
//
// 来源：
//   - 第三方：アバターカタログ https://avatar-catalog.com/base-body 、はーもんど的整理 https://note.com/halmond/n/n9c1c55a0d76f
//   - 没有收录：两边说法冲突的。Karin、Rusk、Mint、Milk 被目录算成一组，整理文章写明不是官方共通素体；
//     Renard 同时出现在 Lime、Rusk、LSbody 三组里。
//
// 名字用「/」分开几种写法。素材库里没有的模型不起作用，所以这里可以列得全一点。
// 改 id 会丢掉用户的开关设置；size 只填作者公布的值。

const (
	bodySourceAuthor = "author"
	bodySourceThird  = "third"
)

type builtinBodyGroup struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Members string `json:"members"` // 和设置里的表同样的写法：模型 | 模型=大小
	Note    string `json:"note,omitempty"`
}

var builtinBodyGroups = []builtinBodyGroup{
	{ID: "milfy", Name: "Milfy", Source: bodySourceAuthor, Members: "Milfy/ミルフィ | Eku/エク", Note: "只共用身体部分，作者写明可以缩小部分身体"},
	{ID: "mizuki", Name: "瑞希", Source: bodySourceAuthor, Members: "Mizuki/瑞希=1 | Rurune/ルルネ=0.95 | Kaguya/輝夜=0.8075", Note: "瑞希的衣服穿到 ルルネ 时，脖子再放大到 ×1.01"},
	{ID: "amatousagi", Name: "あまとうさぎ", Source: bodySourceAuthor, Members: "Salt/ソルト=1 | Plum/プラム=1 | Chocolat/ショコラ=0.9512 | Chiffon/シフォン=0.9512 | Lime/ライム=1.061",
		Note: "Salt 追加了形态键并调整了膝盖骨骼；作者不保证非对应衣装能穿"},

	{ID: "marubody", Name: "MARUBODY", Source: bodySourceThird, Members: "Munkki/むんき | Nenmir/ネミア | Ohkami Laran/大神ララン | peteinii/ペティニィ | Lian Lian/恋恋 | メロトロン | レティニア | キルサイク | Yena | Lise | Lucifer",
		Note: "1.0 和 2.0 的兼容情况不同，各作者的物理设置也不一样"},
	{ID: "plushead", Name: "+Head", Source: bodySourceThird, Members: "Alué/アルエ | KALNE/カルネ | Rwerutu/ルェルツ | Galuppi/ガルッピ | Bamessa/バメッサ | Axel/アクセルくん | Kupka/クプカ | Togano/トガノ | Xiaolei/シャオレイくん | Toah/トア | Ryuon/リュオン | Shizune/雫峰 | Maro/マロ | Andrew/アンドリュー | Orion/オリオン | Procyo/プロキオ | Enshika/エンシカ | Lumiere/ルミエール | Shu/シュウ | Naffal/ナファル | Meteo/メテオ | Rikka/六華 | Reme/レーメ | Roven/ロヴェン | Noir/ノアール | Uran/憂蘭 | Nanari/ナナリ | Shijin/紫迅 | Emil/エミル | Natora/ナトラ | Kyle/カイル | Setsuna/瀬縁 | Baker/ベイカー | Shinone/シノネ | Hakuto/珀兎 | Mayvill/メイヴィル | Zoe/ゾイ | Lux/ルクス | Ornis/オルニス | Adonis/アドニス",
		Note: "男性素体为主"},
	{ID: "lsbody", Name: "LSbody", Source: bodySourceThird, Members: "Ritori/りとり | Mimino/みみの | Celeste/セレスト | IVLIS/イヴリス | Tokoko/とここ | Sphen/スフェン | Kikka/キッカ | Rigela/リゲラ | Kureha/くれは"},
	{ID: "mamefriends", Name: "まめふれんず", Source: bodySourceThird, Members: "Kipfel/キプフェル | Mamehinata/まめひなた | みみのこ | siska/ししゅか | イサナイ・ヌク | LilLeo/リルレオ | Uzuruha/ウズルハ | clonka/クロンカ | Mitsumame/みつまめ | NoraFirika/ノラフィリカ | IO Dragonewt/イオ・ドラゴニュート | Ricorine/リコリネ | ortwa/オルトア | UltharA/ウルタラ | Yilnel/イルネル | NoraMiaree/ノラミアリィ"},
	{ID: "bodyset2", Name: "bodyset2", Source: bodySourceThird, Members: "Nemo | Svaltrilya/スヴァルトリリヤ | Wolfram | Muon/ミュオン | Nio | Rono | Feilong/フェイロン | Warabi | Selenium/セレニウム | Maon | Shery | Naya/鳴耶 | NO.3 | 水鏡祈 | 鬼山燈 | 鬼谷晶"},
	{ID: "solciel", Name: "Solciel", Source: bodySourceThird, Members: "LENON/レノン | MEROL/メロル | NOI/ノイ | なつひ | RIRUKU/リルク | SYUUKA/シュウカ | Ramiel/ラミエル", Note: "可以用形态键切换男女体型"},
	{ID: "xiaomao3", Name: "シャオマオ3", Source: bodySourceThird, Members: "Viamelt | KAWAII VALKYRIE | シャオマオ3 | TONICA | Lyukoko", Note: "每个模型的素体大小不一样"},
	{ID: "aabody", Name: "AABody", Source: bodySourceThird, Members: "AKASHA | Soraneko | Tsumige"},
	{ID: "andst", Name: "and ST", Source: bodySourceThird, Members: "一色ひより | 増花あお"},
	{ID: "inaba", Name: "INABA", Source: bodySourceThird, Members: "INABA | Kosame | Shiina | Lilith"},
	{ID: "kohaku", Name: "Kohaku", Source: bodySourceThird, Members: "Kohaku | Yawl"},
	{ID: "lifa", Name: "Lifa", Source: bodySourceThird, Members: "Lifa | Luna-Lit"},
	{ID: "platinum", Name: "Platinum", Source: bodySourceThird, Members: "Nayu | Platinum | Honoka"},
	{ID: "sephira", Name: "Sephira", Source: bodySourceThird, Members: "ASH | Sephira"},
	{ID: "limilia", Name: "LIMILIA", Source: bodySourceThird, Members: "ERUQYUNA2 | LIMILIA"},
	{ID: "soraha", Name: "Soraha", Source: bodySourceThird, Members: "Soraha/ソラハ | Tsubomi"},
	{ID: "hibiki", Name: "Hibiki", Source: bodySourceThird, Members: "Sion | S.laiahTel | Hibiki | Roa"},
}
