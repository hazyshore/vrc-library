package main

import (
	"math"
	"strconv"
	"strings"
)

// 共通素体：不同模型用同一个身体，衣服往往可以互穿，只是大小不同。
// 选模型时把同组模型的衣服排在正式适配的后面，标「同素体」和缩放倍率。
//   - 同素体不算正式适配：作者一般不保证能穿，所以和正式适配分开显示，不进 avatarsByID；
//   - 生效的组 = 内置表里开着的（bodygroups_builtin.go）+ 用户在设置里自己写的；
//   - 大小是相对值：把 A 的衣服穿到 B 上，倍率是 B 的大小 / A 的大小。没填大小的模型只显示「同素体」。

const bodyGroupHelp = `# 这里写内置表里没有的组，每行一组：组名 | 模型 | 模型=大小 | !说明
# 行首的 # 表示不启用。例：
# 我的组 | ModelA=1 | ModelB=1.05 | !B 比 A 大一点`

type bodyMember struct {
	name string
	size float64 // 0 = 不知道
}

type bodyGroup struct {
	name    string
	members []bodyMember
	note    string
}

// parseBodyGroups：写错的大小当作不知道，不让一个错字废掉整行。
func parseBodyGroups(text string) []bodyGroup {
	var groups []bodyGroup
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "|")
		name := strings.TrimSpace(parts[0])
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		group := bodyGroup{name: name}
		for _, part := range parts[1:] {
			part = strings.TrimSpace(part)
			if note, ok := strings.CutPrefix(part, "!"); ok {
				group.note = strings.TrimSpace(note)
				continue
			}
			group.members = append(group.members, parseBodyMember(part)...)
		}
		groups = append(groups, group)
	}
	return groups
}

func parseBodyMember(part string) []bodyMember {
	member, size, _ := strings.Cut(part, "=")
	value, err := strconv.ParseFloat(strings.TrimSpace(size), 64)
	if err != nil || value <= 0 || math.IsInf(value, 0) {
		value = 0
	}
	if member = strings.TrimSpace(member); member == "" {
		return nil
	}
	return []bodyMember{{name: member, size: value}}
}

// bodyGroupOn：内置的组开没开。作者写明的默认开，第三方整理的默认关。调用方持有 lib.mu。
func (lib *library) bodyGroupOn(group builtinBodyGroup) bool {
	if on, set := lib.settings.BodyGroupOn[group.ID]; set {
		return on
	}
	return group.Source == bodySourceAuthor
}

func (group builtinBodyGroup) parsed() bodyGroup {
	out := bodyGroup{name: group.Name, note: group.Note}
	for _, part := range strings.Split(group.Members, "|") {
		out.members = append(out.members, parseBodyMember(part)...)
	}
	return out
}

// activeBodyGroups：现在生效的组。调用方持有 lib.mu。
func (lib *library) activeBodyGroups() []bodyGroup {
	var groups []bodyGroup
	for _, group := range builtinBodyGroups {
		if lib.bodyGroupOn(group) {
			groups = append(groups, group.parsed())
		}
	}
	return append(groups, parseBodyGroups(lib.settings.BodyGroups)...)
}

// bodyMemberNames：表里的名字对应素材库里的哪些模型。「/」分开的是同一个模型的几种写法。
func bodyMemberNames(member string, m *matcher, known map[string]bool) []string {
	found := map[string]bool{}
	for _, spelling := range strings.Split(member, "/") {
		for _, name := range m.findAll([]string{spelling}) {
			if known[name] {
				found[name] = true
			}
		}
	}
	return sortedKeys(found)
}

// bodyTable：设置页的内置表。count 是这组里素材库有几个模型，少于两个时开了也没有效果。调用方持有 lib.mu。
func (lib *library) bodyTable() []map[string]any {
	m := newMatcher(lib.singleNames, lib.aliasText())
	known := map[string]bool{}
	for _, name := range lib.avatarNames {
		known[name] = true
	}
	rows := make([]map[string]any, 0, len(builtinBodyGroups))
	for _, group := range builtinBodyGroups {
		have := map[string]bool{}
		for _, member := range group.parsed().members {
			for _, name := range bodyMemberNames(member.name, m, known) {
				have[name] = true
			}
		}
		rows = append(rows, map[string]any{"id": group.ID, "name": group.Name, "source": group.Source, "note": group.Note, "members": group.Members,
			"on": lib.bodyGroupOn(group), "have": sortedKeys(have), "scales": group.parsed().scaleTable()})
	}
	return rows
}

