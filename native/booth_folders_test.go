package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBoothNumberedFoldersAreProductsInBothScanModes(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"8568028 光る蝶のタトゥー/KAGE_GUIDE_.pdf",
		"8568028 光る蝶のタトゥー/MAT_KAGE_Moonlit_Butterfly_Vol01.unitypackage",
		"9048449 黒装のエクソシスト/Kokusou_no_Exosist_For_Airi_v1.01.zip",
		"9048449 黒装のエクソシスト/Kokusou_no_Exosist_For_Airi_v1.01(1).zip",
		"9048449 黒装のエクソシスト/Kokusou_no_Exosist_For_Milfy_v1.01.zip",
		"9048449 黒装のエクソシスト/Kokusou_no_Exosist_For_Milfy_v1.01(1).zip",
		"衣服/5395724 Ruru Cargo/Airi/a.zip", "衣服/5395724 Ruru Cargo/Airi/a.png",
		"衣服/5395724 Ruru Cargo/Milfy/b.zip", "衣服/5395724 Ruru Cargo/Milfy/b.png",
		"衣服/5395724 Ruru Cargo/Moe/c.zip",
		"分类/5921659 蝶と薔薇/a.zip", "分类/6806900 Neon Flower Tattoo/b.zip",
	)
	for _, merge := range []bool{false, true} {
		t.Run(fmt.Sprint(merge), func(t *testing.T) {
			index := scanLibrary([]string{root}, nil, nil, scanOptions{MergeFolders: merge})
			if len(index.Items) != 5 {
				t.Fatalf("want five product folders, got %d: %+v", len(index.Items), index.Items)
			}
			want := map[string]int{"8568028": 1, "9048449": 4, "5395724": 3, "5921659": 1, "6806900": 1}
			for _, item := range index.Items {
				count, ok := want[item.Booth]
				if !ok || item.Kind != "folder" || len(item.Files) != count || item.Title != filepath.Base(item.Base) {
					t.Fatalf("wrong product boundary/BOOTH/title/files: %+v", item)
				}
				delete(want, item.Booth)
				if _, ok := index.Watch[treePath(item.Root, item.Base)]; !ok {
					t.Fatalf("product folder must remain watched: %s", item.Base)
				}
				for _, file := range item.Files {
					if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(item.Base), filepath.FromSlash(file.Name))); err != nil || string(data) != "x" {
						t.Fatalf("scan altered/misplaced source: %s: %q %v", file.Name, data, err)
					}
				}
			}
			if index.Preview.Before != index.Preview.After {
				t.Fatalf("explicit BOOTH boundaries must not require the merge preview switch: %+v", index.Preview)
			}
		})
	}
}

func TestBoothFolderKeepsAllPackagesAndExplicitCategoryOverride(t *testing.T) {
	root := t.TempDir()
	const folder = "9048449 黒装のエクソシスト"
	for i := 0; i < 81; i++ {
		touch(t, root, fmt.Sprintf("%s/Variants/Model_%02d.zip", folder, i))
	}
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 1 || len(index.Items[0].Files) != 81 || index.Items[0].Count != 81 {
		t.Fatalf("must keep all variants, not truncate at 60: %+v", index.Items)
	}
	forced := scanLibrary([]string{root}, nil, nil, scanOptions{FolderModes: map[string]string{"0/" + folder: "item"}})
	if len(forced.Items) != 1 || forced.Items[0].Kind != "folder" || len(forced.Items[0].Files) != 81 {
		t.Fatal("explicit item mode must also keep every downloadable variant")
	}
	if _, ok := forced.Watch["0/"+folder+"/Variants"]; !ok {
		t.Fatal("explicit item mode lost product change monitoring")
	}
	manual := scanLibrary([]string{root}, nil, nil, scanOptions{FolderModes: map[string]string{"0/" + folder: "category"}})
	if len(manual.Items) != 81 {
		t.Fatalf("explicit category override must still work, got %d", len(manual.Items))
	}
	if _, ok := index.Watch["0/"+folder+"/Variants"]; !ok {
		t.Fatal("nested variant folder not watched")
	}
}

