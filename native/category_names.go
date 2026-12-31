package main

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// 模板目录名会持久化到磁盘。保留历史名称作为标识，新建时只允许使用表内的名称。
// 每个条目按英语、日语排列。未列出的通用名称（Blender、SDK 等）保持原样。
//
//go:embed category_names.json
var categoryNamesJSON []byte

type categoryIdentity struct {
	key  string
	lang string
}

var categoryNames, categoryIDs = loadCategoryNames()

func loadCategoryNames() (map[string][2]string, map[string]categoryIdentity) {
	var names map[string][2]string
	if err := json.Unmarshal(categoryNamesJSON, &names); err != nil {
		panic(err)
	}
	ids := make(map[string]categoryIdentity)
	for key, pair := range names {
		for i, name := range []string{key, pair[0], pair[1]} {
			if err := validFolderName(name); err != nil {
				panic("无效的模板目录名：" + name)
			}
			n := strings.ToLower(name)
			if old, ok := ids[n]; ok {
				if old.key != key {
					panic("模板目录名重复：" + name)
				}
				continue
			}
			ids[n] = categoryIdentity{key, []string{"zh-CN", "en-US", "ja-JP"}[i]}
		}
	}
	return names, ids
}

func identifyCategory(name string) categoryIdentity {
	if id, ok := categoryIDs[strings.ToLower(name)]; ok {
		return id
	}
	return categoryIdentity{key: name}
}

func categoryName(key, lang string) string {
	if pair, ok := categoryNames[key]; ok {
		switch lang {
		case "en-US":
			return pair[0]
		case "ja-JP":
			return pair[1]
		}
	}
	return key
}

// 优先沿用当前语言同名目录，其次复用其他语言的已有目录。自定义名字不参与映射。
func existingCategory(wanted string, dirs map[string]bool) string {
	if dirs[wanted] {
		return wanted
	}
	key := identifyCategory(wanted).key
	if pair, ok := categoryNames[key]; ok {
		for _, name := range []string{key, pair[0], pair[1]} {
			if dirs[name] {
				return name
			}
		}
	}
	return wanted
}
