package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBodyScale(t *testing.T) {
	sizes := map[string]float64{}
	for _, m := range builtinBodyGroups[2].parsed().members {
		name, _, _ := strings.Cut(m.name, "/")
		sizes[name] = m.size
	}
	// 作者图上标的倍率
	for _, c := range []struct{ from, to, want string }{
		{"Chiffon", "Salt", "×1.051"}, {"Salt", "Chiffon", "×0.9512"}, {"Salt", "Lime", "×1.061"}, {"Lime", "Salt", "×0.9425"},
		{"Chiffon", "Lime", "×1.115"}, {"Lime", "Chocolat", "×0.8965"}, {"Salt", "Plum", "×1.000"}, {"Chocolat", "Chiffon", "×1.000"},
	} {
		if got := bodyScale(sizes[c.to], sizes[c.from]); got != c.want {
			t.Errorf("%s → %s：%s，应该是 %s", c.from, c.to, got, c.want)
		}
	}
	if bodyScale(0, 1) != "" {
		t.Error("不知道大小时不写倍率")
	}
}

func TestMizukiBodyScale(t *testing.T) {
	sizes := map[string]float64{}
	for _, m := range builtinBodyGroups[1].parsed().members {
		name, _, _ := strings.Cut(m.name, "/")
		sizes[name] = m.size
	}
	// 帕里素体对应表：行是衣服原本的模型，列是穿到的模型
	for _, c := range []struct{ from, to, want string }{
		{"Mizuki", "Rurune", "×0.95"}, {"Mizuki", "Kaguya", "×0.8075"}, {"Rurune", "Mizuki", "×1.053"},
		{"Rurune", "Kaguya", "×0.85"}, {"Kaguya", "Mizuki", "×1.238"}, {"Kaguya", "Rurune", "×1.176"},
	} {
		if got := bodyScale(sizes[c.to], sizes[c.from]); got != c.want {
			t.Errorf("%s → %s：%s，应该是 %s", c.from, c.to, got, c.want)
		}
	}
}

func TestBodyScaleTable(t *testing.T) {
	table := builtinBodyGroups[1].parsed().scaleTable()
	if table == nil || strings.Join(table.Names, ",") != "Mizuki,Rurune,Kaguya" {
		t.Fatalf("倍率表：%+v", table)
	}
	if table.Cells[1][0] != "×1.053" || table.Cells[0][2] != "×0.8075" || table.Cells[1][1] != "" {
		t.Fatalf("行是衣服原本的模型，列是穿到的模型，自己对自己留空：%+v", table.Cells)
	}
	if builtinBodyGroups[0].parsed().scaleTable() != nil {
		t.Fatal("没填大小的组没有表")
	}
}

func TestParseBodyGroups(t *testing.T) {
	groups := parseBodyGroups("# 注释\nA | x=1 | y=abc | z=-1 | !说明\n\n#B | p | q\nC | m\n")
	if len(groups) != 2 || groups[0].note != "说明" || groups[0].members[1].size != 0 || groups[0].members[2].size != 0 {
		t.Fatalf("解析：%+v", groups)
	}
}

func TestBuildBodyPeers(t *testing.T) {
	m := newMatcher([]string{"Plum", "Chiffon&Lime", "Salt"}, "")
	peers := buildBodyPeers(parseBodyGroups("G | Salt=1 | Plum=1 | Chiffon=0.9512 | Ghost=2 | !注意"), m, []string{"Plum", "Chiffon&Lime", "Salt"})
	if p := peers["Plum"]["Chiffon&Lime"]; p.Scale != "×1.051" || p.Note != "注意" || p.Group != "G" {
		t.Fatalf("写的是 Chiffon 也要对上文件夹 Chiffon&Lime：%+v", peers)
	}
	if _, ok := peers["Ghost"]; ok {
		t.Fatal("素材库里没有的模型跳过")
	}
	if _, self := peers["Plum"]["Plum"]; self {
		t.Fatal("不和自己同素体")
	}
}

