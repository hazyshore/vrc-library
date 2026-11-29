package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 用临时目录当 LOCALAPPDATA，写一份 settings.json
func fakeSettings(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	p := filepath.Join(dir, "VRChatCreatorCompanion", "settings.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// 加工程：新路径排最前，其余内容一个字节不动，原文件留备份
func TestAddUserProject(t *testing.T) {
	orig := "{\r\n  \"pathToUnityExe\": \"C:\\\\Unity.exe\",\r\n  \"userProjects\": [\r\n    \"D:\\\\Unity\\\\A\",\r\n    \"D:\\\\Unity\\\\B\"\r\n  ],\r\n  \"lastUIState\": 0\r\n}"
	p := fakeSettings(t, orig)
	if err := addUserProject(`D:\Unity\新工程`); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	want := strings.Replace(orig, "[\r\n    \"D:", "[\r\n    \"D:\\\\Unity\\\\新工程\",\r\n    \"D:", 1)
	if string(got) != want {
		t.Fatalf("插入后：\n%s\n期望：\n%s", got, want)
	}
	if bak, _ := os.ReadFile(p + ".vrclib-bak"); string(bak) != orig {
		t.Fatal("没有留原文件的备份")
	}
	// 已经在清单里（大小写不同也算）：不改
	if err := addUserProject(`d:\unity\a`); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(p); string(again) != want {
		t.Fatal("重复的路径不应再加")
	}
}

func TestAddUserProjectEmptyAndMissing(t *testing.T) {
	p := fakeSettings(t, `{"userProjects": [], "x": 1}`)
	if err := addUserProject(`C:\P`); err != nil {
		t.Fatal(err)
	}
	var s vccSettings
	data, _ := os.ReadFile(p)
	if json.Unmarshal(data, &s) != nil || len(s.UserProjects) != 1 || s.UserProjects[0] != `C:\P` {
		t.Fatalf("空清单插入后：%s", data)
	}
	// 没有 userProjects（新版 ALCOM 只用数据库）：报错，不碰文件
	p = fakeSettings(t, `{"x": 1}`)
	if err := addUserProject(`C:\P`); err == nil {
		t.Fatal("没有 userProjects 时应报错")
	}
	if data, _ := os.ReadFile(p); string(data) != `{"x": 1}` {
		t.Fatal("报错时不应改文件")
	}
}

func TestSetYAMLValue(t *testing.T) {
	in := "PlayerSettings:\r\n  productGUID: 00000000000000000000000000000000\r\n  productName: \"{vrc-get-productName}\"\r\n  companyName: x\r\n"
	out := string(setYAMLValue(setYAMLValue([]byte(in), "productGUID: ", "abc"), "productName: ", `"新 工程"`))
	want := "PlayerSettings:\r\n  productGUID: abc\r\n  productName: \"新 工程\"\r\n  companyName: x\r\n"
	if out != want {
		t.Fatalf("得到 %q", out)
	}
}

func TestValidProjectName(t *testing.T) {
	for name, ok := range map[string]bool{"New Project": true, "辉夜 改": true, "": false, "a/b": false, `a:b`: false, "end.": false, "end ": false} {
		if (validProjectName(name) == nil) != ok {
			t.Errorf("%q：期望 ok=%v", name, ok)
		}
	}
}

// 内置的 6 个模板都在，复制出来的工程有 VRChat SDK 依赖、名字和 GUID 换掉了
func TestTemplatesAndCopy(t *testing.T) {
	if n := len(templates()); n != 6 {
		t.Fatalf("模板数 %d，期望 6", n)
	}
	dest := t.TempDir()
	if err := copyTemplate("avatars", "2022.3.22f1", dest); err != nil {
		t.Fatal(err)
	}
	if err := setProjectNameAndGUID(dest, "测试"); err != nil {
		t.Fatal(err)
	}
	vpm, _ := os.ReadFile(filepath.Join(dest, "Packages", "vpm-manifest.json"))
	settings, _ := os.ReadFile(filepath.Join(dest, "ProjectSettings", "ProjectSettings.asset"))
	if !strings.Contains(string(vpm), "com.vrchat.avatars") {
		t.Fatal("模板里应有 VRChat SDK 依赖")
	}
	if strings.Contains(string(settings), "productGUID: 00000000000000000000000000000000") || !strings.Contains(string(settings), `productName: "测试"`) {
		t.Fatal("productGUID / productName 没换")
	}
	if _, err := os.Stat(filepath.Join(dest, "Assets", ".gitkeep")); err == nil {
		t.Fatal(".gitkeep 不应复制")
	}
}
