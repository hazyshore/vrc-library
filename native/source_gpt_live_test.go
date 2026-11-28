package main

import (
	"bufio"
	"context"
	"flag"
	"os"
	"strings"
	"testing"
	"time"
)

// 显式传入公开测试封面才调用真实服务。Key 从 stdin 读取，仅保留在内存；
// 普通 go test / build.ps1 不调用付费 API，也不需要 Key。
var liveGPTCover = flag.String("live-gpt-cover", "", "explicitly enable live GPT test with a public JPEG cover; key on stdin")

func TestSourceGPTLive(t *testing.T) {
	if *liveGPTCover == "" {
		t.Skip("live API test is opt-in")
	}
	key, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil || strings.TrimSpace(key) == "" {
		t.Fatal("temporary API key required on stdin")
	}
	jpeg, err := os.ReadFile(*liveGPTCover)
	if err != nil {
		t.Fatal("cannot read public test cover")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	base, err := cleanSourceGPTBase(os.Getenv("VRC_SOURCE_GPT_LIVE_BASE"))
	if err != nil {
		t.Skip("VRC_SOURCE_GPT_LIVE_BASE must be set to an explicit Responses Base URL")
	}
	result, err := searchSourceGPT(ctx, sourceGPTConfig{Base: base, Key: strings.TrimSpace(key), Model: "gpt-6.1-sol", Mode: "standard"}, "Kikyo VRChat", jpeg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || len(result.Candidates) == 0 {
		t.Fatal("live test returned no verifiable candidate")
	}
	compared := false
	for _, c := range result.Candidates {
		t.Logf("candidate: %s | %s | %s | compared-image=%t", c.Name, c.URL, sourceGPTClip(c.Evidence, 160), c.Image != "")
		compared = compared || (c.Image != "" && strings.HasPrefix(c.Evidence, "GPT 图片比对："))
	}
	if !compared {
		t.Fatal("live test must exercise candidate image comparison, not only find a link")
	}
}
