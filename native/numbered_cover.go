package main

import (
	"path"
	"strings"
)

// Older uploads put both files directly into a category. Only use a loose
// numeric image if there is a single matching package in that same directory.
func (s *scanner) pairNumberedCovers(items []*Item, onlyTwoFiles bool) []*Item {
	var covers []*Item
	for _, it := range items {
		id := it.Title
		if it.Kind != "image" || len(id) < 4 || len(id) > 9 || !isAllDigitsWord(id) || looksLikeDate(id) ||
			strings.TrimSuffix(it.Cover, path.Ext(it.Cover)) != id || len(s.opts.BoothImages[id][it.Cover]) > 0 {
			continue
		}
		if bound := s.opts.BoothBinds[bindKey(it)]; bound == "" || bound == id {
			covers = append(covers, it)
		}
	}
	if len(covers) == 0 {
		return items
	}

	byID := map[string][]*Item{}
	byTitle := map[string][]*Item{}
	var unbound []*Item
	for _, it := range items {
		if it.Kind != "pair" || len(it.Files) != 1 || boothImageExt("."+it.Files[0].Ext) {
			continue
		}
		id := s.opts.BoothBinds[bindKey(it)]
		if id == "" {
			id = it.Booth
		}
		if id != "" {
			byID[id] = append(byID[id], it)
		} else if it.Cover == "" {
			unbound = append(unbound, it)
			title := foldText(it.Title)
			byTitle[title] = append(byTitle[title], it)
		}
	}

	claims := map[*Item][]*Item{}
	for _, cover := range covers {
		matches := byID[cover.Title]
		if len(matches) == 0 {
			matches = byTitle[foldText(s.opts.BoothTitles[cover.Title])]
			if len(matches) == 0 && onlyTwoFiles {
				matches = unbound
			}
		}
		if len(matches) == 1 {
			target := matches[0]
			claims[target] = append(claims[target], cover)
		}
	}
	merged := map[*Item]bool{}
	for target, candidates := range claims {
		if len(candidates) != 1 {
			continue
		}
		cover := candidates[0]
		if target.Cover == "" {
			target.Cover = cover.Cover
		}
		target.Images = append(target.Images, cover.Images...)
		target.Notes = append(target.Notes, cover.Notes...)
		target.Booth = cover.Title
		target.MTime = max(target.MTime, cover.MTime)
		merged[cover] = true
	}
	kept := items[:0]
	for _, it := range items {
		if !merged[it] {
			kept = append(kept, it)
		}
	}
	return kept
}
