package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Downloadable images and gallery images can have the same extension. Match
// BOOTH's downloadable file within its product, or the actual saved receipt.
type boothImageFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func boothImageExt(ext string) bool {
	switch ext {
	case ".psd", ".tga", ".tif", ".tiff", ".bmp", ".exr", ".hdr":
		return true
	}
	return imageExts[ext]
}

type boothImageCatalog map[string]map[string][]boothImageFile

func (c boothImageCatalog) add(booth string, file boothImageFile) {
	if booth == "" || !boothImageExt(strings.ToLower(filepath.Ext(file.Name))) {
		return
	}
	if c[booth] == nil {
		c[booth] = map[string][]boothImageFile{}
	}
	c[booth][file.Name] = append(c[booth][file.Name], file)
}

func (c boothImageCatalog) match(booth, name string, size int64) string {
	for _, f := range c[booth][name] {
		if f.Size == -1 || f.Size == size {
			return f.ID
		}
	}
	return ""
}

func readImageReceipts(file string) ([]boothImageFile, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []boothImageFile
	err = json.Unmarshal(data, &files)
	return files, err
}

// Called under fileOpsMu at download completion, including same-file skips.
func (lib *library) recordBoothImage(d *boothDownload, name string, size int64) error {
	if !boothImageExt(strings.ToLower(filepath.Ext(name))) {
		return nil
	}
	if !isAllDigitsWord(d.Booth) || d.File == "" {
		return errors.New("图片缺少 BOOTH 下载信息")
	}
	dir := lib.dataPath("booth-image-files")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file := filepath.Join(dir, d.Booth+".json")
	files, err := readImageReceipts(file)
	if err != nil {
		return err
	}
	entry := boothImageFile{d.File, name, size}
	for _, f := range files {
		if f == entry {
			return nil
		}
	}
	return writeJSONAtomic(file, append(files, entry))
}

func (lib *library) boothImageCatalog() boothImageCatalog {
	result := boothImageCatalog{}
	known := map[string]bool{}
	receipts, _ := filepath.Glob(filepath.Join(lib.dataPath("booth-image-files"), "*.json"))
	for _, file := range receipts {
		booth := strings.TrimSuffix(filepath.Base(file), ".json")
		files, _ := readImageReceipts(file)
		for _, f := range files {
			result.add(booth, f)
			known[booth+"/"+f.ID] = true
		}
	}
	// Older versions saved the seller's filenames in each account's BOOTH list.
	lists, _ := filepath.Glob(filepath.Join(lib.dataPath("booth-owned"), "*.json"))
	lists = append(lists, lib.dataPath("booth-owned.json"))
	for _, file := range lists {
		data, err := os.ReadFile(file)
		var saved boothOwnedSaved
		if err != nil || json.Unmarshal(data, &saved) != nil {
			continue
		}
		for _, product := range saved.Items {
			for _, f := range product.Files {
				if !known[product.ID+"/"+f.ID] {
					result.add(product.ID, boothImageFile{f.ID, f.Name, -1})
				}
			}
		}
	}
	return result
}

func (item *Item) isDownloadImage(name string) bool {
	if !boothImageExt(strings.ToLower(filepath.Ext(name))) {
		return false
	}
	for _, f := range item.Files {
		if f.Name == name {
			return true
		}
	}
	return false
}

// A seller can deliver the very same basename that we normally use for covers.
func previewStem(item *Item, stem string) string {
	for _, file := range item.Files {
		if boothImageExt(strings.ToLower(filepath.Ext(file.Name))) &&
			strings.EqualFold(strings.TrimSuffix(file.Name, filepath.Ext(file.Name)), stem) {
			return previewStem(item, stem+" [BOOTH-01]")
		}
	}
	return stem
}
