package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// 显式选择后才进行真实外部搜索；普通 go test 不上传图片。
func TestSourceLiveBrowserWorker(t *testing.T) {
	sample := os.Getenv("VRC_SOURCE_LIVE_SAMPLE")
	if sample == "" {
		t.Skip("set VRC_SOURCE_LIVE_SAMPLE and VRC_SOURCE_LIVE_TOKEN to run live image search")
	}
	lib, item := sourceFixture(t)
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(lib.roots[0], "Assets", "Unknown.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	config := sourceWorkerConfig{URL: "http://127.0.0.1:18892", Token: os.Getenv("VRC_SOURCE_LIVE_TOKEN")}
	a := sourceAttempt{Key: bindKey(item), ID: item.ID, Title: item.Title}
	result, err := lib.searchSourceItem(context.Background(), config, "bing", a)
	if err != nil {
		t.Fatal(err)
	}
	if result.Error != "" || !result.Complete || result.Blocked {
		t.Fatalf("worker did not complete: %s", result.Error)
	}
	count, err := lib.storeAutoCandidates(a, result.Candidates)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("自动图片提词: %q; 保存 %d 个候选", result.Query, count)
	for _, c := range lib.settings.SourceReviews[a.Key].Candidates {
		t.Logf("%s — %s (封面已缓存=%v)", c.URL, c.Name, c.Preview != "")
	}
	if count == 0 {
		t.Fatal("本次真实搜索未返回商品候选")
	}
	if item.Booth != "" || item.Source != nil {
		t.Fatal("搜索不应自动绑定")
	}
}
