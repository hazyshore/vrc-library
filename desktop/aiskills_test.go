package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 技能：程序带的技能和插件资料卡都能读；用户文件夹里同名的覆盖、新的加进来、格式不对的不要；系统提示只列目录；load_skill 读全文
func TestSkills(t *testing.T) {
	old := aiSkillsDir
	defer func() { aiSkillsDir = old }()
	aiSkillsDir = t.TempDir()
	skills := loadSkills()
	names := []string{}
	for _, s := range skills {
		names = append(names, s.Name)
		if s.Source != "builtin" || s.Title == "" || s.When == "" || len(s.body) < 200 {
			t.Fatalf("程序带的技能要有标题、用途和正文：%+v", s)
		}
	}
	builtin := len(skills)
	for _, want := range []string{"animator", "emote-pose", "face", "outfit", "performance", "physbone", "recolor", "toggles-menu", "card-aao", "card-modular-avatar", "card-poiyomi"} {
		if !strings.Contains(","+strings.Join(names, ",")+",", ","+want+",") {
			t.Fatalf("程序带的技能少了 %s：%v", want, names)
		}
	}
	cards := 0
	for _, s := range skills {
		if strings.HasPrefix(s.Name, "card-") {
			cards++
			if s.Kind != "card" || len(s.Packages) == 0 {
				t.Fatalf("资料卡要写 kind: card 和 packages：%+v", s)
			}
		}
	}
	os.WriteFile(filepath.Join(aiSkillsDir, "hair.md"), []byte("---\r\nname: hair\r\ntitle: 我的头发做法\r\nwhen: 换头发\r\n---\r\n先问我要哪款。\r\n"), 0o644)
	os.WriteFile(filepath.Join(aiSkillsDir, "Manuka.md"), []byte("Manuka 的衣服都用 MA。"), 0o644)
	os.WriteFile(filepath.Join(aiSkillsDir, "bad.md"), []byte("---\nname: Bad Name!\n---\nx"), 0o644)
	os.WriteFile(filepath.Join(aiSkillsDir, "empty.md"), []byte("---\nname: empty\n---\n"), 0o644)
	skills = loadSkills()
	got := map[string]aiSkill{}
	for _, s := range skills {
		got[s.Name] = s
	}
	if len(skills) != builtin+1 || got["hair"].Source != "user" || got["hair"].Title != "我的头发做法" || got["manuka"].Title != "manuka" || got["outfit"].Source != "builtin" {
		t.Fatalf("用户的同名覆盖、新的加进来、坏的不要：%+v", skills)
	}
	prompt := aiProviderRuntime{}.system()
	if !strings.Contains(prompt, "- outfit：给模型装配衣服、头发和配件") || !strings.Contains(prompt, "- hair：我的头发做法（换头发）") || strings.Contains(prompt, "Setup Outfit") {
		t.Fatalf("系统提示只列目录：%s", prompt)
	}
	a := &desktopApp{dataDir: t.TempDir()}
	body, err := a.execTool(t.TempDir(), "load_skill", map[string]any{"name": " Outfit "})
	if err != nil || !strings.HasPrefix(body, "# 给模型装配衣服、头发和配件") || !strings.Contains(body, "Setup Outfit") {
		t.Fatalf("load_skill 读全文：%v %.80s", err, body)
	}
	if _, err := a.execTool("", "load_skill", map[string]any{"name": "nope"}); err == nil || !strings.Contains(err.Error(), "outfit") {
		t.Fatalf("没有的技能要说有哪些：%v", err)
	}
	if classifyTool("load_skill", nil) != "auto" || !readOnlyCall("load_skill", nil) {
		t.Fatal("读技能自动执行，不算改动")
	}
}

// 修 T-Pose：自动执行；dry_run 只是看，不算改动（不触发自动检查）；真修算改动
func TestFixPoseTier(t *testing.T) {
	if classifyTool("vrc_avatar", map[string]any{"action": "fix_pose"}) != "auto" {
		t.Fatal("修 T-Pose 能撤销，自动执行")
	}
	if !readOnlyCall("vrc_avatar", map[string]any{"action": "info"}) || !readOnlyCall("vrc_avatar", map[string]any{"action": "fix_pose", "dry_run": true}) || readOnlyCall("vrc_avatar", map[string]any{"action": "fix_pose"}) {
		t.Fatal("只有真修才算改动")
	}
	if title, verb := toolTitle("vrc_avatar", map[string]any{"action": "fix_pose"}); title != "修复 T-Pose" || verb != "write" {
		t.Fatal(title, verb)
	}
}

// 资料卡：只列这个工程装了的插件；不知道装了什么时全列；技能总是列。工程的包从 vpm-manifest、manifest 和 Packages 文件夹读
func TestSkillCards(t *testing.T) {
	old := aiSkillsDir
	defer func() { aiSkillsDir = old }()
	aiSkillsDir = t.TempDir()
	only := skillIndex(map[string]bool{"nadena.dev.modular-avatar": true})
	if !strings.Contains(only, "- card-modular-avatar：") || strings.Contains(only, "card-aao") || !strings.Contains(only, "- performance：") || !strings.Contains(only, "插件资料卡") {
		t.Fatalf("只列装了的卡片：%s", only)
	}
	if none := skillIndex(map[string]bool{}); strings.Contains(none, "插件资料卡") || !strings.Contains(none, "- outfit：") {
		t.Fatalf("一个都没装时不列卡片：%s", none)
	}
	if all := skillIndex(nil); !strings.Contains(all, "card-aao") {
		t.Fatal("不知道装了什么时全列")
	}
	if txt, err := readSkill("card-aao"); err != nil || !strings.Contains(txt, "Trace And Optimize") {
		t.Fatalf("没装也能读卡片：%v", err)
	}
	project := t.TempDir()
	os.MkdirAll(filepath.Join(project, "Packages", "com.local.thing"), 0o755)
	os.WriteFile(filepath.Join(project, "Packages", "vpm-manifest.json"), []byte(`{"dependencies":{"com.anatawa12.avatar-optimizer":{"version":"1.9.21"}},"locked":{"nadena.dev.ndmf":{"version":"1.14.8"}}}`), 0o644)
	os.WriteFile(filepath.Join(project, "Packages", "manifest.json"), []byte(`{"dependencies":{"com.unity.timeline":"1.7.6"}}`), 0o644)
	got := projectPackages(project)
	for _, want := range []string{"com.anatawa12.avatar-optimizer", "nadena.dev.ndmf", "com.unity.timeline", "com.local.thing"} {
		if !got[want] {
			t.Fatalf("工程的包少了 %s：%v", want, got)
		}
	}
}
