package main

import "testing"

func TestNumberedCoverScan(t *testing.T) {
	const title = "【複数アバター対応】もにゃもにゃビキニ"
	const booth = "7163499"
	const image = booth + ".png"
	for _, tc := range []struct {
		name  string
		files []string
		opts  scanOptions
		want  int
		pair  bool
	}{
		{"one pair", []string{title + ".zip", image}, scanOptions{}, 1, true},
		{"shared category", []string{title + ".zip", image, "Other.rar"}, scanOptions{}, 3, false},
		{"known title", []string{title + ".zip", image, "Other.rar"}, scanOptions{BoothTitles: map[string]string{booth: title}}, 2, true},
		{"different binding", []string{title + ".zip", image}, scanOptions{BoothBinds: map[string]string{title + ".zip\x001": "9999999"}}, 2, false},
		{"two covers", []string{title + ".zip", image, "9191919.jpg"}, scanOptions{BoothTitles: map[string]string{booth: title, "9191919": title}}, 3, false},
		{"date", []string{title + ".zip", "20261124.png"}, scanOptions{}, 2, false},
		{"deliverable", []string{title + ".zip", image}, scanOptions{BoothImages: boothImageCatalog{booth: {image: {{ID: "123", Name: image, Size: 1}}}}}, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range tc.files {
				touch(t, root, "未整理/"+name)
			}
			for _, merge := range []bool{false, true} {
				opts := tc.opts
				opts.MergeFolders = merge
				idx := scanLibrary([]string{root}, nil, nil, opts)
				if len(idx.Items) != tc.want {
					t.Fatalf("got %d items, want %d", len(idx.Items), tc.want)
				}
				found := false
				for _, it := range idx.Items {
					if it.Title == title {
						found = true
						if it.Kind != "pair" || (it.Cover == image && it.Booth == booth) != tc.pair {
							t.Fatalf("wrong package: %+v", it)
						}
					}
				}
				if !found {
					t.Fatal("lost the package")
				}
			}
		})
	}
}
