package main

import (
	"os"
	"strings"
	"testing"
)

// 从列表移除：只拿掉那一项和它旁边的逗号，其余一个字节不动
func TestUnityUpgradeTarget(t *testing.T) {
	editors := map[string]string{"2022.3.22f1": "a", "2022.3.8f1": "b", "2019.4.31f1": "c", "2023.1.1f1": "d", "2022.3.60a1": "e"}
	for version, want := range map[string]string{
		"2022.3.6f1":  "2022.3.22f1", // 同一大版本里最新的
		"2022.3.22f1": "",            // 已装
		"2022.3.40f1": "",            // 比装的都新，不能降级
		"2021.3.4f1":  "",            // 跨大版本要走迁移
		"2019.4.1f1":  "2019.4.31f1",
		"bad":         "",
	} {
		if got := unityUpgradeTarget(version, editors); got != want {
			t.Errorf("%s：%q，应该是 %q", version, got, want)
		}
	}
}

func TestRemoveUserProject(t *testing.T) {
	head := "{\r\n  \"userProjects\": ["
	tail := "\r\n  ],\r\n  \"lastUIState\": 0\r\n}"
	item := func(s string) string { return "\r\n    \"D:\\\\U\\\\" + s + "\"" }
	cases := []struct{ list, remove, want string }{
		{item("A") + "," + item("B") + "," + item("C"), `D:\U\B`, item("A") + "," + item("C")},
		{item("A") + "," + item("B"), `d:\u\b`, item("A")},
		{item("A") + "," + item("B"), `D:\U\A`, item("B")},
		{item("A"), `D:\U\A`, ""},
	}
	for _, c := range cases {
		p := fakeSettings(t, head+c.list+tail)
		if err := removeUserProject(c.remove); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(p)
		want := head + c.want + tail
		if c.want == "" {
			want = head + "]" + strings.TrimPrefix(tail, "\r\n  ]")
		}
		if string(got) != want {
			t.Errorf("移除 %s：\n得到 %q\n期望 %q", c.remove, got, want)
		}
	}
	// 不在清单里：不改文件
	p := fakeSettings(t, head+item("A")+tail)
	if err := removeUserProject(`D:\U\Z`); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != head+item("A")+tail {
		t.Fatal("不在清单里时不应改文件")
	}
}
