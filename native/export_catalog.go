package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
)

type targetRecord map[string]any

// Both Hoard and MioVRCA offer a KonoAsset importer for external libraries.
// Put the data store under a named directory so it can be selected as-is.
func (t *targetWriter) kono() error {
	prefix := map[string]string{"hoard": "Hoard-KonoAsset/", "miovrca": "MioVRCA-KonoAsset/"}[t.plan.target]
	files := []string{"avatars", "avatarWearables", "worldObjects", "otherAssets"}
	groups := map[string][]targetRecord{}
	for i := range t.plan.Assets {
		a := &t.plan.Assets[i]
		id := targetUUID(a.ID)
		if err := t.originals(t.z, a, prefix+"data/"+id+"/"); err != nil {
			return err
		}
		d := targetRecord{"name": a.Name, "creator": a.Creator, "imageFilename": nil, "tags": a.labels(), "memo": a.Note, "boothItemId": nil,
			"dependencies": []string{}, "createdAt": a.addedTime().UnixMilli(), "publishedAt": nil}
		if n, err := strconv.ParseUint(a.boothID(), 10, 64); err == nil {
			d["boothItemId"] = n
		}
		if img := t.thumbnail(a); len(img) > 0 {
			d["imageFilename"] = id + ".jpg"
			if err := t.put(prefix+"images/"+id+".jpg", img); err != nil {
				return err
			}
		}
		entry := targetRecord{"id": id, "description": d, "category": a.Category}
		kind := "otherAssets"
		cat := strings.ToLower(a.Category)
		switch {
		case cat == "本体" || cat == "模型" || cat == "虚拟形象" || cat == "アバター" || cat == "avatar" || cat == "avatars":
			kind = "avatars"
			delete(entry, "category")
		case strings.Contains(cat, "世界") || strings.Contains(cat, "world") || strings.Contains(cat, "ワールド"):
			kind = "worldObjects"
		case len(a.Avatars) > 0 || strings.ContainsAny(cat, "衣服饰髪发靴") || strings.Contains(cat, "hair") || strings.Contains(cat, "accessor") || strings.Contains(cat, "cloth"):
			kind = "avatarWearables"
			entry["supportedAvatars"] = append([]string{}, a.Avatars...)
		}
		groups[kind] = append(groups[kind], entry)
	}
	for _, name := range files {
		data := groups[name]
		if data == nil {
			data = []targetRecord{}
		}
		if err := t.json(prefix+"metadata/"+name+".json", targetRecord{"version": 3, "data": data}); err != nil {
			return err
		}
	}
	if prefix != "" {
		return t.instructions()
	}
	return nil
}

func (t *targetWriter) catalog() error {
	rows := []targetRecord{}
	local := []targetRecord{}
	covers := map[string][]byte{}
	coverBytes := 0
	for i := range t.plan.Assets {
		a := &t.plan.Assets[i]
		folder := a.Folder
		id := targetUUID(a.ID)
		if t.plan.target == "itemmanager" {
			folder = "Items/" + path.Base(folder)
		}
		if t.plan.target == "libmanor" {
			key := firstNonEmpty(a.boothID(), "Unlinked")
			folder = "Library/" + key + "/" + path.Base(folder)
		}
		if err := t.originals(t.z, a, folder+"/"); err != nil {
			return err
		}
		img := t.thumbnail(a)
		cover := ""
		if len(img) > 0 {
			cover = "covers/" + id + ".jpg"
			if t.plan.target == "vrcal" && coverBytes+len(img) <= 256<<20 {
				cover = id + ".jpg"
				covers[cover] = img
				coverBytes += len(img)
			} else if err := t.put(cover, img); err != nil {
				return err
			}
		}
		stamp := a.addedTime().Format(time.RFC3339)
		switch t.plan.target {
		case "itemmanager":
			if cover != "" {
				cover = t.plan.destination + "/" + cover
			}
			rows = append(rows, targetRecord{"id": id, "title": a.Name, "creator": a.Creator, "url": a.Booth, "boothItemId": a.boothID(),
				"localPath": t.plan.destination + "/" + folder, "tags": a.labels(), "notes": a.Note, "coverMode": "local", "coverPath": cover, "coverUrl": "", "createdAt": stamp, "updatedAt": stamp})
		case "libmanor":
			local = append(local, targetRecord{"folder": folder, "title": a.Name, "shop": a.Creator, "tags": a.labels(), "note": a.Note, "cover": cover, "boothId": a.boothID()})
			if a.Booth == "" {
				continue
			}
			downloads := []targetRecord{}
			for _, file := range a.Files {
				switch strings.ToLower(path.Ext(file.Name)) {
				case ".zip", ".rar", ".7z", ".unitypackage":
					downloads = append(downloads, targetRecord{"filename": path.Base(file.Name), "sizeBytes": file.Size})
				}
			}
			rows = append(rows, targetRecord{"boothId": a.boothID(), "title": a.Name, "url": a.Booth, "shop": a.Creator, "descriptionSnippet": a.Note,
				"tags": a.labels(), "boothCategoryName": a.Category, "downloads": downloads})
		case "vrcal":
			manual := targetRecord{"title": a.Name, "tags": a.labels(), "avatars": append([]string{}, a.Avatars...), "favorite": a.Favorite, "notes": a.Note, "sourceUrl": a.Booth}
			if covers[cover] != nil {
				manual["coverFile"] = cover
			}
			switch a.Category {
			case "未分类", "模型", "服装", "头发", "饰品", "贴图", "动作", "特效", "工具", "工程":
				manual["category"] = a.Category
			}
			online := targetRecord{"author": a.Creator, "status": "pending"}
			if a.Booth != "" {
				online["url"] = a.Booth
				online["status"] = "matched"
				online["confirmedSource"] = true
			}
			var size int64
			for _, f := range a.Files {
				size += f.Size
			}
			rows = append(rows, targetRecord{"id": id, "name": a.Name, "path": t.plan.destination + "/" + folder, "kind": "folder",
				"group": firstNonEmpty(a.Category, "导入"), "size": size, "manual": manual, "online": online, "createdAt": stamp})
		}
	}
	if err := t.instructions(); err != nil {
		return err
	}
	switch t.plan.target {
	case "itemmanager":
		return t.json("data/items.json", rows)
	case "libmanor":
		if err := t.json("本地文件对照.json", local); err != nil {
			return err
		}
		return t.json("booth-export.json", targetRecord{"format": "vrclibman.booth-export", "version": 1, "products": rows})
	default:
		// VRCAL's documented legacy reader accepts v1 without a v2 recovery journal.
		return t.json("VRCAL.vrclib.json", targetRecord{"format": "vrchat-asset-library", "version": 1, "exportedAt": time.Now().UTC(),
			"settings": targetRecord{"roots": []string{t.plan.destination + "/assets"}}, "assets": rows, "covers": covers, "collections": []string{}})
	}
}

