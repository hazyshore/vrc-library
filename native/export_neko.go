package main

import (
	"encoding/hex"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
)

func nekoPath(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.ContainsAny(part, "<>:\"|?*") || strings.IndexFunc(part, unicode.IsControl) >= 0 || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || len(utf16.Encode([]rune(part))) > 255 {
			return false
		}
		stem, _, _ := strings.Cut(strings.ToUpper(part), ".")
		switch stem {
		case "CON", "PRN", "AUX", "NUL", "CLOCK$", "CONIN$", "CONOUT$":
			return false
		}
		if len([]rune(stem)) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && strings.ContainsAny(stem[3:], "123456789¹²³") {
			return false
		}
	}
	return true
}

func nekoCategory(category string) string {
	switch category {
	case "Base", "Clothes", "Hair", "Accessory", "Texture", "Motion", "Tool", "Shader", "Gimmick", "World", "Udon":
		return category
	case "本体", "模型", "素体":
		return "Base"
	case "服装", "衣服", "衣装":
		return "Clothes"
	case "头发", "发型", "髪型":
		return "Hair"
	case "配件", "饰品":
		return "Accessory"
	case "贴图", "纹理":
		return "Texture"
	case "动作", "动画":
		return "Motion"
	case "工具":
		return "Tool"
	case "世界":
		return "World"
	}
	return "NonVRChat"
}

func nekoPayload(root, rel string) string {
	return "payload/" + hex.EncodeToString([]byte(root)) + "/" + rel
}

func (t *targetWriter) neko() error {
	// A new library has no sync history. This is Automerge.save(Automerge.init())
	// from @automerge/automerge. The app applies the portable records on restore.
	const emptyDoc = "856f4a83b81a9544000400000000"
	data, _ := hex.DecodeString(emptyDoc)
	root := targetUUID("neko-root")
	records := map[string][]targetRecord{}
	for _, kind := range strings.Fields("product overlay acquisition entitlement remote_file artifact account root collection saved_search custom_category preferences source_coverage") {
		records[kind] = []targetRecord{}
	}
	records["root"] = []targetRecord{{"id": root, "label": "VRC Library", "status": "needsMapping"}}
	inventory := []targetRecord{}
	media := []string{}
	images := map[string]bool{}
	add := func(id, rel, hash string, size int64) {
		inventory = append(inventory, targetRecord{"rootId": id, "relativePath": rel, "archivePath": nekoPayload(id, rel), "hash": hash, "sizeBytes": size, "isDirectory": false})
	}
	for i := range t.plan.Assets {
		a := &t.plan.Assets[i]
		id := "local:" + targetUUID(a.ID)
		dir := a.Folder
		ids := []string{}
		for j := range a.Files {
			f := &a.Files[j]
			rel := dir + "/" + f.Name
			if err := t.write(t.z, a.Root, path.Join(a.base, f.Name), nekoPayload(root, rel), f); err != nil {
				return err
			}
			add(root, rel, f.Hash, f.Size)
			fileID := "local-file:" + sha256Hex(id+"/"+f.Name)
			ids = append(ids, fileID)
			revision := "sha256:" + f.Hash
			records["remote_file"] = append(records["remote_file"], targetRecord{"id": fileID, "name": path.Base(f.Name), "originKind": "local",
				"productId": id, "provider": "local", "revision": revision, "sizeBytes": f.Size})
			records["artifact"] = append(records["artifact"], targetRecord{"id": sha256Hex(fileID + "\x00" + revision), "fileId": fileID, "productId": id, "rootId": root,
				"productDirectory": dir, "relativePath": rel, "originalAvailable": true, "status": "ready", "revision": revision, "hash": f.Hash, "sizeBytes": f.Size})
		}
		stamp := a.addedTime().Format(time.RFC3339)
		product := targetRecord{"id": id, "title": a.Name, "sourceTitle": a.Name, "provider": "local", "store": "Local Files", "custom": true,
			"category": nekoCategory(a.Category), "shop": a.Creator, "sourceUrl": nil, "tags": a.labels(), "importedAt": stamp, "acquiredAt": stamp, "acquired": stamp,
			"localManifest": targetRecord{"complete": true, "directories": []string{}, "fileIds": ids, "productDirectory": dir, "rootId": root}}
		if a.Booth != "" {
			product["sourceUrl"] = a.Booth
		}
		overlay := targetRecord{"id": id, "note": a.Note, "ownedAvatars": append([]string{}, a.Avatars...)}
		if b := t.thumbnail(a); len(b) > 0 {
			hash := sha256Hex(string(b))
			rel := "media/" + hash + ".jpg"
			if !images[rel] {
				if err := t.put(nekoPayload("__media", rel), b); err != nil {
					return err
				}
				images[rel] = true
				add("__media", rel, hash, int64(len(b)))
				media = append(media, rel)
			}
			overlay["thumbnailPath"] = rel
			product["thumbnailPath"] = rel
		}
		records["product"] = append(records["product"], product)
		records["overlay"] = append(records["overlay"], overlay)
		records["acquisition"] = append(records["acquisition"], targetRecord{"id": "local-import-fingerprint:" + sha256Hex(id), "productId": id,
			"importedAt": stamp, "observationKind": "localImport", "provider": "local", "source": "local"})
	}
	catalog := targetRecord{"format": "NekoNekoAsset", "version": 1, "complete": true, "credentialsIncluded": false, "devicePathsIncluded": false, "media": media,
		"records": records, "syncSnapshot": targetRecord{"version": 1, "encoding": "hex", "data": emptyDoc, "sha256": sha256Hex(string(data))}}
	return t.json("manifest.json", targetRecord{"format": "NekoNekoAsset.full-backup", "version": 1, "catalogue": catalog, "inventory": inventory})
}
