package main

// 保存的服务器：连过的素材库地址都记下来，起始页列出来，点一下就切过去（各服务器的登录状态由浏览器按地址分别记住）。

import (
	"strings"
	"time"
	"unicode/utf8"
)

const maxSavedServers = 30

type savedServer struct {
	URL  string `json:"url"`
	Name string `json:"name,omitempty"` // 自己起的名字；空 = 显示地址
	Used int64  `json:"used,omitempty"` // 最近一次连接（Unix 毫秒）
}

// 旧版会将登录页保存成 /login/。自动重连和托盘入口也需要使用修正后的地址。
func (c *config) normalizeSavedServers() {
	if server, msg := normalizeServer(c.Server); msg == "" {
		c.Server = server
	}
	var servers []savedServer
	for _, entry := range c.Servers {
		if server, msg := normalizeServer(entry.URL); msg == "" {
			entry.URL = server
		}
		if i := findServer(servers, entry.URL); i >= 0 {
			if servers[i].Name == "" {
				servers[i].Name = entry.Name
			}
			continue
		}
		servers = append(servers, entry)
	}
	c.Servers = servers
}

// serverList：保存的服务器，最近用的在前。旧版只存了一个 Server，也算进来。
func (c *config) serverList() []savedServer {
	list := append([]savedServer(nil), c.Servers...)
	if c.Server != "" && findServer(list, c.Server) < 0 {
		list = append(list, savedServer{URL: c.Server})
	}
	return list
}

func findServer(list []savedServer, url string) int {
	for i, s := range list {
		if strings.EqualFold(s.URL, url) {
			return i
		}
	}
	return -1
}

// useServer：连接时记下（挪到最前，记时间），超过上限的丢掉最久没用的。
func (c *config) useServer(url string) {
	list := c.serverList()
	entry := savedServer{URL: url}
	if i := findServer(list, url); i >= 0 {
		entry = list[i]
		list = append(list[:i], list[i+1:]...)
	}
	entry.URL, entry.Used = url, time.Now().UnixMilli()
	list = append([]savedServer{entry}, list...)
	if len(list) > maxSavedServers {
		list = list[:maxSavedServers]
	}
	c.Servers = list
}

// forgetServer：从列表拿掉；正好是上次用的，下次打开就停在起始页。
func (c *config) forgetServer(url string) bool {
	list := c.serverList()
	i := findServer(list, url)
	if i < 0 {
		return false
	}
	c.Servers = append(list[:i], list[i+1:]...)
	if strings.EqualFold(c.Server, url) {
		c.Server = ""
		if c.Mode == "server" {
			c.Mode = ""
		}
	}
	return true
}

// nameServer：改名字（最多 40 个字，空 = 恢复显示地址）。
func (c *config) nameServer(url, name string) (bool, string) {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) > 40 {
		return false, "名字最多 40 个字"
	}
	list := c.serverList()
	i := findServer(list, url)
	if i < 0 {
		return false, "这个地址不在保存的列表里"
	}
	list[i].Name = name
	c.Servers = list
	return true, ""
}
