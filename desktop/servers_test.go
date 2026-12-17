package main

import "testing"

func TestLibraryEntryAddresses(t *testing.T) {
	for input, want := range map[string]string{
		"192.168.1.10:18891/login":                           "http://192.168.1.10:18891/",
		"https://nas.example/login/":                         "https://nas.example/",
		"https://nas.example/vrc/login?from=web#vrc-desktop": "https://nas.example/vrc/",
		"https://nas.example/vrc/index.html/":                "https://nas.example/vrc/",
		"https://nas.example/vrc/login/index.html":           "https://nas.example/vrc/",
		"https://nas.example/vr%2Fc/login/":                  "https://nas.example/vr%2Fc/",
		"https://nas.example/mylogin":                        "https://nas.example/mylogin/",
		"https://nas.example/login/library/":                 "https://nas.example/login/library/",
	} {
		got, msg := normalizeServer(input)
		if msg != "" || got != want {
			t.Errorf("normalizeServer(%q) = %q, %q; want %q", input, got, msg, want)
		}
	}
	c := config{Mode: "server", Server: "https://nas.example/vrc/login/", Servers: []savedServer{
		{URL: "https://nas.example/vrc/login/", Used: 20},
		{URL: "https://nas.example/vrc/", Name: "家里", Used: 10},
		{URL: "https://nas.example/other/", Name: "其他"},
	}}
	c.normalizeSavedServers()
	if c.Server != "https://nas.example/vrc/" || len(c.serverList()) != 2 ||
		c.Servers[0].URL != c.Server || c.Servers[0].Name != "家里" || c.Servers[0].Used != 20 {
		t.Fatalf("旧地址修正后应保留名称和最近使用时间：%+v", c)
	}
}

// 保存的服务器：旧版只有一个 Server 也列出来；连接时挪到最前；改名、移除；移除上次用的就不再自动进
func TestSavedServers(t *testing.T) {
	c := config{Mode: "server", Server: "http://192.168.1.10:18891/"}
	if l := c.serverList(); len(l) != 1 || l[0].URL != c.Server {
		t.Fatalf("旧设置要算进来：%+v", l)
	}
	c.useServer("https://nas.example.com/")
	c.Server = "https://nas.example.com/"
	if l := c.serverList(); len(l) != 2 || l[0].URL != "https://nas.example.com/" || l[0].Used == 0 {
		t.Fatalf("新连的在最前：%+v", l)
	}
	if ok, _ := c.nameServer("http://192.168.1.10:18891/", "  家里  NAS "); !ok || c.Servers[1].Name != "家里 NAS" {
		t.Fatalf("改名：%+v", c.Servers)
	}
	c.useServer("HTTP://192.168.1.10:18891/")
	if len(c.Servers) != 2 || c.Servers[0].Name != "家里 NAS" {
		t.Fatalf("再连一次挪到最前、名字保留、大小写不同不重复：%+v", c.Servers)
	}
	if ok, msg := c.nameServer("http://x/", "a"); ok || msg == "" {
		t.Fatal("不在列表里的不能改名")
	}
	if !c.forgetServer("https://nas.example.com/") || c.Server != "" || c.Mode != "" || len(c.serverList()) != 1 {
		t.Fatalf("移除上次用的：%+v", c)
	}
	for i := 0; i < 40; i++ {
		c.useServer("http://10.0.0." + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "/")
	}
	if len(c.Servers) != maxSavedServers {
		t.Fatalf("最多 %d 个：%d", maxSavedServers, len(c.Servers))
	}
}
