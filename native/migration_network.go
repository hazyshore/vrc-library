package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var migrationNetworkFiles = []string{"https.json", "tls/ca.crt", "tls/ca.key", "tls/site.crt", "tls/site.key", "tls/custom.crt", "tls/custom.key", "tls/acme.crt", "tls/acme.key", "tls/acme-account.key"}

func readMigrationNetwork(dir string, manager *httpsManager) ([]byte, error) {
	if manager != nil {
		manager.mu.Lock()
		defer manager.mu.Unlock()
	}
	// Do not follow a linked certificate directory outside the application data.
	if st, err := os.Lstat(filepath.Join(dir, "tls")); err == nil && !st.IsDir() {
		return nil, errors.New("证书目录类型无效")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	files := map[string][]byte{}
	for _, name := range migrationNetworkFiles {
		b, err := migrationRead(filepath.Join(dir, name), 1<<20)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files[name] = b
	}
	if err := validateMigrationNetwork(files); err != nil {
		return nil, err
	}
	return json.Marshal(files)
}

func validateMigrationNetwork(files map[string][]byte) error {
	if files == nil {
		return errors.New("缺少外网访问配置")
	}
	for name, b := range files {
		if !containsString(migrationNetworkFiles, name) || len(b) == 0 || len(b) > 1<<20 {
			return errors.New("外网访问文件无效")
		}
	}
	var cfg httpsConfig
	if b := files["https.json"]; b != nil {
		if json.Unmarshal(b, &cfg) != nil || (cfg.Port != 0 && (cfg.Port < 1024 || cfg.Port > 65535)) {
			return errors.New("外网访问配置或端口无效")
		}
		if _, err := cleanHosts(cfg.Hosts); err != nil {
			return err
		}
	}
	for _, mode := range []string{"ca", "site", "custom", "acme"} {
		cert, key := files["tls/"+mode+".crt"], files["tls/"+mode+".key"]
		if cert != nil || key != nil || (cfg.Custom && mode == "custom") || (cfg.ACME && mode == "acme") {
			if _, err := tls.X509KeyPair(cert, key); err != nil {
				return fmt.Errorf("无法配对 %s 证书与私钥", mode)
			}
		}
	}
	if b := files["tls/acme-account.key"]; b != nil {
		block, _ := pem.Decode(b)
		if block == nil {
			return errors.New("ACME 账户私钥格式无效")
		}
		if _, err := x509.ParseECPrivateKey(block.Bytes); err != nil {
			return errors.New("ACME 账户私钥无效")
		}
	}
	return nil
}

func stageMigrationNetwork(dir string, data []byte) error {
	var files map[string][]byte
	if err := json.Unmarshal(data, &files); err != nil {
		return errors.New("无法读取加密的外网访问配置")
	}
	if err := validateMigrationNetwork(files); err != nil {
		return err
	}
	for name, b := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			return err
		}
	}
	return nil
}
