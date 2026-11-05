package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 技能：程序带的 6 篇都能读；用户文件夹里同名的覆盖、新的加进来、格式不对的不要；系统提示只列目录；load_skill 读全文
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
	if strings.Join(names, ",") != "face,fix-errors,hair,outfit,performance,recolor" {
		t.Fatalf("程序带的技能：%v", names)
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
	if len(skills) != 7 || got["hair"].Source != "user" || got["hair"].Title != "我的头发做法" || got["manuka"].Title != "manuka" || got["outfit"].Source != "builtin" {
		t.Fatalf("用户的同名覆盖、新的加进来、坏的不要：%+v", skills)
	}
	prompt := aiProviderRuntime{}.system()
	if !strings.Contains(prompt, "- outfit：给模型穿衣服") || !strings.Contains(prompt, "- hair：我的头发做法（换头发）") || strings.Contains(prompt, "Setup Outfit") {
		t.Fatalf("系统提示只列目录：%s", prompt)
	}
	a := &desktopApp{dataDir: t.TempDir()}
	body, err := a.execTool(t.TempDir(), "load_skill", map[string]any{"name": " Outfit "})
	if err != nil || !strings.HasPrefix(body, "# 给模型穿衣服") || !strings.Contains(body, "Setup Outfit") {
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
