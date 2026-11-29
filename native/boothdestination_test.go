package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnedSupplementExistingFolder(t *testing.T) {
	lib, _ := ownedTransferFixture(t)
	root := lib.roots[0]
	const rel = "Clothes/Already Renamed Product"
	touch(t, root, rel+"/Manuka.zip", rel+"/cover.png")
	writeOwnedNote(filepath.Join(root, filepath.FromSlash(rel)), "Old Product Name", "7777777")
	lib.install(scanLibrary(lib.roots, nil, nil))
	lib.setBoothAccount("boss", func(a *boothAccount) { a.Target = "" })
	it := boothOwned{ID: "7777777", Title: "New BOOTH Product Title", Files: []boothOwnedFile{
		{ID: "8001", Name: "Fuyett.zip"}, {ID: "8002", Name: "FullSet.zip"},
	}}
	if err := lib.addOwnedItem("boss", it); err != nil {
		t.Fatal(err)
	}
	m := lib.queryMatcher()
	lib.mu.RLock()
	v := lib.boothOwnedViews([]boothOwned{it}, m, nil)[0]
	lib.mu.RUnlock()
	if v.DownloadDir != "0/"+rel {
		t.Fatalf("应使用实际商品 Base，而不是分类 Dir 或新商品名：%+v", v)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		fmt.Fprint(w, "PK-"+filepath.Base(r.URL.Path))
	}))
	defer srv.Close()
	ownedDownloadBase = srv.URL
	if n, err := lib.queueOwnedDownloads("boss", []string{"8001", "8002"}, true); err != nil || n != 2 {
		t.Fatalf("没有默认下载位置也可补下两个文件：%d %v", n, err)
	}
	waitOwnedDownloads(t)
	for _, f := range it.Files {
		if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel), f.Name)); err != nil || string(got) != "PK-"+f.ID {
			t.Fatalf("必须放进原文件夹：%s %v", f.Name, err)
		}
	}
	if fileExists(root, rel+"/"+ownedFolderName(it.Title, it.ID)) || lib.boothAccount("boss").Target != "" {
		t.Fatal("补下不能新建嵌套商品目录、也不能改默认分类")
	}
	for _, d := range boothDL.list {
		if d.Status != "done" || !d.Existing || d.Target != "0/"+rel || !strings.HasPrefix(d.Path, "0/"+rel+"/") {
			t.Fatalf("排队和完成路径应固定在原目录：%+v", d)
		}
	}
}

func TestOwnedSupplementRejectsUncertainOrChangedFolder(t *testing.T) {
	for _, mode := range []string{"unbound", "multiple", "loose", "deleted", "moved-during-download", "unbound-during-download"} {
		t.Run(mode, func(t *testing.T) {
			lib, d := ownedTransferFixture(t)
			root := lib.roots[0]
			touch(t, root, "Product/Old.zip", "Product/a.png")
			item := &Item{ID: "existing", Kind: "folder", Root: 0, Dir: "", Base: "Product", Title: "Product", Booth: "777"}
			lib.index.Items = []*Item{item}
			d.Target, d.Existing = "0/Product", true
			lib.addOwnedItem("boss", boothOwned{ID: "777", Files: []boothOwnedFile{{ID: d.File, Name: d.Name}}})
			switch mode {
			case "unbound":
				item.Booth = ""
			case "multiple":
				lib.index.Items = append(lib.index.Items, &Item{Kind: "folder", Root: 0, Base: "Other", Booth: "777"})
			case "loose":
				item.Kind = "pair"
			case "deleted":
				if err := os.Rename(filepath.Join(root, "Product"), filepath.Join(root, "Moved")); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "unbound" || mode == "multiple" || mode == "loose" {
				if _, err := lib.queueOwnedDownloads("boss", []string{d.File}, true); err == nil {
					t.Fatal("服务端必须拒绝未经确认或不唯一的补下目录")
				}
				return
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "moved-during-download" {
					fileOpsMu.Lock()
					err := os.Rename(filepath.Join(root, "Product"), filepath.Join(root, "Moved"))
					lib.mu.Lock()
					item.Base = "Moved"
					lib.mu.Unlock()
					fileOpsMu.Unlock()
					if err != nil {
						t.Error(err)
					}
				} else if mode == "unbound-during-download" {
					lib.mu.Lock()
					item.Booth = ""
					lib.mu.Unlock()
				}
				w.Header().Set("Content-Type", "application/zip")
				fmt.Fprint(w, "PK-complete")
			}))
			defer srv.Close()
			ownedDownloadBase = srv.URL
			if _, _, _, err := lib.downloadOwnedFile(context.Background(), d); err == nil {
				t.Fatal("下载前和写入前都应校验原目录")
			}
			if fileExists(root, "Product/"+d.Name) || fileExists(root, "Moved/"+d.Name) {
				t.Fatal("目录变化后不能写入或自动创建旧目录")
			}
			if mode == "moved-during-download" && fileExists(root, "Product") {
				t.Fatal("不能重新创建已经被移动的商品目录")
			}
		})
	}
}
