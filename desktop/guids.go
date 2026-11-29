package main

// 哪个 GUID 属于哪个 VPM 包（着色器、脚本）：素材缺的引用对上这张表，就知道该装什么。
//   1. 内置的表 vpm-guids.json（scripts/gen_vpm_guids.py 从 lilToon、Poiyomi、Modular Avatar、VRChat SDK 等包里提取）；
//   2. 再扫本机 vrc-get 的包缓存（Repos\包名\vrc-get-包名-版本.zip，装过的每个版本都在），装过的包都认得，按文件大小和修改时间缓存。
// 包在哪个仓库：缓存里有这个包的仓库就能直接装；没有的，用内置表里记的仓库地址提示添加。

import (
	"archive/zip"
	_ "embed"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed vpm-guids.json
var vpmGUIDTable []byte

type knownPackage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Repo string `json:"repo,omitempty"` // 要添加的仓库（VRChat 官方的为空：内置）
}

// An overlapping GUID cannot identify which package the author intended.
func recordGUID(owners map[string]knownPackage, guid string, pkg knownPackage) {
	if old, ok := owners[guid]; !ok {
		owners[guid] = pkg
	} else if old.ID != pkg.ID {
		owners[guid] = knownPackage{}
	}
}

var guidKinds = []string{".shader", ".cs", ".dll", ".cginc", ".hlsl", ".compute", ".shadergraph"}

type zipGUIDs struct {
	size  int64
	mtime time.Time
	guids []string
	name  string
}

var guidCache = struct {
	sync.Mutex
	zips map[string]zipGUIDs
}{zips: map[string]zipGUIDs{}}

// knownGUIDs：GUID → 包。
func knownGUIDs() map[string]knownPackage {
	out := map[string]knownPackage{}
	var table map[string]struct {
		Name  string   `json:"name"`
		Repo  string   `json:"repo"`
		GUIDs []string `json:"guids"`
	}
	_ = json.Unmarshal(vpmGUIDTable, &table)
	repos := map[string]string{}
	for id, p := range table {
		repos[id] = p.Repo
		for _, g := range p.GUIDs {
			recordGUID(out, g, knownPackage{ID: id, Name: p.Name, Repo: p.Repo})
		}
	}
	root := filepath.Join(os.Getenv("LOCALAPPDATA"), "VRChatCreatorCompanion", "Repos")
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		if !d.IsDir() || !packageName.MatchString(d.Name()) {
			continue
		}
		zips, _ := filepath.Glob(filepath.Join(root, d.Name(), "*.zip"))
		for _, z := range zips {
			info, err := os.Stat(z)
			if err != nil {
				continue
			}
			guidCache.Lock()
			c, ok := guidCache.zips[z]
			guidCache.Unlock()
			if !ok || c.size != info.Size() || !c.mtime.Equal(info.ModTime()) {
				c = zipGUIDs{size: info.Size(), mtime: info.ModTime()}
				c.name, c.guids = readZipGUIDs(z)
				guidCache.Lock()
				guidCache.zips[z] = c
				guidCache.Unlock()
			}
			for _, g := range c.guids {
				recordGUID(out, g, knownPackage{ID: d.Name(), Name: c.name, Repo: repos[d.Name()]})
			}
		}
	}
	for guid, pkg := range out {
		if pkg.ID == "" {
			delete(out, guid)
		}
	}
	return out
}

// readZipGUIDs：VPM 包 zip 里着色器 / 脚本的 GUID 和 package.json 的显示名。
func readZipGUIDs(file string) (string, []string) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", nil
	}
	defer z.Close()
	var name string
	var out []string
	for _, f := range z.File {
		if f.Name == "package.json" {
			if rc, err := f.Open(); err == nil {
				var p struct {
					DisplayName string `json:"displayName"`
				}
				_ = json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&p)
				rc.Close()
				name = p.DisplayName
			}
			continue
		}
		base, ok := strings.CutSuffix(f.Name, ".meta")
		if !ok || f.UncompressedSize64 > 64<<10 || !hasKind(base) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		buf := make([]byte, 256)
		n, _ := io.ReadFull(rc, buf)
		rc.Close()
		if m := guidRef.FindSubmatch(buf[:n]); m != nil {
			out = append(out, string(m[1]))
		}
	}
	return name, out
}

func hasKind(name string) bool {
	lower := strings.ToLower(name)
	for _, k := range guidKinds {
		if strings.HasSuffix(lower, k) {
			return true
		}
	}
	return false
}
