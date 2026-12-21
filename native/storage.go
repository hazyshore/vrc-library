package main

import (
	"context"
	"io/fs"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
)

type storageAmount struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
}

type storageReport struct {
	Parts   map[string]storageAmount `json:"parts"`
	Skipped int                      `json:"skipped"`
	Local   bool                     `json:"local"`
}

func (lib *library) handleStorage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	report := lib.measureStorage(r.Context())
	// The same desktop library can also be served on a separate LAN port.
	report.Local = lib.https != nil && lib.https.desktopHTTP != nil && r.Host == lib.listen
	if r.Context().Err() == nil {
		writeJSON(w, http.StatusOK, report)
	}
}

func storagePathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// 对应 archiveFolder 的整件素材和同名配对两种目录。其他 @ 目录仍然跳过。
func storageProductFolder(name string) bool {
	return name == "@商品资料" || strings.HasPrefix(name, "@") && strings.HasSuffix(name, "-商品资料")
}

// Walk each configured directory once, even if a root contains another root
// or the application data directory. Never descend through links inside it.
func (lib *library) measureStorage(ctx context.Context) storageReport {
	report := storageReport{Parts: make(map[string]storageAmount)}
	roots := make(map[string]string)
	dataKey := ""
	importCache := ""
	for i, dir := range append([]string{lib.dataDir}, lib.rootPaths()...) {
		if ctx.Err() != nil {
			return report
		}
		if dir == "" {
			continue
		}
		path, err := filepath.Abs(dir)
		if err == nil {
			path, err = filepath.EvalSymlinks(path)
		}
		if err != nil {
			report.Skipped++
			continue
		}
		key := storagePathKey(path)
		roots[key] = path
		if i == 0 {
			dataKey = key
			// The Windows launcher stores packages for every library beside local/.
			if lib.rootPickerKey != "" && filepath.Base(path) == "local" {
				importCache = storagePathKey(filepath.Join(filepath.Dir(path), "cache"))
			}
		}
	}
	for key, root := range roots {
		if ctx.Err() != nil {
			break
		}
		if importCache != "" && insideRoot(importCache, root) {
			continue
		}
		// WalkDir 深度优先遍历，在同一轮统计离线文件，不按清单中的链接重复计数。
		var productDir string
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				report.Skipped++
				return nil
			}
			if path == root {
				if !entry.IsDir() {
					report.Skipped++
				}
				return nil
			}
			if entry.IsDir() {
				dirKey := storagePathKey(path)
				if dirKey == importCache || roots[dirKey] != "" {
					return filepath.SkipDir
				}
			}
			rel := strings.TrimPrefix(path[len(root):], string(filepath.Separator))
			first, _, _ := strings.Cut(rel, string(filepath.Separator))
			group := ""
			if key == dataKey {
				group = storageAppPart(first)
			} else {
				if productDir != "" && !strings.HasPrefix(path, productDir) {
					productDir = ""
				}
				switch {
				case first == trashDirName:
					group = "trash"
				case first == backupDirName || first == ".vrc-library-test":
					group = "backups"
				case first == uploadDirName || first == ".vrc-BOOTH下载中" || strings.HasPrefix(first, ".vrc-netdisk-"):
					group = "transfers"
				case productDir != "":
					name := path[len(productDir):]
					if entry.IsDir() {
						if name == "images" {
							return nil
						}
						return filepath.SkipDir
					}
					image := strings.HasPrefix(name, "images"+string(filepath.Separator)) && !skipName(entry.Name()) && imageExts[strings.ToLower(filepath.Ext(name))]
					if name != archiveMarker && name != archiveNote && !image {
						return nil
					}
					group = "productOffline"
				case entry.IsDir() && storageProductFolder(entry.Name()):
					productDir = path + string(filepath.Separator)
					return nil
				case skipName(entry.Name()):
					if entry.IsDir() {
						return filepath.SkipDir
					}
					return nil
				default:
					group = storageAssetPart(entry.Name())
				}
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				report.Skipped++
				return nil
			}
			if info.Mode().IsRegular() {
				amount := report.Parts[group]
				amount.Bytes += info.Size()
				amount.Files++
				report.Parts[group] = amount
			}
			return nil
		})
	}
	return report
}

func storageAppPart(name string) string {
	switch name {
	case "thumbs":
		return "thumbnails"
	case "package-previews", "source-previews":
		return "previews"
	case "booth.json", "intros":
		return "booth"
	case "index.json", "listings.json.gz", "guid-index.json.gz", "part-profiles.json":
		return "indexes"
	case "boards", "shop-images":
		return "boards"
	default:
		return "app"
	}
}

func storageAssetPart(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".unitypackage":
		return "unity"
	case ".vrca", ".vrcw", ".fbx", ".blend", ".vrm", ".obj", ".glb", ".gltf", ".prefab":
		return "models"
	case ".psd", ".tga", ".bmp", ".tiff", ".tif", ".exr", ".hdr":
		return "images"
	}
	if imageExts[ext] {
		return "images"
	}
	if archiveExts[ext] || volumeExt.MatchString(name) {
		return "archives"
	}
	return "misc"
}
