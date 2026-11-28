package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecentReleaseNotesStartAtInstalledVersion(t *testing.T) {
	markdown := "# 更新记录\r\n\r\n## 0.150.0 · 2026-11-27\r\n- 新版本\r\n" +
		"## 0.149.0 · 2026-11-26\r\n- 关于页\r\n  - 增加诊断\r\n" +
		"## 组件说明\r\n- 非素材库发布记录\r\n## 0.148.90 · 2026-11-26\r\n- 礼物角标"
	got := recentReleaseNotes(markdown, "0.149.0")
	if len(got) != 2 || got[0].Version != "0.149.0" || strings.Join(got[0].Changes, ",") != "关于页,增加诊断" ||
		got[1].Version != "0.148.90" || len(got[1].Changes) != 1 {
		t.Fatalf("wrong notes for installed version: %+v", got)
	}
}

func TestAboutSupportInfoIsSanitizedAndAdminOnly(t *testing.T) {
	lib := extensionFixture(t)
	const private = "/private/path/with-test-secret"
	at := time.Date(2026, 11, 26, 9, 15, 0, 0, time.UTC)
	lib.index.Errors = []string{"无法读取：" + private}
	lib.lastScan = &scanSummary{At: at, Took: 3.2, Added: 4, Rounds: 1}
	lib.scanErr = "索引保存失败：" + private + ": no space left on device"
	lib.backupError = "无法备份 " + private + ": permission denied"
	lib.boothError = "failed " + private
	dir := lib.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, backupLatest)
	if err := os.WriteFile(file, []byte("fixture backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}

	const endpoint = "/api/about/support"
	w := extensionCall(t, lib, "boss", endpoint)
	var out supportInfo
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("administrator report: %d %s", w.Code, w.Body)
	}
	if out.BackupAt == nil || !out.BackupAt.Equal(at) || out.LastScan == nil || out.LastScan.Added != 4 ||
		out.BackupStatus != "最近一次备份尝试失败" || len(out.Issues) != 4 || strings.Contains(w.Body.String(), private) {
		t.Fatalf("wrong or unsanitized diagnostic report: %s", w.Body)
	}
	for _, user := range []string{roleMember, roleGuest} {
		if w := extensionCall(t, lib, user, endpoint); w.Code != 403 {
			t.Fatalf("%s should not have access: %d", user, w.Code)
		}
	}
}
