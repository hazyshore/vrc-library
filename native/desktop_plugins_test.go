package main

import "testing"

func TestDesktopPluginCatalog(t *testing.T) {
	lib := &library{index: &Index{Items: []*Item{
		{ID: "avatar", Title: "A", Dir: "模型插件 AvatarPlugins/工具", Files: []FileEntry{{Name: "nested.7z"}}},
		{ID: "map", Title: "B", Dir: "地图插件 MapPlugins", Files: []FileEntry{{Name: "tool.unitypackage"}}},
		{ID: "world", Title: "C", Dir: "世界插件", Files: []FileEntry{{Name: "guide.pdf"}}},
		{ID: "clothes", Title: "D", Dir: "衣服", Files: []FileEntry{{Name: "model.zip"}}},
	}}}
	rows := lib.desktopPlugins(&account{Role: roleAdmin})
	if len(rows) != 3 || rows[0].Kind != "avatars" || !rows[0].CanImport || rows[1].Kind != "worlds" || !rows[1].CanImport || rows[2].CanImport {
		t.Fatalf("unexpected plugins: %+v", rows)
	}
	rows = lib.desktopPlugins(&account{Perms: map[string]bool{permDownload: false}})
	for _, row := range rows {
		if row.CanImport {
			t.Fatalf("unauthorized import: %+v", row)
		}
	}
}
