package productfolder

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

var versionTail = regexp.MustCompile(`(?i)[ _.-]+v(?:er)?[ ._-]*[0-9]+(?:[._-][0-9]+)*$`)

func words(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

var models = func() map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(AvatarAliases, "\n") {
		names := strings.Split(line, "|")
		for _, name := range names {
			m[strings.ToLower(strings.TrimSpace(name))] = strings.TrimSpace(names[0])
		}
	}
	return m
}()

func companion(name string) bool {
	for _, word := range words(name) {
		switch word {
		case "material", "materials", "texture", "textures", "psd", "common", "shared", "材质", "贴图", "共通", "マテリアル", "テクスチャ":
			return true
		}
	}
	return false
}
func ComponentDir(name string) bool { return models[strings.ToLower(name)] != "" || companion(name) }

// Match requires a common product title across distinct model editions. Unrelated
// archives in a category veto grouping, even when two other entries do match.
func Match(entries []string) bool {
	if len(entries) < 2 {
		return false
	}
	family := ""
	variants := map[string]bool{}
	hasCompanion := false
	var rest []string
	for _, entry := range entries {
		base := path.Base(entry)
		stem := versionTail.ReplaceAllString(strings.TrimSuffix(base, path.Ext(base)), "")
		parts := words(stem)
		if len(parts) == 0 {
			return false
		}
		model := models[parts[0]]
		if model != "" {
			parts = parts[1:]
		} else if model = models[parts[len(parts)-1]]; model != "" {
			parts = parts[:len(parts)-1]
		} else {
			model = models[strings.ToLower(path.Base(path.Dir(entry)))]
		}
		key := strings.Join(parts, " ")
		if model == "" {
			rest = append(rest, stem)
			continue
		}
		if key == "" {
			key = "<model>"
		}
		if family != "" && key != family {
			return false
		}
		family = key
		variants[model] = true
	}
	if family == "" {
		return false
	}
	for _, stem := range rest {
		normalized := " " + strings.Join(words(stem), " ") + " "
		if companion(stem) && (len(words(stem)) == 1 || strings.Contains(normalized, " "+family+" ")) {
			hasCompanion = true
			continue
		}
		if !strings.Contains(normalized, " "+family+" ") {
			return false
		}
	}
	return len(variants) >= 2 || len(variants) == 1 && hasCompanion
}
