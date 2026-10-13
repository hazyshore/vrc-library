package main

import "testing"

func TestItemCategory(t *testing.T) {
	lib := &library{singleRoot: 0, singleDir: "单模型适配 Single"}
	cases := []struct {
		dir, category, model string
	}{
		{"单模型适配 Single/Airi/衣服 Clothes", "衣服 Clothes", "Airi"},
		{"单模型适配 Single/Airi/贴图 Texture/眼睛", "贴图 Texture", "Airi"},
		{"单模型适配 Single/💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ", "本体", "💘 Travel Pillow Yoka 💘 by アバターショップ コトブキヤ"},
		{"着色器 Shader/【liltoon】Poiyomiで良いとは", "着色器 Shader", ""},
		{"多模型适配衣服 FullSet/睡衣", "多模型适配衣服 FullSet", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		category, model := lib.itemCategory(&Item{Root: 0, Dir: c.dir})
		if category != c.category || model != c.model {
			t.Errorf("%q → %q / %q，期望 %q / %q", c.dir, category, model, c.category, c.model)
		}
	}
}
