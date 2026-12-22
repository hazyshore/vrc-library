package main

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const migrationMax = int64(64) << 30
const migrationJSON = 512 << 20
const migrationPending = ".migration-pending"
const migrationWork = ".migration-work"

var migrationMu sync.Mutex
var migrationFiles = []string{"accounts.json", "settings.json", "booth.json", "moves.json", "notices.json", "contrib.json", "part-profiles.json", "migration-dates.json"}
var migrationDirs = []string{"boards", "shop-images", "intros", "import-covers"}
var migrationSecrets = []string{"booth-accounts.json", "booth-account.json", "assistant.json", "booth-lens.json", "source-gpt.json", "source-vision.json"}
var migrationBoardPath = regexp.MustCompile(`^boards/[a-f0-9]{16}/([a-f0-9]{16})/(board\.json|photo|thumb)$`)
var numericBooth = regexp.MustCompile(`^[0-9]{1,12}$`)
var migrationAssets = regexp.MustCompile(`^(shop-images/[a-f0-9]{64}\.(png|jpg)|import-covers/[a-f0-9]{64}\.jpg|intros/[0-9]{4,9}\.txt)$`)

type migrationManifest struct {
	Format      string    `json:"format"`
	Version     int       `json:"version"`
	AppVersion  string    `json:"appVersion"`
	Created     time.Time `json:"created"`
	Credentials bool      `json:"credentials"`
	Groups      []string  `json:"groups,omitempty"`
}
type migrationSummary struct {
	Accounts int `json:"accounts"`
	Boards   int `json:"boards"`
	Notices  int `json:"notices"`
	Entries  int `json:"entries"`
	Profiles int `json:"profiles"`
}
type migrationDates struct {
	IDs   map[string]int64
	Files map[string]int64
}

func migrationLimit(name string) int64 {
	switch name {
	case "manifest.json":
		return 4096
	case "credentials.bin":
		return 8 << 20
	case "network.bin":
		return 16 << 20
	}
	if containsString(migrationFiles, name) {
		return migrationJSON
	}
	if m := migrationBoardPath.FindStringSubmatch(name); m != nil {
		if m[2] == "photo" {
			return boardMaxPhoto
		}
		if m[2] == "board.json" {
			return boardMaxMeta + 1<<20
		}
		return boardMaxThumb
	}
	if migrationAssets.MatchString(name) {
		return 8 << 20
	}
	return 0
}

func migrationCrypt(data []byte, password, purpose string, encrypt bool) ([]byte, error) {
	if len(password) < 8 || len(password) > 1024 {
		return nil, errors.New("迁移口令需要 8 至 1024 字节")
	}
	const header = 16 + 12
	var prefix []byte
	if encrypt {
		prefix = make([]byte, header)
		if _, err := rand.Read(prefix); err != nil {
			return nil, err
		}
	} else {
		if len(data) < header+16 {
			return nil, errors.New("加密凭证不完整")
		}
		prefix, data = data[:header], data[header:]
	}
	key, err := pbkdf2.Key(sha256.New, password, prefix[:16], 600000, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	aad := []byte("vrc-library/migration/1/" + purpose)
	if encrypt {
		return g.Seal(prefix, prefix[16:], data, aad), nil
	}
	plain, err := g.Open(nil, prefix[16:], data, aad)
	if err != nil {
		return nil, errors.New("迁移口令不正确或凭证已损坏")
	}
	return plain, nil
}

func migrationRead(path string, max int64) ([]byte, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("文件类型或大小不支持")
	}
	return os.ReadFile(path)
}

