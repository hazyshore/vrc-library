package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreSecretMigration(t *testing.T) {
	t.Setenv("VRC_STORE_KEY_FILE", "")
	lib := newTestLibrary(t, t.TempDir())
	a := &account{Name: "owner", Created: 100}
	path := lib.itchData(a, "account")
	const secret = "local-test-itch-secret"
	if err := writeJSONAtomic(path, map[string]string{"token": secret}); err != nil {
		t.Fatal(err)
	}
	lib.migrateItchSecrets()
	ciphertext, err := os.ReadFile(path)
	if err != nil || bytes.Contains(ciphertext, []byte(secret)) || bytes.Contains(ciphertext, []byte(`"token"`)) {
		t.Fatal("旧明文未迁移")
	}
	var stored savedStoreSecret
	if json.Unmarshal(ciphertext, &stored) != nil || stored.Version != 1 || len(stored.Data) == 0 {
		t.Fatal("密文格式错误")
	}
	reopened := &library{dataDir: lib.dataDir}
	if reopened.itchToken(a) != secret {
		t.Fatal("重启后未能恢复自动同步")
	}
	if err := lib.saveItchToken(a, secret); err != nil {
		t.Fatal(err)
	}
	fresh, _ := os.ReadFile(path)
	if bytes.Equal(fresh, ciphertext) {
		t.Fatal("重复保存应使用新随机数")
	}
	copyTo := lib.itchData(&account{Name: "other", Created: 100}, "account")
	if err := os.WriteFile(copyTo, fresh, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.readItchSecret(copyTo); err == nil {
		t.Fatal("密文不能跨账号使用")
	}
	stored.Data[0] ^= 1
	if err := writeJSONAtomic(path, stored); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.readItchSecret(path); err == nil {
		t.Fatal("密文损坏必须停止解密")
	}
}

func TestStoreSecretExternalKeyFailure(t *testing.T) {
	lib := newTestLibrary(t, t.TempDir())
	key := filepath.Join(t.TempDir(), "key")
	t.Setenv("VRC_STORE_KEY_FILE", key)
	a := &account{Name: "fixture"}
	path := lib.itchData(a, "account")
	if err := writeJSONAtomic(path, map[string]string{"token": "before-migration"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	lib.migrateItchSecrets()
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("迁移失败不应损坏旧记录")
	}
	if err := os.WriteFile(key, bytes.Repeat([]byte{1}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	lib.migrateItchSecrets()
	if lib.itchToken(a) != "before-migration" {
		t.Fatal("无法恢复迁移")
	}
	encrypted, _ := os.ReadFile(path)
	if err := os.WriteFile(key, bytes.Repeat([]byte{2}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.readItchSecret(path); err == nil {
		t.Fatal("不应使用错误主密钥")
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(encrypted, after) {
		t.Fatal("解密失败不应改写密文")
	}
}