// Emit one archive per item without buffering the contents in memory.
type targetCounter struct {
	io.Writer
	size int64
}

func (c *targetCounter) Write(p []byte) (int, error) {
	n, err := c.Writer.Write(p)
	c.size += int64(n)
	return n, err
}

func (t *targetWriter) bundle(a *portableAsset, name string) (string, int64, error) {
	dst, err := t.z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	count := &targetCounter{Writer: io.MultiWriter(dst, h)}
	inner := zip.NewWriter(count)
	if err = t.originals(inner, a, ""); err != nil {
		return "", 0, err
	}
	if err = inner.Close(); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), count.size, nil
}

func (t *targetWriter) vault() error {
	items := []targetRecord{}
	categories := []targetRecord{}
	seen := map[string]bool{}
	for i := range t.plan.Assets {
		a := &t.plan.Assets[i]
		id := sha256Hex("vault/" + a.ID)[:12]
		prefix := "orig/" + id + "/"
		f := &a.Files[0]
		file, kind := prefix+f.Name, "file"
		var sum string
		var size int64
		if len(a.Files) == 1 && !strings.Contains(f.Name, "/") {
			switch strings.ToLower(path.Ext(f.Name)) {
			case ".zip":
				kind = "zip"
			case ".unitypackage":
				kind = "unitypackage"
			}
			if err := t.write(t.z, a.Root, path.Join(a.base, f.Name), file, f); err != nil {
				return err
			}
			sum, size = f.Hash, f.Size
		} else {
			kind, file = "zip", prefix+path.Base(a.Folder)+".zip"
			var err error
			sum, size, err = t.bundle(a, file)
			if err != nil {
				return err
			}
		}
		thumbs := []string{}
		if img := t.thumbnail(a); len(img) > 0 {
			if err := t.put("prev/"+id+"/cover.jpg", img); err != nil {
				return err
			}
			thumbs = append(thumbs, "cover.jpg")
		}
		category := "other"
		if a.Category != "" {
			category = "vrc" + sha256Hex(a.Category)[:10]
			if !seen[category] {
				categories = append(categories, targetRecord{"key": category, "name": a.Category})
				seen[category] = true
			}
		}
		items = append(items, targetRecord{"id": id, "hash": sum, "name": a.Name, "nameSource": "manual", "kind": kind, "category": category,
			"categorySource": "manual", "storedPath": file, "refOnly": false, "originPath": "", "sizeBytes": size, "stats": targetRecord{},
			"thumbs": []string{}, "customThumbs": thumbs, "tags": append([]string{}, a.Tags...), "favorite": a.Favorite, "notes": a.Note,
			"boothUrl": a.Booth, "boothItemId": a.boothID(), "boothShop": a.Creator, "addedAt": a.addedTime().UnixMilli(), "lastUsed": 0})
	}
	return t.json("index.json", targetRecord{"version": 1, "items": items, "collections": []string{}, "categories": categories})
}

func (t *targetWriter) avatance() error {
	index := []targetRecord{}
	for i := range t.plan.Assets {
		a := &t.plan.Assets[i]
		name := "Avatance/" + path.Base(a.Folder)
		f := &a.Files[0]
		ext := strings.ToLower(path.Ext(f.Name))
		if len(a.Files) == 1 && (ext == ".unitypackage" || ext == ".zip") && !strings.Contains(f.Name, "/") {
			name += ext
			if err := t.write(t.z, a.Root, path.Join(a.base, f.Name), name, f); err != nil {
				return err
			}
		} else {
			name += ".zip"
			if _, _, err := t.bundle(a, name); err != nil {
				return err
			}
		}
		cover := ""
		if img := t.thumbnail(a); len(img) > 0 {
			cover = "thumbnails/" + path.Base(a.Folder) + ".jpg"
			if err := t.put(cover, img); err != nil {
				return err
			}
		}
		index = append(index, targetRecord{"file": name, "name": a.Name, "shop": a.Creator, "url": a.Booth, "tags": a.labels(), "note": a.Note, "thumbnail": cover, "avatars": a.Avatars})
	}
	if err := t.json("登记参考.json", index); err != nil {
		return err
	}
	return t.instructions()
}
