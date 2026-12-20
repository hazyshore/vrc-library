package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

var storeSecretMu sync.Mutex
var itchAccountName = regexp.MustCompile(`^itch-account-[0-9a-f]{64}\.json$`)
var errStoreKey = errors.New("无法读取商店凭据，请恢复原主密钥或重新连接")

type savedStoreSecret struct {
	Version int    `json:"version"`
	Data    []byte `json:"ciphertext"`
	Token   string `json:"token,omitempty"` // 仅用于迁移旧版本
}

// 管理员可用只读挂载注入 32 字节密钥。默认生成的本机密钥独立于账号文件和迁移包。
func (lib *library) storeCipher(create bool) (cipher.AEAD, error) {
	path := os.Getenv("VRC_STORE_KEY_FILE")
	external := path != ""
	if !external {
		path = lib.dataPath(".store-key")
	}
	key, err := os.ReadFile(path)
	if os.IsNotExist(err) && create && !external {
		key = make([]byte, 32)
		rand.Read(key)
		encoded, err := platformStoreKey(key, true)
		if err != nil {
			return nil, errStoreKey
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, errStoreKey
		}
		_, err = file.Write(encoded)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			os.Remove(path)
			return nil, errStoreKey
		}
	} else {
		if err != nil || len(key) == 0 {
			return nil, errStoreKey
		}
		if !external {
			key, err = platformStoreKey(key, false)
		}
		if err != nil || len(key) != 32 {
			return nil, errStoreKey
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errStoreKey
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (lib *library) sealItchToken(path, token string) error {
	c, err := lib.storeCipher(true)
	if err != nil {
		return err
	}
	encrypted := c.Seal(nil, nil, []byte(token), []byte(filepath.Base(path)))
	return writeJSONAtomic(path, savedStoreSecret{Version: 1, Data: encrypted})
}

func (lib *library) saveItchToken(a *account, token string) error {
	storeSecretMu.Lock()
	defer storeSecretMu.Unlock()
	return lib.sealItchToken(lib.itchData(a, "account"), token)
}

func (lib *library) readItchSecret(path string) (string, error) {
	storeSecretMu.Lock()
	defer storeSecretMu.Unlock()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	var saved savedStoreSecret
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		return "", errStoreKey
	}
	if saved.Version == 0 && saved.Token != "" && len(saved.Data) == 0 {
		if err := lib.sealItchToken(path, saved.Token); err != nil {
			return "", errors.New("itch.io 密钥加密迁移失败，已保留旧记录，请检查主密钥和写入权限")
		}
		return saved.Token, nil
	}
	if saved.Version != 1 || saved.Token != "" {
		return "", errStoreKey
	}
	c, err := lib.storeCipher(false)
	if err != nil || len(saved.Data) < c.Overhead() {
		return "", errStoreKey
	}
	plain, err := c.Open(nil, nil, saved.Data, []byte(filepath.Base(path)))
	if err != nil || len(plain) == 0 {
		return "", errStoreKey
	}
	return string(plain), nil
}

func (lib *library) migrateItchSecrets() {
	entries, err := os.ReadDir(lib.dataDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Type().IsRegular() && itchAccountName.MatchString(e.Name()) {
			if _, err := lib.readItchSecret(lib.dataPath(e.Name())); err != nil {
				log.Print(err)
			}
		}
	}
}

// 整份封装，避免普通的设置写入意外将 Cookie 或浏览器令牌写回明文。
type storeEnvelope struct {
	Version int    `json:"vrcStoreSecret"`
	Data    []byte `json:"ciphertext"`
}

func (lib *library) encryptStoreConfig(name string, data []byte) (storeEnvelope, error) {
	c, err := lib.storeCipher(true)
	if err != nil {
		return storeEnvelope{}, err
	}
	return storeEnvelope{1, c.Seal(nil, nil, data, []byte(name))}, nil
}

func (lib *library) decodeStoreConfig(name string, data []byte) ([]byte, bool, error) {
	var e storeEnvelope
	if json.Unmarshal(data, &e) != nil {
		return nil, false, errStoreKey
	}
	if e.Version == 0 && e.Data == nil {
		return data, true, nil
	}
	if e.Version != 1 {
		return nil, false, errStoreKey
	}
	c, err := lib.storeCipher(false)
	if err != nil || len(e.Data) < c.Overhead() {
		return nil, false, errStoreKey
	}
	plain, err := c.Open(nil, nil, e.Data, []byte(name))
	if err != nil {
		return nil, false, errStoreKey
	}
	return plain, false, nil
}

func (lib *library) readStoreConfig(name string, out any) error {
	storeSecretMu.Lock()
	defer storeSecretMu.Unlock()
	path := lib.dataPath(name)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	plain, legacy, err := lib.decodeStoreConfig(name, data)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(plain, out); err != nil {
		return errStoreKey
	}
	if legacy {
		e, err := lib.encryptStoreConfig(name, plain)
		if err != nil {
			return err
		}
		return writeJSONAtomic(path, e)
	}
	return nil
}

func (lib *library) writeStoreConfig(name string, value any) error {
	storeSecretMu.Lock()
	defer storeSecretMu.Unlock()
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	e, err := lib.encryptStoreConfig(name, data)
	if err != nil {
		return err
	}
	return writeJSONAtomic(lib.dataPath(name), e)
}

func (lib *library) migrateStoreConfigs() {
	for _, name := range []string{"booth-accounts.json", "booth-account.json", "store-browser.json"} {
		var config json.RawMessage
		if err := lib.readStoreConfig(name, &config); err != nil && !os.IsNotExist(err) {
			log.Printf("读取 %s 失败，原文件已保留：%v", name, err)
		}
	}
}
