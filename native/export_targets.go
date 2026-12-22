package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"golang.org/x/image/draw"
)

type exportTarget struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Help        string `json:"help"`
	Destination bool   `json:"destination,omitempty"`
}

var exportTargets = []exportTarget{
	{"portable", "通用 ZIP", "每件素材单独存放，附带 CSV 清单和 JSON 索引。可在另一套 VRC 素材库中直接迁入。", false},
	{"vrcal", "VRCAL", "解压到下方填写的位置，再在 VRCAL 的「设置与备份」中导入 VRCAL.vrclib.json。素材放在 assets 目录，请与 VRCAL 数据和备份目录分开。", true},
	{"miovrca", "MioVRCA", "解压后，在「设置 → AI 与工具 → KonoAsset → 导入素材信息」选择 MioVRCA-KonoAsset 文件夹。将其加入素材库后保留此目录。", false},
	{"itemmanager", "ItemManager", "解压到下方位置。新库请退出软件后将 data/items.json 放入新库的 data 目录，保留解压目录。已有库请用「导入」选择 Items 文件夹，仅登记原件，不要覆盖现有索引。", true},
	{"avatarvault", "AvatarVault", "在 AvatarVault 中从备份导入合并。单件多文件会打成一个 ZIP，保留内部路径。大包可解压后选择含 index.json 的目录。", false},
	{"konoasset", "KonoAsset", "在 KonoAsset 的数据导入中直接选择此 ZIP。按分类写入角色、穿戴、世界物件或其他素材记录。", false},
	{"hoard", "Hoard Asset Manager", "解压后，在 Hoard 的 KonoAsset 导入入口选择 Hoard-KonoAsset 文件夹。Hoard 会读取标签、备注和图片，并可能原地引用这些文件，请保留该目录。", false},
	{"avatance", "Avatance", "解压后把 Avatance 文件夹拖入应用，核对商品与版本并批量登记。每件素材对应一个 ZIP 或 unitypackage。附带资料供核对，不会自动写入商品字段。", false},
	{"nekonekoasset", "NekoNekoAsset", "完整恢复包。请在空白测试库的存储设置中选择恢复 ZIP。恢复会替换目标库记录，请勿直接恢复到已有库。", false},
	{"libmanor", "LibManor", "解压后在「インポート → 管理・詳細 → JSON ファイルから読み込む」导入 booth-export.json，再扫描 Library 文件夹。没有 BOOTH 编号时只需扫描目录。", false},
}

func (p *portablePlan) chooseTarget(sel exportSelection) error {
	p.target = firstNonEmpty(sel.Target, "portable")
	for _, t := range exportTargets {
		if t.ID != p.target {
			continue
		}
		if t.Destination {
			// A path on the receiving computer, never used to open server files.
			dir := strings.ReplaceAll(strings.TrimSpace(sel.Destination), "\\", "/")
			drive := len(dir) >= 3 && dir[1:3] == ":/" && (dir[0] >= 'A' && dir[0] <= 'Z' || dir[0] >= 'a' && dir[0] <= 'z')
			unc := strings.HasPrefix(dir, "//")
			tail := dir
			if drive {
				tail = dir[3:]
			} else if unc {
				tail = dir[2:]
			} else if strings.HasPrefix(dir, "/") {
				tail = dir[1:]
			} else {
				return errors.New("请填写目标电脑上的绝对解压路径")
			}
			tail = strings.TrimSuffix(tail, "/")
			if len(dir) > 2048 || tail == "" || unc && strings.Count(tail, "/") < 1 {
				return errors.New("请填写完整的解压目录")
			}
			for _, part := range strings.Split(tail, "/") {
				if part == "." || part == ".." || part == "" || strings.ContainsAny(part, ":*?\"<>|") || strings.IndexFunc(part, unicode.IsControl) >= 0 {
					return errors.New("解压目录中有无效字符或路径片段")
				}
			}
			p.destination = strings.TrimSuffix(dir, "/")
		}
		return nil
	}
	return errors.New("未知的迁出格式")
}