func TestBoothFolderDoesNotMergeDatesOrOrdinaryCategories(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "20261031 下载/a.zip", "20261031 下载/b.zip", "普通分类/a.zip", "普通分类/b.zip")
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 4 {
		t.Fatalf("dates and unnamed category folders must not become BOOTH products: %+v", index.Items)
	}
	for _, item := range index.Items {
		if item.Booth != "" || item.Kind != "pair" {
			t.Fatalf("false BOOTH/product inference: %+v", item)
		}
	}
}

func TestBoothFolderUnderSingleAvatarKeepsModelPath(t *testing.T) {
	root := t.TempDir()
	const base = "单模型适配 Single/5395724 Avatar"
	touch(t, root, base+"/Avatar.zip")
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 1 || index.Items[0].Dir != base || index.Items[0].Booth != "5395724" {
		t.Fatalf("model path lost: %+v", index.Items)
	}
}

func TestBoothFolderWithOtherProductsStaysCategory(t *testing.T) {
	root := t.TempDir()
	touch(t, root,
		"7000000 合集/7000001 Hair/a.zip", "7000000 合集/7000002 Dress/b.zip",
		"单模型适配 Single/5395724 Avatar/衣服/6000001 Skirt/c.zip", "单模型适配 Single/5395724 Avatar/衣服/6000002 Shoes/d.zip",
		"单模型适配 Single/5395724 Avatar/贴图/e.zip", "单模型适配 Single/5395724 Avatar/贴图/e.png",
		"9000000 Dress/9000000 Dress/f.zip", "9000000 Dress/Airi/g.zip",
	)
	index := scanLibrary([]string{root}, nil, nil)
	got := map[string]int{}
	for _, item := range index.Items {
		got[item.Booth] += len(item.Files)
	}
	for _, id := range []string{"7000001", "7000002", "6000001", "6000002"} {
		if got[id] != 1 {
			t.Fatalf("nested product %s swallowed by its parent: %+v", id, index.Items)
		}
	}
	if got["7000000"] != 0 || got["5395724"] != 0 {
		t.Fatalf("collection/model folder must stay a category: %+v", index.Items)
	}
	if got["9000000"] != 2 { // 解压时多套了一层同号文件夹，仍是同一个商品
		t.Fatalf("same-numbered nesting must stay one product: %+v", index.Items)
	}
}

func TestBoothFolderLimitsDisplayFilesButNotArchives(t *testing.T) {
	root := t.TempDir()
	const folder = "9048449 Dress"
	for i := 0; i < 70; i++ {
		touch(t, root, fmt.Sprintf("%s/Model_%02d.zip", folder, i), fmt.Sprintf("%s/Pics/p%02d.png", folder, i), fmt.Sprintf("%s/Unity/m%02d.fbx", folder, i))
	}
	index := scanLibrary([]string{root}, nil, nil)
	if len(index.Items) != 1 {
		t.Fatalf("want one product: %+v", index.Items)
	}
	item := index.Items[0]
	if len(item.Files) != 70 || len(item.Images) != maxProductImages {
		t.Fatalf("archives stay complete, previews/project files stay capped: %d files, %d images", len(item.Files), len(item.Images))
	}
}

