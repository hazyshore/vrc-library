package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseClipboardShare(t *testing.T) {
	tests := []struct {
		text string
		want clipboardShare
	}{
		{"链接：https://pan.baidu.com/s/1Ab_C?pwd=ａ12b 提取码：d345\n其他文本", clipboardShare{URL: "https://pan.baidu.com/s/1Ab_C", Code: "a12b"}},
		{"yun.baidu.com/share/init?surl=ABC\n提取码: d345", clipboardShare{URL: "https://pan.baidu.com/share/init?surl=ABC", Code: "d345"}},
		{"https://pan.baidu.com/s/1Ab_C", clipboardShare{URL: "https://pan.baidu.com/s/1Ab_C"}},
		{"https://other.example/pan.baidu.com/s/1Ab_C", clipboardShare{}},
		{"https://pan.baidu.com.other.example/s/1Ab_C", clipboardShare{}},
		{strings.Repeat("a", 16<<10) + " https://pan.baidu.com/s/1Ab_C", clipboardShare{}},
	}
	for _, tt := range tests {
		if got := parseClipboardShare(tt.text); got != tt.want {
			t.Errorf("识别结果为 %+v，预期 %+v", got, tt.want)
		}
	}
}

func TestNetdiskClipboardClaim(t *testing.T) {
	now := time.Now()
	share := clipboardShare{URL: "https://pan.baidu.com/s/1Test", Code: "a123"}
	c := netdiskClipboard{claimToken: "test", claimFor: "https://nas.example", claimUntil: now.Add(time.Minute), claimShare: share}
	if _, ok := c.claim("test", "https://other.example", now); ok {
		t.Fatal("不能把分享交给不同的页面来源")
	}
	if _, ok := c.claim("wrong", c.claimFor, now); ok {
		t.Fatal("猜测的票据不能领取分享")
	}
	if _, ok := c.claim("test", c.claimFor, now.Add(time.Minute)); ok {
		t.Fatal("过期的票据不能领取分享")
	}
	if got, ok := c.claim("test", c.claimFor, now); !ok || got != share {
		t.Fatalf("已选择的页面应该能领取分享：%+v", got)
	}
	if _, ok := c.claim("test", "https://nas.example", now); ok {
		t.Fatal("分享只能领取一次")
	}
}
