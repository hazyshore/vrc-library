package main

import (
	"path"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func matchText(row map[string]any, key string) string {
	s, _ := row[key].(string)
	return s
}

func productName(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// A GUID may have come from a shader, sample or other dependency bundled in the package.
// Look for the product name in the project's actual directory or file name as independent evidence.
func productPathMatches(file string, names []string) bool {
	_, rel, _ := strings.Cut(file, "/") // Assets or Packages
	rel = strings.TrimSuffix(rel, path.Ext(rel))
	for _, part := range strings.Split(rel, "/") {
		part = productName(part)
		switch part {
		case "assets", "packages", "editor", "prefab", "prefabs", "texture", "textures", "material", "materials",
			"animation", "animations", "avatar", "avatars", "shader", "shaders", "scripts", "model", "models",
			"unity", "vrchat", "hair", "body", "sample", "samples", "default", "controller", "matcap", "readme":
			continue
		}
		if utf8.RuneCountInString(part) < 3 || strings.IndexFunc(part, unicode.IsLetter) < 0 {
			continue
		}
		for _, name := range names {
			if strings.Contains(name, part) || utf8.RuneCountInString(name) >= 4 && strings.Contains(part, name) {
				return true
			}
		}
	}
	return false
}

func compiledAvatarRow(row map[string]any) bool {
	for _, field := range []string{"category", "dir", "base"} {
		for _, dir := range strings.FieldsFunc(strings.ToLower(matchText(row, field)), func(r rune) bool {
			return r == '/' || r == '\\' || unicode.IsSpace(r) || r == '(' || r == ')'
		}) {
			if dir == "vrca" || dir == "vrcw" {
				return true
			}
		}
	}
	files, _ := row["files"].([]any)
	compiled := false
	for _, raw := range files {
		file, _ := raw.(map[string]any)
		switch strings.ToLower(path.Ext(matchText(file, "n"))) {
		case ".vrca", ".vrcw":
			compiled = true
		case ".unitypackage", ".zip", ".rar", ".7z":
			return false
		}
	}
	return compiled
}

type productMatch struct {
	row      map[string]any
	guids    map[string]bool
	imported bool
}

// Keep the visible card, exported credits and Unity source labels on the same set of matches.
// Paths stay on this computer. GUIDs claimed by different corroborated products are ambiguous.
func filterProjectMatches(out map[string]any, assets projectAssets, imports []importRecord) {
	rows, _ := out["items"].([]any)
	links, hasLinks := out["links"].(map[string]any)
	groups := map[string]*productMatch{}
	owners := map[string]string{}
	keys := map[string]string{}
	history := map[string]bool{}
	for _, rec := range imports {
		history[rec.Item] = true
	}
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		id := matchText(row, "id")
		if id == "" || compiledAvatarRow(row) {
			continue
		}
		key := "id:" + id
		if booth := matchText(row, "booth"); booth != "" {
			key = "booth:" + booth
		}
		keys[id] = key
		group := groups[key]
		if group == nil {
			// The server orders copies by hit count. Keep its best visible copy as the card target.
			group = &productMatch{row: row, guids: map[string]bool{}}
			groups[key] = group
		}
		imported, _ := row["imported"].(bool)
		group.imported = group.imported || imported || history[id]
		names := []string{productName(matchText(row, "title")), productName(matchText(row, "boothName"))}
		matched, _ := links[id].([]any)
		for _, rawGUID := range matched {
			g, _ := rawGUID.(string)
			if !productPathMatches(assets.paths[g], names) {
				continue
			}
			group.guids[g] = true
			if owner, seen := owners[g]; seen && owner != key {
				owners[g] = ""
			} else {
				owners[g] = key
			}
		}
	}
	result := []any{}
	sources := map[string]any{}
	for key, group := range groups {
		var guids []string
		for g := range group.guids {
			if owners[g] == key {
				guids = append(guids, g)
			}
		}
		if len(guids) < 2 && !group.imported {
			continue
		}
		sort.Strings(guids)
		row := group.row
		row["hits"], row["imported"] = len(guids), group.imported
		result = append(result, row)
		if len(guids) > 0 {
			values := make([]any, len(guids))
			for i, guid := range guids {
				values[i] = guid
			}
			sources[matchText(row, "id")] = values
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i].(map[string]any), result[j].(map[string]any)
		if a["hits"] != b["hits"] {
			return a["hits"].(int) > b["hits"].(int)
		}
		return matchText(a, "id") < matchText(b, "id")
	})
	for i, rec := range imports {
		if group := groups[keys[rec.Item]]; group != nil {
			imports[i].Item = matchText(group.row, "id")
		}
	}
	out["items"] = result
	if hasLinks {
		out["links"] = sources
	} else {
		out["missingMatchLinks"] = true
	}
}
