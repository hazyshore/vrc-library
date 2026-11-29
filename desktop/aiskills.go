package main

// AI 改模的技能（skill）：遇到某类任务该按什么步骤做、调哪些工具、哪里容易踩坑、做完怎么检查。
//   - 程序带一组（desktop/skills/*.md），用户也可以在数据目录的 skills\ 里放自己的 .md；同名的以用户的为准。
//   - 每篇开头是 --- 包起来的几行：name（英文短名）、title（标题）、when（什么时候用），下面是正文。
//   - 系统提示里只列每篇的一行简介；AI 用 load_skill 读全文，不把所有说明都塞进每次对话。
//   - 插件资料卡（0.148.25）：开头写 kind: card 和 packages: 包名（逗号分隔，装了其中任何一个就算）。
//     卡片是某个插件的用法和坑，只有当前工程装了对应的包才列进系统提示；技能是按任务写的做法，总是列出。

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

//go:embed skills/*.md
var builtinSkills embed.FS

type aiSkill struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	When     string   `json:"when"`
	Source   string   `json:"source"`             // builtin | user
	Kind     string   `json:"kind,omitempty"`     // 空 = 技能；card = 插件资料卡
	Packages []string `json:"packages,omitempty"` // 资料卡对应的包名
	body     string
}

// aiSkillsDir：用户自己的技能放在这里（main 里按数据目录设）
var aiSkillsDir string

var skillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// parseSkill：读开头的 --- 块。缺 name 时用文件名。
func parseSkill(file, text string) (aiSkill, bool) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	s := aiSkill{Name: strings.ToLower(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)))}
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end >= 0 {
			for _, line := range strings.Split(text[4:4+end], "\n") {
				key, value, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				value = strings.TrimSpace(value)
				switch strings.TrimSpace(key) {
				case "name":
					s.Name = strings.ToLower(value)
				case "title":
					s.Title = value
				case "when":
					s.When = value
				case "kind":
					if strings.ToLower(value) == "card" {
						s.Kind = "card"
					}
				case "packages":
					for _, p := range strings.Split(value, ",") {
						if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
							s.Packages = append(s.Packages, p)
						}
					}
				}
			}
			text = strings.TrimLeft(text[4+end+4:], "\n")
		}
	}
	s.body = strings.TrimSpace(text)
	if !skillName.MatchString(s.Name) || s.body == "" {
		return s, false
	}
	if s.Title == "" {
		s.Title = s.Name
	}
	return s, true
}

// loadSkills：程序带的 + 用户的（同名以用户的为准），按名字排好。
func loadSkills() []aiSkill {
	byName := map[string]aiSkill{}
	entries, _ := fs.ReadDir(builtinSkills, "skills")
	for _, e := range entries {
		data, err := builtinSkills.ReadFile("skills/" + e.Name())
		if err != nil {
			continue
		}
		if s, ok := parseSkill(e.Name(), string(data)); ok {
			s.Source = "builtin"
			byName[s.Name] = s
		}
	}
	if aiSkillsDir != "" {
		files, _ := filepath.Glob(filepath.Join(aiSkillsDir, "*.md"))
		for _, f := range files {
			info, err := os.Stat(f)
			if err != nil || info.Size() > 64<<10 {
				continue
			}
			data, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			if s, ok := parseSkill(f, string(data)); ok {
				s.Source = "user"
				byName[s.Name] = s
			}
		}
	}
	out := make([]aiSkill, 0, len(byName))
	for _, s := range byName {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// skillIndex：放进系统提示的技能目录。installed 是当前工程装了的包（nil = 不知道，资料卡全列）
func skillIndex(installed map[string]bool) string {
	skills := loadSkills()
	if len(skills) == 0 {
		return ""
	}
	line := func(b *strings.Builder, s aiSkill) {
		b.WriteString("- " + s.Name + "：" + s.Title)
		if s.When != "" {
			b.WriteString("（" + s.When + "）")
		}
		b.WriteString("\n")
	}
	var b, cards strings.Builder
	b.WriteString("\n技能：下面每篇是一类改模任务的做法（步骤、该用的工具、容易踩的坑、怎么检查）。任务对得上时，先用 load_skill 读那一篇再动手，照着做；对不上的不用读。\n")
	for _, s := range skills {
		if s.Kind != "card" {
			line(&b, s)
		} else if cardInstalled(s, installed) {
			line(&cards, s)
		}
	}
	if cards.Len() > 0 {
		b.WriteString("\n插件资料卡：这个工程装了下面这些插件。要用到、或者要判断该用哪个插件时，用 load_skill 读它的卡片（用法、设置、和别的插件怎么配合、常见坑）。\n")
		b.WriteString(cards.String())
	}
	return b.String()
}

// cardInstalled：资料卡对应的包这个工程装了没有（不知道装了什么时都算）
func cardInstalled(s aiSkill, installed map[string]bool) bool {
	if installed == nil || len(s.Packages) == 0 {
		return true
	}
	for _, p := range s.Packages {
		if installed[p] {
			return true
		}
	}
	return false
}

// projectPackages：工程装了哪些包：vpm-manifest.json 的 dependencies / locked、manifest.json 的 dependencies、Packages 里的文件夹
func projectPackages(project string) map[string]bool {
	out := map[string]bool{}
	read := func(file string, keys ...string) {
		data, err := os.ReadFile(filepath.Join(project, "Packages", file))
		if err != nil {
			return
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(data, &m) != nil {
			return
		}
		for _, k := range keys {
			var deps map[string]json.RawMessage
			if json.Unmarshal(m[k], &deps) == nil {
				for name := range deps {
					out[strings.ToLower(name)] = true
				}
			}
		}
	}
	read("vpm-manifest.json", "dependencies", "locked")
	read("manifest.json", "dependencies")
	if entries, err := os.ReadDir(filepath.Join(project, "Packages")); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				out[strings.ToLower(e.Name())] = true
			}
		}
	}
	return out
}

func readSkill(name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, s := range loadSkills() {
		if s.Name == name {
			return "# " + s.Title + "\n\n" + s.body, nil
		}
	}
	var names []string
	for _, s := range loadSkills() {
		names = append(names, s.Name)
	}
	return "", errors.New("没有这个技能，有的是：" + strings.Join(names, "、"))
}

// openSkillsDir：在资源管理器里打开用户技能文件夹（没有就建一个，顺便放一篇说明）
func openSkillsDir() error {
	if aiSkillsDir == "" {
		return errors.New("没有数据目录")
	}
	if err := os.MkdirAll(aiSkillsDir, 0o755); err != nil {
		return err
	}
	readme := filepath.Join(aiSkillsDir, "说明.txt")
	if _, err := os.Stat(readme); err != nil {
		_ = os.WriteFile(readme, []byte(skillReadme), 0o644)
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe "` + aiSkillsDir + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

const skillReadme = "这里放你自己的 AI 改模技能，每篇一个 .md 文件（UTF-8）。\r\n" +
	"开头写：\r\n" +
	"---\r\n" +
	"name: my-avatar（英文小写、数字、短横线）\r\n" +
	"title: 我的素体改模习惯\r\n" +
	"when: 改 Manuka 的时候\r\n" +
	"（插件资料卡另外写两行：kind: card，packages: 包名，只在工程装了这个包时列给 AI）\r\n" +
	"---\r\n" +
	"下面写正文：步骤、要用哪些工具、哪里容易出错、做完怎么检查。\r\n" +
	"和程序自带的技能同名时，用你这篇。改完不用重启，下次对话就生效。\r\n"