func (p *portablePlan) checkTarget() error {
	switch p.target {
	case "libmanor":
		ids := map[string]bool{}
		unlinked := 0
		for _, a := range p.Assets {
			if a.Booth == "" {
				unlinked++
			} else {
				ids[a.Booth] = true
			}
		}
		p.notice = fmt.Sprintf("可导入 %d 个 BOOTH 商品，%d 件仅保留本地文件。", len(ids), unlinked)
	case "avatarvault":
		if p.size >= 3900<<20 {
			p.notice = "请先解压，再用 AvatarVault 导入文件夹。"
		}
	case "nekonekoasset":
		for _, a := range p.Assets {
			seen := map[string]bool{}
			for _, f := range a.Files {
				key := strings.ToLower(f.Name)
				if seen[key] || !nekoPath(f.Name) {
					return fmt.Errorf("NekoNekoAsset 无法还原此文件名或存在大小写冲突：%s", f.Name)
				}
				seen[key] = true
			}
		}
		p.notice = "仅在空白库恢复，避免替换已有记录。"
	}
	return nil
}

type targetWriter struct {
	ctx     context.Context
	z       *zip.Writer
	plan    *portablePlan
	dataDir string
	write   func(*zip.Writer, int, string, string, *portableFile) error
}

func (t *targetWriter) generate() error {
	switch t.plan.target {
	case "konoasset", "miovrca", "hoard":
		return t.kono()
	case "avatarvault":
		return t.vault()
	case "itemmanager", "libmanor", "vrcal":
		return t.catalog()
	case "avatance":
		return t.avatance()
	case "nekonekoasset":
		return t.neko()
	}
	return errors.New("未知格式")
}

func (t *targetWriter) json(name string, value any) error {
	w, err := t.z.Create(name)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(value)
}

func (t *targetWriter) originals(z *zip.Writer, a *portableAsset, prefix string) error {
	for i := range a.Files {
		f := &a.Files[i]
		if err := t.write(z, a.Root, path.Join(a.base, f.Name), prefix+f.Name, f); err != nil {
			return err
		}
	}
	return nil
}

func (t *targetWriter) put(name string, b []byte) error {
	w, err := t.z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

func (t *targetWriter) instructions() error {
	for _, target := range exportTargets {
		if target.ID == t.plan.target {
			return t.put("导入说明.txt", []byte("\ufeff"+target.Name+"\r\n"+target.Help+"\r\n"))
		}
	}
	return nil
}

// Keep target-generated thumbnails separate from the untouched original files.
func (t *targetWriter) thumbnail(a *portableAsset) []byte {
	if a.Cover == "" || t.ctx.Err() != nil {
		return nil
	}
	dir, rel := t.dataDir, a.cachedCover
	if rel == "" {
		dir = t.plan.roots[a.Root]
		rel = path.Join(a.base, strings.TrimPrefix(a.Cover, a.Folder+"/files/"))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	st, err := exportLstat(root, rel)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 24<<20 {
		return nil
	}
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxThumbPixels {
		return nil
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	select {
	case thumbSlots <- struct{}{}:
		defer func() { <-thumbSlots }()
	case <-t.ctx.Done():
		return nil
	}
	src, _, err := image.Decode(io.LimitReader(f, 24<<20))
	if err != nil {
		return nil
	}
	dim := max(640, cfg.Width, cfg.Height)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*640/dim), max(1, cfg.Height*640/dim)))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var b bytes.Buffer
	if jpeg.Encode(&b, dst, &jpeg.Options{Quality: 85}) != nil {
		return nil
	}
	return b.Bytes()
}

func targetUUID(s string) string {
	h := sha256.Sum256([]byte("vrc-library/" + s))
	h[6] = h[6]&0x0f | 0x50
	h[8] = h[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

func (a *portableAsset) boothID() string {
	return strings.TrimPrefix(a.Booth, "https://booth.pm/ja/items/")
}
func (a *portableAsset) addedTime() time.Time {
	if a.Added > 0 {
		return time.Unix(a.Added, 0).UTC()
	}
	return time.Now().UTC()
}
func (a *portableAsset) labels() []string {
	tags := mergeImportTags(a.Tags, []string{a.Category})
	if a.Favorite {
		tags = mergeImportTags(tags, []string{"收藏"})
	}
	if tags == nil {
		return []string{}
	}
	return tags
}
