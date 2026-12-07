package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"sort"
	"strings"
)

func (folder *inboxFolder) rows() []inboxRow {
	var rows []inboxRow
	groups := map[string][]string{}
	for rel, f := range folder.Files {
		if f.Bundle != "" {
			groups[f.Bundle] = append(groups[f.Bundle], rel)
			continue
		}
		if f.State == "pending" {
			rows = append(rows, inboxRow{inboxAssessment: f.inboxAssessment, ID: f.ID, Name: filepath.Base(rel), Path: filepath.Join(folder.Path, rel), Size: f.Size, Modified: f.Modified, parts: []string{rel}})
		}
	}
	for dir, rels := range groups {
		if folder.blockedBundles[strings.ToLower(dir)] {
			continue
		}
		sort.Strings(rels)
		row := inboxRow{Name: filepath.Base(dir), Path: filepath.Join(folder.Path, dir), inboxAssessment: inboxAssessment{Likely: true, Reason: "同一商品的适配版本及配套文件"}}
		pending, settling := false, false
		hash := sha256.New()
		for _, rel := range rels {
			f := folder.Files[rel]
			if f.State == "handled" {
				continue
			}
			pending = pending || f.State == "pending"
			settling = settling || f.State == "settling"
			row.Size += f.Size
			row.Modified = max(row.Modified, f.Modified)
			sub, _ := filepath.Rel(dir, rel)
			row.Members = append(row.Members, filepath.ToSlash(sub))
			row.parts = append(row.parts, rel)
			hash.Write([]byte(f.ID + "\x00"))
		}
		if pending && !settling {
			row.ID = "folder-" + hex.EncodeToString(hash.Sum(nil))
			rows = append(rows, row)
		}
	}
	return rows
}
func (b *downloadInbox) selected(id string) (*inboxFolder, inboxRow) {
	for _, folder := range b.state.Folders {
		for _, row := range folder.rows() {
			if row.ID == id {
				return folder, row
			}
		}
	}
	return nil, inboxRow{}
}
