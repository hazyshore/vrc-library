package main

// Project 窗口的「素材来源」：素材库比对出工程里哪些 GUID 属于哪个素材，桌面版写到工程的
// Library/VrcLibrary/sources.json，Unity 插件读它（WorkspaceInsights.cs）。凭证只留在桌面版，插件不连素材库。
// 打开改模信息的素材清单时写一次；Unity 开着工程时后台每 10 分钟更新一次。

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

const sourcesMaxAge = 10 * time.Minute

type sourceItem struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Booth string   `json:"booth,omitempty"`
	GUIDs []string `json:"guids"`
}

func sourcesPath(project string) string { return filepath.Join(filepath.Dir(modinfoPath(project)), "sources.json") }

// writeSources：out 是素材库比对的返回。旧版素材库没有 links、工程还没装过插件（没有 Library/VrcLibrary）时什么都不写。
func writeSources(project, base string, out map[string]any) {
	links, ok := out["links"].(map[string]any)
	items, _ := out["items"].([]any)
	if _, err := os.Stat(filepath.Dir(sourcesPath(project))); !ok || err != nil {
		return
	}
	rows := []sourceItem{}
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		id, _ := item["id"].(string)
		guids, _ := links[id].([]any)
		if id == "" || len(guids) == 0 {
			continue
		}
		row := sourceItem{ID: id}
		row.Title, _ = item["boothName"].(string)
		if row.Title == "" {
			row.Title, _ = item["title"].(string)
		}
		row.Booth, _ = item["booth"].(string)
		for _, g := range guids {
			if s, _ := g.(string); s != "" {
				row.GUIDs = append(row.GUIDs, s)
			}
		}
		rows = append(rows, row)
	}
	data, err := json.Marshal(map[string]any{"server": base, "time": time.Now().Unix(), "items": rows})
	if err != nil {
		return
	}
	tmp := sourcesPath(project) + ".tmp" // 先写临时文件再改名，插件不会读到一半
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, sourcesPath(project))
	}
}

func (a *desktopApp) refreshSources(ctx context.Context, project string) {
	base, cred := a.pickCred()
	if cred == nil {
		return
	}
	res, imports, assets, err := a.postMatch(ctx, project, base, cred)
	if err != nil {
		return
	}
	defer res.Body.Close()
	var out map[string]any
	if res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&out) == nil {
		filterProjectMatches(out, assets, imports)
		writeSources(project, base, out)
	}
}

func openProjectsNeedingSources() []string {
	data, err := os.ReadFile(vccSettingsPath())
	if err != nil {
		return nil
	}
	var settings struct {
		UserProjects []string `json:"userProjects"`
	}
	_ = json.Unmarshal(data, &settings)
	out := []string{}
	for _, project := range settings.UserProjects {
		if info, err := os.Stat(sourcesPath(project)); err == nil && time.Since(info.ModTime()) < sourcesMaxAge {
			continue
		}
		if unityHasProjectOpen(project) {
			out = append(out, project)
		}
	}
	return out
}

func (a *desktopApp) sourcesLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
		for _, project := range openProjectsNeedingSources() {
			a.refreshSources(ctx, project)
		}
	}
}
