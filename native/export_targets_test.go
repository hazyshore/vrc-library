package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDedicatedExports(t *testing.T) {
	root := t.TempDir()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
		t.Fatal(err)
	}
	originals := map[string]string{"Cube.unitypackage": "raw-package", "Group/Sub/Model.prefab": "prefab", "Group/Sub/Model.prefab.meta": "meta", "Group/cover.png": img.String()}
	for name, content := range originals {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lib := newTestLibrary(t, root)
	cube := &Item{ID: "a", Title: "Cube", Kind: "pair", Files: []FileEntry{{"Cube.unitypackage", 11, "unitypackage"}}, Booth: "123456"}
	group := &Item{ID: "b", Title: "Cube", Kind: "folder", Base: "Group", Cover: "cover.png", Images: []string{"cover.png"}}
	lib.install(&Index{Roots: []string{root}, Items: []*Item{cube, group}})
	lib.settings.ImportMetadata = map[string]importMetadata{importBindingKey(group): {Creator: "Studio", Tags: []string{"Blue"}, Note: "PRIVATE-NOTE", Category: "衣服"}}
	req := httptest.NewRequest("POST", "/api/source-migration/export", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxKey{}, &account{Name: "test", Role: roleAdmin, Favorites: []string{bindKey(group)}}))
	if len(exportTargets) != 10 {
		t.Fatalf("unexpected export targets: %v", exportTargets)
	}
	for _, target := range exportTargets {
		t.Run(target.ID, func(t *testing.T) {
			sel := exportSelection{IDs: []string{"a", "b"}, Target: target.ID, Destination: "D:/TestReceiver"}
			p, err := lib.preparePortable(req, sel)
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			if err = lib.streamPortable(req.Context(), &buf, p); err != nil {
				t.Fatal(err)
			}
			z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
			if err != nil {
				t.Fatal(err)
			}
			entries := map[string][]byte{}
			for _, f := range z.File {
				if !fs.ValidPath(f.Name) || strings.ContainsAny(f.Name, "\\:") || entries[f.Name] != nil {
					t.Fatalf("bad path %q", f.Name)
				}
				rd, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				data, err := io.ReadAll(rd)
				rd.Close()
				if err != nil {
					t.Fatal(err)
				}
				entries[f.Name] = data
				if bytes.Contains(data, []byte("PRIVATE-NOTE")) || bytes.Contains(data, []byte(t.Name())) {
					t.Fatal("private metadata exposed")
				}
			}
			check := func(name string, values ...string) {
				t.Helper()
				b := entries[name]
				if !json.Valid(b) {
					t.Fatalf("missing or invalid %s", name)
				}
				for _, v := range values {
					if !bytes.Contains(b, []byte(v)) {
						t.Fatalf("%s missing %q", name, v)
					}
				}
			}
			nested := func(name string) {
				t.Helper()
				data := entries[name]
				inner, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil {
					t.Fatal(err)
				}
				for _, file := range []string{"Sub/Model.prefab", "Sub/Model.prefab.meta", "cover.png"} {
					b, err := fs.ReadFile(inner, file)
					if err != nil || string(b) != originals["Group/"+file] {
						t.Fatalf("missing original %s", file)
					}
				}
			}
			switch target.ID {
			case "portable":
				check("manifest.json", "vrc-library-portable")
			case "vrcal":
				check("VRCAL.vrclib.json", "vrchat-asset-library", "D:/TestReceiver/assets/", "Blue", "123456", "coverFile")
			case "itemmanager":
				check("data/items.json", "D:/TestReceiver/Items/", "D:/TestReceiver/covers/", "Blue", "123456")
			case "libmanor":
				check("booth-export.json", "vrclibman.booth-export", "123456", "Cube.unitypackage")
				check("本地文件对照.json", "Library/Unlinked", "Blue")
				if !strings.Contains(p.notice, "1 件仅保留") {
					t.Fatalf("bad warning: %s", p.notice)
				}
			case "konoasset", "miovrca", "hoard":
				prefix := map[string]string{"miovrca": "MioVRCA-KonoAsset/", "hoard": "Hoard-KonoAsset/"}[target.ID]
				check(prefix+"metadata/avatarWearables.json", "Blue", "衣服", targetUUID("b"), "imageFilename")
				check(prefix+"metadata/otherAssets.json", "123456", targetUUID("a"))
				if string(entries[prefix+"data/"+targetUUID("a")+"/Cube.unitypackage"]) != "raw-package" || len(entries[prefix+"images/"+targetUUID("b")+".jpg"]) == 0 {
					t.Fatal("missing media")
				}
			case "avatarvault":
				check("index.json", "123456", "Blue", "customThumbs", "favorite")
				nested("orig/" + sha256Hex("vault/b")[:12] + "/00002 Cube.zip")
			case "avatance":
				check("登记参考.json", "123456", "Blue")
				if string(entries["Avatance/00001 Cube.unitypackage"]) != "raw-package" {
					t.Fatal("package renamed incorrectly")
				}
				nested("Avatance/00002 Cube.zip")
			case "nekonekoasset":
				check("manifest.json", "NekoNekoAsset.full-backup", "syncSnapshot", "123456", "Blue")
				var m struct {
					Inventory []struct {
						ArchivePath, Hash string
						SizeBytes         int64
					}
				}
				if err := json.Unmarshal(entries["manifest.json"], &m); err != nil {
					t.Fatal(err)
				}
				if len(m.Inventory) != 5 || len(entries) != 6 {
					t.Fatal("incomplete payload")
				}
				for _, entry := range m.Inventory {
					b := entries[entry.ArchivePath]
					if b == nil || int64(len(b)) != entry.SizeBytes || sha256Hex(string(b)) != entry.Hash {
						t.Fatalf("bad Neko payload: %s", entry.ArchivePath)
					}
				}
			default:
				t.Fatal("untested format")
			}
		})
	}
}

func TestExportTargetValidation(t *testing.T) {
	for _, sel := range []exportSelection{{Target: "../other"}, {Target: "unity"}, {Target: "itemmanager"}, {Target: "vrcal", Destination: "relative/path"}, {Target: "vrcal", Destination: "D:/../outside"}} {
		if new(portablePlan).chooseTarget(sel) == nil {
			t.Fatalf("accepted %+v", sel)
		}
	}
	for _, target := range []string{"vrcal", "itemmanager"} {
		p := new(portablePlan)
		if err := p.chooseTarget(exportSelection{Target: target, Destination: `E:\My Library\`}); err != nil || p.destination != "E:/My Library" {
			t.Fatalf("%s %v", p.destination, err)
		}
	}
	for _, name := range []string{"aux.txt", "test/CON", "Textures/Blue.", "test/a?b"} {
		if nekoPath(name) {
			t.Fatal(name)
		}
	}
}
