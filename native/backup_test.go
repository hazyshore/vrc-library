package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupRoundTrip(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/Coat.zip", "衣装/Coat.png", "衣装/Hat.zip", "衣装/Hat.png")
	old := newTestLibrary(t, root)
	old.settings.MyAvatars = []string{"Airi"}
	old.boothCache["1234567"] = &boothInfo{Status: "ok", Name: "Coat"}
	coat := findItem(t, old, "Coat")
	coat.Added = 12345

	// 自动备份写进资源库的隐藏文件夹，扫描时不出现
	if err := old.writeLibraryBackup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrc-library", "backup-latest.json.gz")); err != nil {
		t.Fatal("资源库里应有备份文件")
	}
	if n := len(scanLibrary([]string{root}, nil, nil).Items); n != 2 {
		t.Fatalf("备份文件夹不应被扫描成素材：%d 项", n)
	}

	// 新装：应用数据是空的，从资源库里的备份恢复
	fresh := newTestLibrary(t, root)
	data, _ := os.ReadFile(filepath.Join(root, ".vrc-library", "backup-latest.json.gz"))
	b, err := parseBackup(data)
	if err != nil {
		t.Fatal(err)
	}
	res, err := fresh.restoreBackup(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh.settings.MyAvatars) != 1 || fresh.boothCache["1234567"] == nil {
		t.Fatalf("设置与 BOOTH 资料应恢复：%+v", fresh.settings)
	}
	if findItem(t, fresh, "Coat").Added != 12345 || res.Added == 0 {
		t.Fatalf("入库时间应恢复：%+v", res)
	}
	if _, err := parseBackup([]byte(`{"app":"other"}`)); err == nil {
		t.Fatal("别的文件应拒绝")
	}
}