// A live export runs under boardsMu for the paired photos and layouts. Other stores
// publish complete files with atomic renames. Offline exports use the same format.
func exportMigration(dir string, dst io.Writer, password, sourceVersion string, groups []string, https *httpsManager) error {
	if groups == nil {
		groups = defaultMigrationGroups(password != "")
	}
	if err := validateMigrationGroups(groups); err != nil {
		return err
	}
	credentials := containsString(groups, "credentials")
	network := containsString(groups, "network")
	if (credentials || network) != (password != "") {
		return errors.New("选择加密项目时需要设置迁移口令")
	}
	manifest := migrationManifest{Format: "vrc-library-migration", Version: 2, AppVersion: sourceVersion, Created: time.Now().UTC(), Credentials: credentials, Groups: groups}
	// A full export without HTTPS is readable by the original migration tool.
	if !network && len(groups) == len(defaultMigrationGroups(credentials)) {
		manifest.Version, manifest.Groups = 1, nil
	}
	zw := zip.NewWriter(dst)
	var total int64
	add := func(name string, r io.Reader) error {
		limit := migrationLimit(name)
		if limit == 0 {
			return errors.New("未知迁移文件")
		}
		method := uint16(zip.Deflate)
		if strings.HasPrefix(name, "shop-images/") || strings.HasSuffix(name, "/photo") || strings.HasSuffix(name, "/thumb") || name == "credentials.bin" {
			method = zip.Store
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			return err
		}
		n, err := io.Copy(w, io.LimitReader(r, min(limit, migrationMax-total)+1))
		total += n
		if n > limit || total > migrationMax {
			return errors.New("迁移数据过大")
		}
		return err
	}
	put := func(name string, v any) error {
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		return add(name, bytes.NewReader(b))
	}
	if err := put("manifest.json", manifest); err != nil {
		return err
	}
	for _, name := range migrationFiles {
		if name == "migration-dates.json" || !migrationIncludes(groups, name) {
			continue
		}
		b, err := migrationRead(filepath.Join(dir, name), migrationJSON)
		if os.IsNotExist(err) && name != "accounts.json" {
			continue
		}
		if err != nil {
			return err
		}
		if name == "accounts.json" {
			var store accountStore
			if err = json.Unmarshal(b, &store); err != nil {
				return err
			}
			if err = checkMigrationAccounts(&store); err != nil {
				return err
			}
			store.Spells = nil
			store.AdminSig = ""
			store.Imported = false
			b, err = json.Marshal(&store)
			if err != nil {
				return err
			}
		}
		if err = add(name, bytes.NewReader(b)); err != nil {
			return err
		}
	}
	if containsString(groups, "records") {
		dates := migrationDates{map[string]int64{}, map[string]int64{}}
		if b, err := migrationRead(filepath.Join(dir, "index.json"), migrationJSON); err == nil {
			var idx Index
			if err = json.Unmarshal(b, &idx); err != nil {
				return err
			}
			for _, it := range idx.Items {
				if it != nil && it.Added != 0 {
					dates.IDs[it.ID] = it.Added
					if k := contentKey(it); k != "" {
						dates.Files[k] = it.Added
					}
				}
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := put("migration-dates.json", dates); err != nil {
			return err
		}
	}
	for _, folder := range migrationDirs {
		if !migrationIncludes(groups, folder) {
			continue
		}
		base := filepath.Join(dir, folder)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if path == base && os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if migrationLimit(name) == 0 {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("迁移文件不是普通文件 %s", name)
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			return add(name, f)
		})
		if err != nil {
			return err
		}
	}
	if credentials {
		secret := map[string]json.RawMessage{}
		for _, name := range migrationSecrets {
			b, err := migrationRead(filepath.Join(dir, name), 1<<20)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if name == "booth-accounts.json" || name == "booth-account.json" {
				b, _, err = (&library{dataDir: dir}).decodeStoreConfig(name, b)
				if err != nil {
					return err
				}
			}
			secret[name] = b
		}
		b, err := json.Marshal(secret)
		if err != nil {
			return err
		}
		b, err = migrationCrypt(b, password, "credentials", true)
		if err != nil {
			return err
		}
		if err = add("credentials.bin", bytes.NewReader(b)); err != nil {
			return err
		}
	}
	if network {
		b, err := readMigrationNetwork(dir, https)
		if err != nil {
			return err
		}
		b, err = migrationCrypt(b, password, "network", true)
		if err != nil {
			return err
		}
		if err = add("network.bin", bytes.NewReader(b)); err != nil {
			return err
		}
	}
	return zw.Close()
}

func checkMigrationAccounts(s *accountStore) error {
	seen := map[string]bool{}
	admin := false
	for _, a := range s.Accounts {
		if a == nil || validName(a.Name) != nil || seen[strings.ToLower(a.Name)] || (a.Role != roleAdmin && a.Role != roleMember && a.Role != roleGuest) {
			return errors.New("账号信息无效或重复")
		}
		seen[strings.ToLower(a.Name)] = true
		salt, e := base64.StdEncoding.DecodeString(a.Salt)
		hash, h := base64.StdEncoding.DecodeString(a.Hash)
		if e != nil || h != nil || len(salt) == 0 || len(hash) != 32 || a.Iter < 1 || a.Iter > 2000000 {
			return errors.New("账号密码校验信息无效")
		}
		if a.Role == roleAdmin && !a.Disabled {
			admin = true
		}
	}
	if !admin {
		return errors.New("迁移包需要包含可登录的管理员")
	}
	return nil
}

func inspectMigrationFile(name, path, bootstrapSig string, summary *migrationSummary) error {
	// Photos and shop images are served by their existing image endpoints.
	if strings.HasPrefix(name, "intros/") {
		return nil
	}
	if !strings.HasSuffix(name, ".json") {
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		var buf [512]byte
		n, _ := io.ReadFull(f, buf[:])
		if !strings.HasPrefix(http.DetectContentType(buf[:n]), "image/") {
			return errors.New("无效的搭配或商店图片")
		}
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	switch name {
	case "accounts.json":
		var s accountStore
		if err = json.Unmarshal(b, &s); err != nil {
			return err
		}
		if err = checkMigrationAccounts(&s); err != nil {
			return err
		}
		s.Spells = nil
		s.AdminSig = bootstrapSig
		s.Imported = true
		summary.Accounts = len(s.Accounts)
		return writeJSONAtomic(path, &s)
	case "settings.json":
		var cfg settings
		if err = json.Unmarshal(b, &cfg); err != nil {
			return err
		}
		for _, id := range cfg.BoothBinds {
			if id != "" && !numericBooth.MatchString(id) {
				return errors.New("BOOTH 绑定编号无效")
			}
		}
		return nil
	case "booth.json":
		var v map[string]*boothInfo
		if err = json.Unmarshal(b, &v); err != nil {
			return err
		}
		for id, info := range v {
			if info == nil || !numericBooth.MatchString(id) {
				return errors.New("BOOTH 缓存编号无效")
			}
		}
		return nil
	case "moves.json":
		var moves []*moveBatch
		if err = json.Unmarshal(b, &moves); err != nil {
			return err
		}
		for _, m := range moves {
			if m == nil || m.Root < 0 {
				return errors.New("移动记录无效")
			}
			paths := append([]string{m.Target, m.CreatedDir}, m.RemovedDirs...)
			for _, it := range m.Items {
				for _, e := range it.Entries {
					paths = append(paths, e.From, e.To)
				}
			}
			for _, p := range paths {
				if p != "" && (!fs.ValidPath(p) || strings.ContainsAny(p, "\\:")) {
					return errors.New("移动记录目录无效")
				}
			}
		}
		return nil
	case "migration-dates.json":
		return json.Unmarshal(b, &migrationDates{})
	case "contrib.json":
		var s contribFile
		err = json.Unmarshal(b, &s)
		summary.Entries = len(s.Entries)
		return err
	case "notices.json":
		var n []*notice
		err = json.Unmarshal(b, &n)
		summary.Notices = len(n)
		for _, v := range n {
			if v == nil {
				return errors.New("公告无效")
			}
		}
		return err
	case "part-profiles.json":
		var p map[string]*partProfile
		err = json.Unmarshal(b, &p)
		summary.Profiles = len(p)
		return err
	}
	var board savedBoard
	if err = json.Unmarshal(b, &board); err != nil {
		return err
	}
	m := migrationBoardPath.FindStringSubmatch(name)
	if m == nil || board.ID != m[1] {
		return errors.New("搭配编号不符")
	}
	cleanBoard(&board)
	summary.Boards++
	return writeJSONAtomic(path, &board)
}

func stageMigration(archive, dir, password, bootstrapSig string) (s migrationSummary, manifest migrationManifest, err error) {
	z, e := zip.OpenReader(archive)
	if e != nil {
		return s, manifest, errors.New("请选择素材库导出的迁移 ZIP")
	}
	defer z.Close()
	seen := map[string]bool{}
	var total uint64
	if len(z.File) > 200000 {
		return s, manifest, errors.New("迁移文件数量过多")
	}
	for _, f := range z.File {
		name := f.Name
		limit := migrationLimit(name)
		total += f.UncompressedSize64
		if limit == 0 || seen[name] || !f.Mode().IsRegular() || f.UncompressedSize64 > uint64(limit) || total > uint64(migrationMax) {
			return s, manifest, errors.New("迁移包包含未知、重复或过大的文件")
		}
		seen[name] = true
		if name == "manifest.json" || name == "credentials.bin" || name == "network.bin" {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return s, manifest, e
		}
		if e = extractMigrationFile(f, path); e != nil {
			return s, manifest, e
		}
		if e = inspectMigrationFile(name, path, bootstrapSig, &s); e != nil {
			return s, manifest, fmt.Errorf("无法校验 %s：%w", name, e)
		}
	}
	if !seen["manifest.json"] {
		return s, manifest, errors.New("迁移包缺少清单")
	}
	for name := range seen {
		if strings.HasPrefix(name, "boards/") {
			base := name[:strings.LastIndexByte(name, '/')+1]
			if !seen[base+"board.json"] || !seen[base+"photo"] {
				return s, manifest, errors.New("搭配缺少底图或编辑数据")
			}
		}
	}
	read := func(name string) ([]byte, error) {
		f, e := z.Open(name)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, migrationLimit(name)+1))
	}
	b, e := read("manifest.json")
	if e != nil {
		return s, manifest, e
	}
	if json.Unmarshal(b, &manifest) != nil || manifest.Format != "vrc-library-migration" || manifest.Credentials != seen["credentials.bin"] {
		return s, manifest, errors.New("迁移包版本或凭证清单无效")
	}
	switch manifest.Version {
	case 1:
		if manifest.Groups != nil {
			return s, manifest, errors.New("旧版迁移包范围无效")
		}
		manifest.Groups = defaultMigrationGroups(manifest.Credentials)
	case 2:
		if e = validateMigrationGroups(manifest.Groups); e != nil {
			return s, manifest, e
		}
	default:
		return s, manifest, errors.New("不支持此迁移包版本")
	}
	for name := range seen {
		if name != "manifest.json" && !migrationIncludes(manifest.Groups, name) {
			return s, manifest, errors.New("迁移包包含所选范围之外的文件")
		}
	}
	for _, name := range []string{"accounts.json", "credentials.bin", "network.bin", "migration-dates.json"} {
		if migrationIncludes(manifest.Groups, name) && !seen[name] {
			return s, manifest, fmt.Errorf("迁移包缺少 %s", name)
		}
	}
	if manifest.Credentials {
		b, e = read("credentials.bin")
		if e != nil {
			return s, manifest, e
		}
		b, e = migrationCrypt(b, password, "credentials", false)
		if e != nil {
			return s, manifest, e
		}
		var secrets map[string]json.RawMessage
		if e = json.Unmarshal(b, &secrets); e != nil {
			return s, manifest, e
		}
		for name, value := range secrets {
			if !containsString(migrationSecrets, name) || len(value) > 1<<20 {
				return s, manifest, errors.New("凭证文件无效")
			}
			if e = os.WriteFile(filepath.Join(dir, name), value, 0600); e != nil {
				return s, manifest, e
			}
		}
	}
	if seen["network.bin"] {
		b, e = read("network.bin")
		if e != nil {
			return s, manifest, e
		}
		b, e = migrationCrypt(b, password, "network", false)
		if e != nil {
			return s, manifest, e
		}
		if e = stageMigrationNetwork(dir, b); e != nil {
			return s, manifest, e
		}
	}
	return s, manifest, nil
}
func extractMigrationFile(f *zip.File, path string) error {
	in, e := f.Open()
	if e != nil {
		return e
	}
	defer in.Close()
	out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	n, e := io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
	c := out.Close()
	if e != nil {
		return e
	}
	if n != int64(f.UncompressedSize64) {
		return errors.New("迁移文件长度不符")
	}
	return c
}
