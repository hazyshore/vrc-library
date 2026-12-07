package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyDownloadedArchive(t *testing.T) {
	for _, tc := range []struct {
		name, entry string
		likely      bool
		reason      string
	}{
		{"summer.zip", "Manuka/costume.prefab", true, "Manuka"},
		{"衣服【マヌカ】.zip", "Summer.unitypackage", true, "Manuka"},
		{"generic.zip", "Resources/VRCPhysBone/body.fbx", true, "VRCPhysBone"},
		{"world.zip", "worlds/example.vrcw", true, ".vrcw"},
		{"sdk.zip", "Packages/com.vrchat.avatars/package.json", true, "SDK"},
		{"工具.zip", "setup.exe", false, "缺少"},
		{"Asset.zip", "Unity/Chair.prefab", false, "用途需确认"},
		{"商品.zip", "BOOTH/Readme.txt", false, "缺少"},
		{"HumanukaTools.zip", "tool.fbx", false, "用途需确认"},
		{"VRChat.zip", "installer.exe", false, "缺少"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), tc.name)
			f, e := os.Create(file)
			if e != nil {
				t.Fatal(e)
			}
			w := zip.NewWriter(f)
			if _, e = w.Create(tc.entry); e != nil {
				t.Fatal(e)
			}
			if e = w.Close(); e != nil {
				t.Fatal(e)
			}
			if e = f.Close(); e != nil {
				t.Fatal(e)
			}
			got := classifyDownload(file)
			if got.Likely != tc.likely || !strings.Contains(got.Reason, tc.reason) {
				t.Fatal(got)
			}
		})
	}
}
func TestClassifyDownloadedUnityPackage(t *testing.T) {
	for _, tc := range []struct {
		pathname string
		likely   bool
	}{{"Assets/マヌカ/Hair.prefab", true}, {"Assets/Furniture/Chair.prefab", false}} {
		file := filepath.Join(t.TempDir(), "download.unitypackage")
		f, e := os.Create(file)
		if e != nil {
			t.Fatal(e)
		}
		gz := gzip.NewWriter(f)
		w := tar.NewWriter(gz)
		if e = w.WriteHeader(&tar.Header{Name: strings.Repeat("a", 32) + "/pathname", Mode: 0644, Size: int64(len(tc.pathname))}); e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(tc.pathname)); e != nil {
			t.Fatal(e)
		}
		for _, closer := range []interface{ Close() error }{w, gz, f} {
			if e = closer.Close(); e != nil {
				t.Fatal(e)
			}
		}
		if got := classifyDownload(file); got.Likely != tc.likely || got.Reason == "" {
			t.Fatal(got)
		}
	}
	for _, ext := range []string{".zip", ".7z", ".rar", ".unitypackage"} {
		file := filepath.Join(t.TempDir(), "Manuka"+ext)
		if e := os.WriteFile(file, []byte("broken"), 0600); e != nil {
			t.Fatal(e)
		}
		if got := classifyDownload(file); got.Likely || !strings.Contains(got.Reason, "无法读取") {
			t.Fatal(got)
		}
	}
}

func TestDownloadProjectKinds(t *testing.T) {
	for _, tc := range []struct {
		paths []string
		unity bool
		want  string
	}{
		{[]string{"Backup/Assets/Main.unity", "Backup/ProjectSettings/ProjectVersion.txt", "Backup/Library/PackageCache/com.vrchat.worlds@3.0/file"}, false, "Unity 世界工程"},
		{[]string{"Assets/A.prefab", "Packages/manifest.json", "Packages/com.vrchat.avatars/package.json"}, false, "Unity 模型工程"},
		{[]string{"Assets/UdonSharp/World.cs", "Assets/Main.unity"}, true, "Unity 世界工程资源包"},
		{[]string{"Assets/Manuka/Body.fbx", "Assets/ZZZ_GeneratedAssets/look/outfit.controller", "Assets/EmoteCollector/pose.asset"}, true, "Unity 模型工程资源包"},
		{[]string{"Assets/Manuka/Hair.prefab"}, true, ""},
		{[]string{"Assets/Chair.prefab", "Packages/manifest.json"}, false, "Unity 工程（类型待确认）"},
	} {
		if got := downloadProject(tc.paths, tc.unity); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.paths, got, tc.want)
		}
	}
}

func TestMultiModelDownloadFolderScansAsOneItem(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Downloads/Hair/Manuka_Fuwatoro_hair.zip", "Downloads/Hair/Shinra_Fuwatoro_hair.zip", "Downloads/Hair/__Material_Fuwatoro_hair.zip", "Downloads/Hair/__PSD_Fuwatoro_hair.zip", "Downloads/other.zip")
	items := scanLibrary([]string{root}, nil, nil).Items
	for _, it := range items {
		if it.Kind == "folder" && it.Title == "Hair" && len(it.Files) == 4 && len(items) == 2 {
			return
		}
	}
	t.Fatalf("expected one hair product and one independent archive, got %+v", items)
}
