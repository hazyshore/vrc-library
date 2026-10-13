package main

import (
	"testing"
	"time"
)

func TestMaxVersion(t *testing.T) {
	intro := "【更新履歴】\nv1.0 リリース\nv1.1 Apronが抜けている現象を修正\n_v.1.2 KUMALY追加\n※lilToon v1.7.3 以上が必要です\nVRChat SDK 3.5.0"
	if got := maxVersion("Reverie", intro); got != "1.2" {
		t.Fatalf("应取商品自己的最新版本 1.2：%q", got)
	}
	if got := maxVersion("Reverie_v1.1.zip", "Reverie"); got != "1.1" {
		t.Fatalf("文件名里的版本：%q", got)
	}
	if maxVersion("2026.08.15 update", "Unity 2022.3.22") != "" {
		t.Fatal("日期、Unity 版本不算")
	}
	if compareVersions("1.10", "1.9") <= 0 || compareVersions("2.0", "2.0.0") != 0 {
		t.Fatal("版本比较不对")
	}
}

func TestUpdatesAndGone(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/1111111_Reverie_v1.1.zip", "衣装/2222222_Coat.zip", "衣装/3333333_Hat.zip")
	lib := newTestLibrary(t, root)
	past := time.Now().Add(-40 * 24 * time.Hour).Unix()
	lib.storeBooth("1111111", &boothInfo{Status: "ok", Name: "Reverie", Desc: "v1.2 update", Fetched: past}, "")
	lib.storeBooth("2222222", &boothInfo{Status: "ok", Name: "Coat", Variations: []string{"Airi"}, Fetched: past}, "")
	lib.storeBooth("3333333", &boothInfo{Status: "ok", Name: "Hat", Tags: []string{"帽子"}, Fetched: past}, "")
	// 让素材的入库时间早于发现变化
	for _, item := range lib.index.Items {
		item.Added = past
	}
	// 重新查看：Coat 新增了购买选项，Hat 下架
	if id := lib.nextRecheckID(); id == "" {
		t.Fatal("超过 30 天的商品应排进重新查看")
	}
	lib.storeBooth("2222222", &boothInfo{Status: "ok", Name: "Coat", Variations: []string{"Airi", "Shinra"}, Fetched: time.Now().Unix()}, "")
	lib.storeBooth("3333333", &boothInfo{Status: "gone", Fetched: time.Now().Unix()}, "")
	lib.buildUpdates()

	got := map[string]string{}
	for _, item := range lib.index.Items {
		if u := lib.updates[item.ID]; u != nil {
			got[item.Booth] = u.Note
		}
	}
	if got["1111111"] == "" || got["2222222"] == "" || len(got) != 2 {
		t.Fatalf("Reverie（v1.2 > v1.1）与 Coat（新增选项）应标为有更新：%v", got)
	}
	hat := lib.boothCache["3333333"]
	if hat.Status != "gone" || hat.Name != "Hat" || len(hat.Tags) != 1 {
		t.Fatalf("下架后应保留之前的资料：%+v", hat)
	}
	if len(lib.gone) != 1 {
		t.Fatalf("应有 1 个已下架：%v", lib.gone)
	}
	// 忽略 Reverie 这次更新
	for _, item := range lib.index.Items {
		if item.Booth == "1111111" {
			lib.settings.IgnoredUpdates = map[string]string{"1111111": lib.updates[item.ID].Sig}
		}
	}
	lib.buildUpdates()
	if len(lib.updates) != 1 {
		t.Fatalf("忽略后应只剩 1 个：%d", len(lib.updates))
	}
}
