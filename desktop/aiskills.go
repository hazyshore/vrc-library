package main

// AI 改模的技能（skill）：遇到某类任务该按什么步骤做、调哪些工具、哪里容易踩坑、做完怎么检查。
//   - 程序带一组（desktop/skills/*.md），用户也可以在数据目录的 skills\ 里放自己的 .md；同名的以用户的为准。
//   - 每篇开头是 --- 包起来的几行：name（英文短名）、title（标题）、when（什么时候用），下面是正文。
//   - 系统提示里只列每篇的一行简介；AI 用 load_skill 读全文，不把所有说明都塞进每次对话。

import (
	"embed"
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
	Name   string `json:"name"`
	Title  string `json:"title"`
	When   string `json:"when"`
	Source string `json:"source"` // builtin | user
	body   string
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

// skillIndex：放进系统提示的技能目录
func skillIndex() string {
	skills := loadSkills()
	if len(skills) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n技能：下面每篇是一类改模任务的做法（步骤、该用的工具、容易踩的坑、怎么检查）。任务对得上时，先用 load_skill 读那一篇再动手，照着做；对不上的不用读。\n")
	for _, s := range skills {
		b.WriteString("- " + s.Name + "：" + s.Title)
		if s.When != "" {
			b.WriteString("（" + s.When + "）")
		}
		b.WriteString("\n")
	}
	return b.String()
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
	"---\r\n" +
	"下面写正文：步骤、要用哪些工具、哪里容易出错、做完怎么检查。\r\n" +
	"和程序自带的技能同名时，用你这篇。改完不用重启，下次对话就生效。\r\n"
