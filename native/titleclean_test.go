package main

import "testing"

func TestCleanTitle(t *testing.T) {
	cases := map[string]string{
		"『16アバター対応』 Reverie 【3D衣装モデル】_ [FULL SET GIFT]":               "Reverie",
		"FULLSET] LV.17 Sera_Yura ⚓ (ID 8786891)":                     "LV.17 Sera_Yura",
		"【18 avatars】 🌊STRYDE":                                        "STRYDE",
		"● 『VRC衣装』 Micro_Bikini ●":                                    "Micro_Bikini",
		"✨OPEN SALE✨ 【PB】 🌴Beach Maid Cafe💗 【19Avatars】":              "Beach Maid Cafe",
		"FULLSET] Somi (ID 8719679)":                                  "Somi",
		"♥ 【22アバター対応】 Fallen_Servant（ビッグセール中）":                        "Fallen_Servant",
		"【Vapeギミック付】FOREVER YOUNG 【VRChat】Full Set":                   "FOREVER YOUNG",
		"【GIFT】 _Midnight Reverie [FULLSET] 2026.08.15 update ver":    "Midnight Reverie",
		"🐰LapineMinuit🐰 - 8745903 _ Full Set":                         "LapineMinuit",
		"💙三日間限定💙BIGセール!『Angelic Day』23アバター対応":                         "Angelic Day",
		"4007888 【49アバター対応】Re旧型スクール水着":                                "Re旧型スクール水着",
		"✨セール中✨ PUNK Nomad Street【19アバター対応】FULLSET":                   "PUNK Nomad Street",
		"⛩ Midnight Hug ⛩ 【髪型付き衣装 _ 17アバター対応】":                        "Midnight Hug",
		"7547699 Midnight Hug":                                        "Midnight Hug",
		"【♡Late Morning♡】 【22 avatars】 (✿Full Package✿ [22 avatars])": "Late Morning",
		"✨セール中✨ Meow Signal【19アバター対応】 💜(Full set)":                    "Meow Signal",
		"⭐発売記念セール開催中⭐ Foxfire Grace 『22アバター対応』":                       "Foxfire Grace",
		"⭐初日限定セール開催中⭐ Foxfire Grace 『22アバター対応』":                       "Foxfire Grace",
		"FrostyFlora 『22アバター対応』⭐販売開始記念セール⭐":                           "FrostyFlora",
		"販売開始記念 セールを実施中！ 〖複数アバター対応〗 Foxglove":                         "Foxglove",
		"Summer Cape ⭐リリース記念 SALE 開催中⭐":                               "Summer Cape",
		"DEEP CHIC ( ディープシック)-20251108T173323Z-1-001":                 "DEEP CHIC ( ディープシック)",
		"Bori_09-20250301T020304Z-001":                                "Bori_09",
		"Simple Hoodie - コピー":                                         "Simple Hoodie",
		"Simple Hoodie - 副本 (2)":                                      "Simple Hoodie",
		"Flex_Over DL (1)":                                            "Flex_Over DL",
		// 本来就干净的保持不变
		"YururiHalfTwintail_v1.1":               "YururiHalfTwintail_v1.1",
		"Manuka Airy Ribbon(V1.0)":              "Manuka Airy Ribbon(V1.0)",
		"hamanosis_Kiwami_Bob_Hair_Shinra_V1.1": "hamanosis_Kiwami_Bob_Hair_Shinra_V1.1",
		"Coy_hair":                              "Coy_hair",
		"Daily Air":                             "Daily Air",
		"Wholesale Grace":                       "Wholesale Grace",
		// 全是噪声时保留原名
		"【FULL SET】": "【FULL SET】",
	}
	for in, want := range cases {
		if got := cleanTitle(in); got != want {
			t.Errorf("%q\n  得到 %q\n  期望 %q", in, got, want)
		}
	}
}

func TestCleanTitleSaleLabels(t *testing.T) {
	cases := map[string]string{
		"✨新作発売セール中✨VaV【16アバター対応】":                                            "VaV",
		"VaV ✨発売セール開催中✨":                                                     "VaV",
		"発売日のジャケット":                                                          "発売日のジャケット",
		"✨30%OFF SALE✨ Marsh Chord【15アバター対応】":                                "Marsh Chord",
		"✨ソルト記念セール中✨🌙🐇お月見バニー🐇🌙18アバター対応":                                      "お月見バニー",
		"✨ソルトちゆ記念セール中✨🌙🐇お月見バニー🐇🌙18アバター対応":                                    "お月見バニー",
		"✨ソルト・マヌカセール中✨🌙🐇お月見バニー🐇🌙18アバター対応":                                    "お月見バニー",
		"【Black Friday 50%】DRIFTER 『15アバター対応』":                               "DRIFTER",
		"〖Black Friday 50%〗DRIFTER『15アバター対応』":                                "DRIFTER",
		"🖤BLACK FRIDAY 82%OFF🖤衣装4種フルパック限定セール":                                "衣装4種フルパック",
		"🖤 BLACK FRIDAY SPECIAL SALE 🖤🌸Foxia 🌸 [25Avatars] +SiuSiu [UPDATE]": "Foxia",
		"【５０％ ＯＦＦ】 Party Knit (Color Pack)":                                  "Party Knit (Color Pack)",
		"【BLACK FRIDAY 50% OFF SALE!!!】 DRIFTER":                             "DRIFTER",

		"【30%OFF!】Marsh Chord":              "Marsh Chord",
		"⚡ 期間限定｜50% OFF ⚡DRIFTER『15アバター対応』": "DRIFTER",
		"Moon Cape — 60～70%OFF":             "Moon Cape",
		"Moon Cape — 60%–70% OFF":           "Moon Cape",
		"Black Friday Jacket":               "Black Friday Jacket",
		"Low_Battery 0%":                    "Low_Battery 0%",
		"100% Cotton Hoodie":                "100% Cotton Hoodie",
		"Jacket + Scarf [UPDATE]":           "Jacket + Scarf",
		"Jacket [25Avatars] +Scarf":         "Jacket +Scarf",
		"記念ジャケット 限定カラー":                     "記念ジャケット 限定カラー",
		"【Black Friday 50%】":                "【Black Friday 50%】",
	}
	for in, want := range cases {
		if got := cleanTitle(in); got != want {
			t.Errorf("%q\n  得到 %q\n  期望 %q", in, got, want)
		}
	}
}

func TestBoothDisplayTitle(t *testing.T) {
	const raw = "⭐発売記念セール開催中⭐ Foxfire Grace 『22アバター対応』"
	item := &Item{Title: "FoxfireGrace_v1.0", Booth: "9101675"}
	lib := &library{boothCache: map[string]*boothInfo{item.Booth: {Name: raw}}}
	view := lib.view(item)
	if view.Title != item.Title || view.BoothName != raw || view.BoothDisplay != "Foxfire Grace" {
		t.Fatalf("local = %q, shop = %q, concise shop = %q", view.Title, view.BoothName, view.BoothDisplay)
	}
}