func TestBoothFolderAutomaticallyEntersMetadataAndCoverPipeline(t *testing.T) {
	oldClient, oldInterval := boothClient, boothInterval
	boothInterval = 0
	t.Cleanup(func() { boothClient, boothInterval = oldClient, oldInterval })
	var urls []string
	boothClient = &http.Client{Transport: sourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		urls = append(urls, r.URL.String())
		contentType, body := "text/html", `<p>商品介绍</p>`
		if strings.HasSuffix(r.URL.Path, ".json") {
			contentType = "application/json"
			body = `{"name":"Moonlit Butterfly","description":"Butterfly material for VRChat","price":"500","tags":[{"name":"VRChat"}],"shop":{"name":"Fixture Shop","url":"https://fixture.booth.pm/"},"images":[{"original":"https://images.example.test/cover.png"}]}`
		} else if r.URL.Host == "images.example.test" {
			contentType, body = "image/png", "\x89PNG\r\n\x1a\nfixture"
		} else if r.URL.Host != "booth.pm" {
			t.Fatalf("unexpected network destination: %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	root := t.TempDir()
	const base = "8568028 光る蝶のタトゥー"
	touch(t, root, base+"/MAT_KAGE.unitypackage", base+"/KAGE_GUIDE_.pdf")
	lib := newTestLibrary(t, root)
	lib.settings.BoothEnabled = true
	item := findItem(t, lib, base)
	if id := lib.nextBoothID(); id != "8568028" {
		t.Fatalf("folder id not automatically queued: %q", id)
	}
	if err := lib.fetchAndStore(item.Booth); err != nil {
		t.Fatal(err)
	}
	if id := lib.nextBoothID(); id != "" {
		t.Fatalf("cached product should not be queued repeatedly: %q", id)
	}
	if view := lib.view(item); view.BoothName != "Moonlit Butterfly" || view.Shop != "Fixture Shop" {
		t.Fatalf("folder metadata not available to cards: %+v", view)
	}
	if info := lib.boothCache[item.Booth]; info.Price != "500" || len(info.Tags) != 1 {
		t.Fatalf("metadata incomplete: %+v", info)
	}
	if lib.nextCoverItem() != item {
		t.Fatal("folder not selected for automatic cover fill")
	}
	if err := lib.fillCover(item); err != nil || item.Cover == "" {
		t.Fatalf("automatic cover failed: %s %v", item.Cover, err)
	}
	previousID, added := item.ID, item.Added
	index := scanLibrary([]string{root}, lib.index, nil)
	if len(index.Items) != 1 || index.Items[0].ID != previousID || index.Items[0].Booth != "8568028" || index.Items[0].Added != added {
		t.Fatalf("cover fill must not split/reidentify the product: %+v", index.Items)
	}
	if len(urls) != 3 {
		t.Fatalf("expected one JSON, one intro and one cover request: %v", urls)
	}
	if data := mustRead(t, filepath.Join(root, base, "KAGE_GUIDE_.pdf")); string(data) != "x" {
		t.Fatal("guide changed during enrichment")
	}
	// A newly added variant is noticed even though the directory is no longer a category.
	lib.install(index)
	mtime := time.Unix(0, index.Watch["0/"+base]).Add(time.Second)
	if err := os.Chtimes(filepath.Join(root, base), mtime, mtime); err != nil {
		t.Fatal(err)
	}
	if !lib.changedOnDisk() {
		t.Fatal("product changes were not detected")
	}
}

// Optional, metadata-only probe of explicitly supplied local folders. No library,
// enrichment workers, notes or output files are created beside the source assets.
func TestBoothFolderLocalReadOnly(t *testing.T) {
	value := os.Getenv("VRC_BOOTH_FOLDER_PROBE")
	if value == "" {
		t.Skip("explicit local metadata-only probe")
	}
	for _, folder := range strings.Split(value, ";") {
		parent, name := filepath.Dir(folder), filepath.Base(folder)
		before, err := os.Stat(folder)
		if err != nil {
			t.Fatal(err)
		}
		scanner := &scanner{roots: []string{parent}, oldNotes: map[string]string{}, newNotes: map[string]string{}, watch: map[string]int64{}, collect: true}
		node := scanner.read(0, folder, name, &dirNode{}, nil)
		scanner.classify(0, node)
		if len(scanner.items) != 1 || scanner.items[0].Booth != boothFromName(name) || scanner.items[0].Kind != "folder" {
			t.Fatalf("local folder did not produce one BOOTH product: %+v", scanner.items)
		}
		after, err := os.Stat(folder)
		if err != nil || before.ModTime() != after.ModTime() {
			t.Fatal("read-only probe changed the directory")
		}
		item := scanner.items[0]
		t.Logf("BOOTH=%s cards=1 packages=%d totalFiles=%d title=%s", item.Booth, len(item.Files), item.Count, item.Title)
	}
}