func bodyLibrary(t *testing.T) (*botTest, func(query string) map[string]any) {
	t.Helper()
	b := newBotTest(t)
	lib := b.lib
	lib.mu.Lock()
	lib.avatarNames = []string{"Plum", "Salt"}
	lib.avatarsByID = map[string][]AvatarRef{}
	for title, name := range map[string]string{"Maya Dress": "Plum", "Two Files": "Salt", "Airi_Hair": "Salt"} {
		lib.avatarsByID[findItem(t, lib, title).ID] = []AvatarRef{{Name: name}}
	}
	lib.bodyPeers = buildBodyPeers(parseBodyGroups("G | Salt=1 | Plum=1.1 | !注意"), newMatcher([]string{"Plum", "Salt"}, ""), lib.avatarNames)
	lib.mu.Unlock()
	return b, func(query string) map[string]any {
		w := httptest.NewRecorder()
		lib.handleItems(w, httptest.NewRequest("GET", "/api/items?"+query, nil))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
}

func TestItemsSameBody(t *testing.T) {
	_, items := bodyLibrary(t)
	plain := items("avatar=Plum")
	if plain["total"] != float64(1) || plain["sameBody"] != float64(2) {
		t.Fatalf("不勾时只有正式适配，但要告诉页面有几件：%v %v", plain["total"], plain["sameBody"])
	}
	both := items("avatar=Plum&family=1")
	list := both["items"].([]any)
	if both["total"] != float64(3) || list[0].(map[string]any)["sameBody"] != nil {
		t.Fatalf("正式适配排在前面：%v", list)
	}
	second := list[1].(map[string]any)["sameBody"].(map[string]any)
	if second["from"] != "Salt" || second["scale"] != "×1.1" || second["note"] != "注意" {
		t.Fatalf("同素体标记：%v", second)
	}
	if items("avatar=Nobody&family=1")["total"] != float64(0) {
		t.Fatal("没有同素体的模型不受影响")
	}
}

func TestBotSameBody(t *testing.T) {
	b, _ := bodyLibrary(t)
	tok := b.token("kid", "catalog:read")
	if _, out := b.do("GET", "/api/coopanion/v1/search?avatar=Plum", tok, ""); out["total"] != float64(1) {
		t.Fatalf("机器人接口默认不变：%v", out)
	}
	text, failed := b.callTool(tok, "search_assets", `{"avatar":"plum"}`)
	if failed || !strings.Contains(text, `"total":3`) || !strings.Contains(text, `"sameBody"`) {
		t.Fatalf("AI 查衣服要看到同素体，并分得清：%s", text)
	}
	if strings.Index(text, "Maya Dress") > strings.Index(text, `"sameBody"`) {
		t.Fatalf("正式适配排在前面：%s", text)
	}
}

func TestBuiltinBodyGroups(t *testing.T) {
	seen := map[string]bool{}
	for _, group := range builtinBodyGroups {
		if group.ID == "" || seen[group.ID] || len(group.parsed().members) < 2 || group.Source != bodySourceAuthor && group.Source != bodySourceThird {
			t.Fatalf("内置组写错了：%+v", group)
		}
		seen[group.ID] = true
		for _, m := range group.parsed().members {
			if group.Source == bodySourceThird && m.size != 0 {
				t.Fatalf("倍率只填作者公布的：%s", group.ID)
			}
		}
		for _, bad := range []string{"Karin", "Rusk", "Renard"} {
			if strings.Contains(group.Members, bad) {
				t.Fatalf("说法冲突的模型不收录：%s", group.ID)
			}
		}
	}
}

func TestBodyGroupSwitch(t *testing.T) {
	b := newBotTest(t)
	lib := b.lib
	on := func(id string) bool {
		for _, group := range builtinBodyGroups {
			if group.ID == id {
				return lib.bodyGroupOn(group)
			}
		}
		t.Fatal("没有这个组：" + id)
		return false
	}
	if !on("milfy") || on("bodyset2") {
		t.Fatal("作者写明的默认开，第三方的默认关")
	}
	names := func() string {
		var out []string
		for _, group := range lib.activeBodyGroups() {
			out = append(out, group.name)
		}
		return strings.Join(out, ",")
	}
	lib.settings.BodyGroupOn = map[string]bool{"bodyset2": true, "milfy": false}
	lib.settings.BodyGroups = "我的 | A | B\n#关掉 | C | D"
	if got := names(); got != "瑞希,あまとうさぎ,bodyset2,我的" {
		t.Fatalf("生效的组：%s", got)
	}
	lib.mu.Lock()
	lib.avatarNames = []string{"Selenium", "Shery"}
	lib.singleNames = []string{"Selenium", "Shery"}
	rows := lib.bodyTable()
	lib.mu.Unlock()
	for _, row := range rows {
		if row["id"] == "bodyset2" && (len(row["have"].([]string)) != 2 || row["on"] != true) {
			t.Fatalf("表里要写明素材库有几个：%+v", row)
		}
	}
}