// sameBody：这件素材不是这个模型的正式适配，但它适配的模型和这个模型共用素体。
type sameBody struct {
	From  string `json:"from"`            // 素材原本适配的模型
	Scale string `json:"scale,omitempty"` // 穿到当前模型上的缩放倍率，不知道时为空
	Note  string `json:"note,omitempty"`
	Group string `json:"group"`
}

func bodyScale(to, from float64) string {
	if to <= 0 || from <= 0 {
		return ""
	}
	if ratio := to / from; math.Abs(ratio-1) >= .0005 {
		return "×" + strconv.FormatFloat(ratio, 'g', 4, 64)
	}
	return "×1.000"
}

// bodyScaleTable：设置页的倍率表。cells[行][列] 是把「行」的衣服穿到「列」上的倍率，和卡片上显示的一样。
type bodyScaleTable struct {
	Names []string   `json:"names"`
	Cells [][]string `json:"cells"`
}

// scaleTable：只列填了大小的模型，不到两个时没有表。
func (group bodyGroup) scaleTable() *bodyScaleTable {
	var sized []bodyMember
	for _, member := range group.members {
		if member.size > 0 {
			sized = append(sized, member)
		}
	}
	if len(sized) < 2 {
		return nil
	}
	table := &bodyScaleTable{}
	for _, from := range sized {
		name, _, _ := strings.Cut(from.name, "/")
		row := make([]string, len(sized))
		for i, to := range sized {
			if to != from {
				row[i] = bodyScale(to.size, from.size)
			}
		}
		table.Names = append(table.Names, name)
		table.Cells = append(table.Cells, row)
	}
	return table
}

// buildBodyPeers：模型 → 同素体的其它模型。表里的名字按模型名和别名认（「Chiffon」对上文件夹「Chiffon&Lime」），
// 素材库里没有的模型跳过。
func buildBodyPeers(groups []bodyGroup, m *matcher, avatars []string) map[string]map[string]sameBody {
	known := map[string]bool{}
	for _, name := range avatars {
		known[name] = true
	}
	peers := map[string]map[string]sameBody{}
	for _, group := range groups {
		sizes := map[string]float64{}
		var names []string
		for _, member := range group.members {
			for _, name := range bodyMemberNames(member.name, m, known) {
				if _, seen := sizes[name]; !seen {
					names = append(names, name)
				}
				sizes[name] = member.size
			}
		}
		for _, to := range names {
			for _, from := range names {
				if to == from {
					continue
				}
				if peers[to] == nil {
					peers[to] = map[string]sameBody{}
				}
				peers[to][from] = sameBody{From: from, Scale: bodyScale(sizes[to], sizes[from]), Note: group.note, Group: group.name}
			}
		}
	}
	return peers
}

func (lib *library) bodyGroupText() string {
	if strings.TrimSpace(lib.settings.BodyGroups) == "" {
		return bodyGroupHelp
	}
	return lib.settings.BodyGroups
}

// sameBodyOf：这件素材能不能算作同素体可穿，返回它原本适配的模型。模型本体不算。调用方持有 lib.mu 读锁。
func (lib *library) sameBodyOf(item *Item, peers map[string]sameBody) *sameBody {
	if len(peers) == 0 {
		return nil
	}
	if category, _ := lib.itemCategory(item); category == "本体" {
		return nil
	}
	for _, ref := range lib.avatarsByID[item.ID] {
		if peer, ok := peers[ref.Name]; ok {
			return &peer
		}
	}
	return nil
}

// bodyPeersOf：按名字找同素体的模型，大小写不同也认。调用方持有 lib.mu 读锁。
func (lib *library) bodyPeersOf(avatar string) (string, map[string]sameBody) {
	for name, peers := range lib.bodyPeers {
		if strings.EqualFold(name, avatar) {
			return name, peers
		}
	}
	return avatar, nil
}
