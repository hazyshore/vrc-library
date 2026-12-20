package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yuin/goldmark"
)

// 仅识别公开单品链接。说明里有多个不同商品时不猜测主商品。
var noteProductURL = regexp.MustCompile(`(?i)https://[a-z0-9_.-]+/[a-z0-9_./-]+`)
var productLabel = regexp.MustCompile(`(?i)(?:商品页|商品链接|来源|购买地址|商店|原站|商品地址|product|store|source|url|gumroad|payhip|jinxxy|itch\.io)`)
var archiveProductLine = regexp.MustCompile(`(?m)^- 商品页　\[打开原站\]\(<(https://[^<>[:space:]]+)>\)`)
var archiveImageLink = regexp.MustCompile(`!\[[^\n]*?\]\(images/([0-9a-f]{64}\.(?:gif|png|jpg|webp))\)`)

func checkedProductURL(raw string) string {
	platform, ref, err := canonicalSource(raw)
	if err != nil || !publicAssistURL.MatchString(ref) || storeProductURL(platform, ref) == "" {
		return ""
	}
	if platform == "jinxxy" {
		_, rest, _ := strings.Cut(ref, "://")
		parts := strings.Split(rest, "/")
		if len(parts) != 3 || slices.Contains([]string{"my", "market", "auth", "login", "orders", "dashboard", "admin", "api", "settings", "search", "checkout", "products", "notifications", "collections", "user", "account", "help", "store"}, strings.ToLower(parts[1])) {
			return ""
		}
	}
	return ref
}

func noteProduct(text string) string {
	if line := archiveProductLine.FindStringSubmatch(text); len(line) == 2 {
		return checkedProductURL(line[1])
	}
	found := ""
	declared := false
	links := noteProductURL.FindAllStringIndex(text, 129)
	if len(links) > 128 {
		return ""
	}
	for _, loc := range links {
		raw := text[loc[0]:loc[1]]
		ref := checkedProductURL(strings.TrimRight(raw, "."))
		if ref == "" {
			continue
		}
		if found != "" && ref != found {
			return ""
		}
		prefix := strings.TrimSpace(text[strings.LastIndex(text[:loc[0]], "\n")+1 : loc[0]])
		if strings.Trim(prefix, "<>- •*(") == "" || productLabel.MatchString(prefix) {
			declared = true
		}
		found = ref
	}
	if !declared {
		return ""
	}
	return found
}

func archiveMetadata(c sourceCandidate) *sourceCandidate {
	// 不采信磁盘上的授权、审核标记、缓存路径等内部状态。
	ref := checkedProductURL(c.URL)
	if ref == "" || c.Details == nil {
		return nil
	}
	out, err := normalizeSource(sourceCandidate{URL: ref, Name: sourceGPTClip(c.Name, 450), Shop: sourceGPTClip(c.Shop, 150), Thumb: productImage(c.Thumb), Evidence: "从商品资料恢复"})
	if err != nil {
		return nil
	}
	d := *c.Details
	d.Images = nil
	for _, img := range c.Details.Images {
		if productImage(img) != "" && len(d.Images) < 12 {
			d.Images = append(d.Images, img)
		}
	}
	if d.Body != nil {
		if len(d.Body.Images) > 80 || !validProductNodes(d.Body.Nodes, 0) {
			return nil
		}
		for _, img := range d.Body.Images {
			if productImage(img) == "" {
				return nil
			}
		}
	}
	d.Tags = nil
	for _, tag := range c.Details.Tags {
		d.addTags(tag)
	}
	d.Desc = sourceGPTClip(d.Desc, 24000)
	d.Price = sourceGPTClip(d.Price, 80)
	if d.Fetched <= 0 || d.Fetched > time.Now().Add(time.Hour).Unix() {
		d.Fetched = time.Now().Unix()
	}
	out.Details = &d
	out.Thumb = productCover(out)
	return &out
}

func validProductNodes(nodes []productNode, depth int) bool {
	if depth > 48 {
		return false
	}
	for _, n := range nodes {
		if n.Kind == "youtube" && !youtubeID.MatchString(n.Link) {
			return false
		}
		if n.Kind == "a" {
			if !strings.HasPrefix(n.Link, "https://") && !strings.HasPrefix(n.Link, "http://") {
				return false
			}
		}
		if len(n.Children) > 0 && !validProductNodes(n.Children, depth+1) {
			return false
		}
	}
	return true
}

// 0.1.24 的清单只有 URL 和图片文件名，从本地 Markdown 还原正文和图集。
func recoverMarkdown(t archiveTarget, m productManifest) *sourceCandidate {
	raw, err := archiveFile(filepath.Join(t.dir(), archiveNote), 4<<20)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != m.NoteHash {
		return nil
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	header, rest, ok := strings.Cut(text, "\n## 商品介绍\n")
	if !ok {
		return nil
	}
	c, err := normalizeSource(sourceCandidate{URL: noteProduct(header), Evidence: "从商品资料恢复"})
	if err != nil || c.ID != m.Source {
		return nil
	}
	d := &productDetails{Fetched: m.Fetched, BodyVersion: 1}
	unescape := func(s string) string {
		return html.UnescapeString(strings.NewReplacer("\\|", "|", "\\*", "*", "\\_", "_", "\\#", "#", "\\[", "[", "\\]", "]").Replace(s))
	}
	for _, line := range strings.Split(header, "\n") {
		if s, ok := strings.CutPrefix(line, "# "); ok {
			c.Name = unescape(s)
		}
		if s, ok := strings.CutPrefix(line, "- 作者　"); ok {
			c.Shop = unescape(s)
		}
		if s, ok := strings.CutPrefix(line, "- 价格　"); ok {
			d.Price = unescape(s)
		}
		if s, ok := strings.CutPrefix(line, "- 标签　"); ok {
			d.Tags = strings.Split(unescape(s), " · ")
		}
	}
	byName := map[string]string{}
	for src, name := range m.Files {
		if archiveImageName.MatchString(name) && productImage(src) != "" {
			byName[name] = src
		}
	}
	body, gallery, _ := strings.Cut(rest, "\n## 商品图集\n")
	for _, img := range archiveImageLink.FindAllStringSubmatch(gallery, 12) {
		if src := byName[img[1]]; src != "" {
			d.Images = append(d.Images, src)
		}
	}
	var buf bytes.Buffer
	if goldmark.Convert([]byte(body), &buf) == nil {
		markup := buf.String()
		for name, src := range byName {
			markup = strings.ReplaceAll(markup, "src=\"images/"+name+"\"", "src=\""+html.EscapeString(src)+"\"")
		}
		base, _ := safeSourceURL(c.URL)
		d.readDescription(base, markup)
	}
	if d.Desc == "" {
		d.Desc = strings.TrimSpace(body)
	}
	c.Details = d
	return archiveMetadata(c)
}

func (t archiveTarget) recoverProduct(notes []string) *sourceCandidate {
	if t.checkBase() != nil {
		return nil
	}
	m, err := readProductManifest(t.dir())
	if err == nil {
		if m.Detached {
			return nil
		}
		if m.Product != nil {
			if c := archiveMetadata(*m.Product); c != nil && c.ID == m.Source {
				return c
			}
		}
		if c := recoverMarkdown(t, m); c != nil {
			return c
		}
	}
	var found string
	for _, name := range notes {
		if filepath.Base(name) != name || !filepath.IsLocal(name) {
			continue
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".txt", ".url", ".md":
		default:
			continue
		}
		file := filepath.Join(displayPath(t.root, t.base), name)
		st, err := os.Lstat(file)
		if err != nil || !st.Mode().IsRegular() || st.Size() > 2<<20 {
			continue
		}
		text := readNoteText(file)
		ref := noteProduct(text)
		if ref == "" {
			if noteProductURL.MatchString(text) && len(noteProductURL.FindAllString(text, 2)) > 1 {
				return nil
			}
			continue
		}
		if found != "" && found != ref {
			return nil
		}
		found = ref
	}
	if found == "" {
		return nil
	}
	c, err := normalizeSource(sourceCandidate{URL: found, Evidence: "从下载说明识别"})
	if err != nil {
		return nil
	}
	return &c
}

func (lib *library) importProductNotes() int {
	type job struct {
		target archiveTarget
		notes  []string
	}
	lib.mu.RLock()
	var jobs []job
	counts := map[string]int{}
	if lib.index != nil {
		for _, item := range lib.index.Items {
			key := bindKey(item)
			counts[key]++
			if item.Source != nil || item.Booth != "" || lib.settings.NoSource[key] != "" || len(item.Parts) > 0 || item.Root < 0 || item.Root >= len(lib.rootPaths()) || len(lib.settings.SourceReviews[key].Candidates) > 0 || lib.keepImportOriginalLocked(item) {
				continue
			}
			folder := archiveFolder(item)
			if folder == "" {
				continue
			}
			jobs = append(jobs, job{archiveTarget{root: lib.rootPaths()[item.Root], base: item.Base, folder: folder, id: item.ID, key: key}, slices.Clone(item.Notes)})
		}
	}
	lib.mu.RUnlock()
	recovered := map[string]sourceCandidate{}
	for _, j := range jobs {
		if counts[j.target.key] != 1 {
			continue
		}
		if c := j.target.recoverProduct(j.notes); c != nil {
			recovered[j.target.id] = *c
		}
	}
	if len(recovered) == 0 {
		return 0
	}
	imported := 0
	err := lib.updateSources(func(rows map[string]sourceReview, s *settings) error {
		for id, c := range recovered {
			it := lib.item(id)
			if it == nil || it.Booth != "" || it.Source != nil || lib.keepImportOriginalLocked(it) {
				continue
			}
			key := bindKey(it)
			if s.NoSource[key] != "" || s.BoothBinds[key] != "" || len(rows[key].Candidates) > 0 {
				continue
			}
			if err := confirmProduct(s, key, c); err != nil {
				return err
			}
			imported++
		}
		return nil
	})
	if err != nil {
		return 0
	}
	return imported
}

// 主动解除后的资料仍能直接打开，但下次从这个资料夹重建库时不再自动绑回。
func (lib *library) detachProductArchive(itemID, sourceID string) {
	if sourceID == "" {
		return
	}
	fileOpsMu.Lock()
	defer fileOpsMu.Unlock()
	lib.mu.RLock()
	item := lib.item(itemID)
	if item == nil || item.Root < 0 || item.Root >= len(lib.rootPaths()) || (item.Source != nil && item.Source.ID == sourceID) || lib.keepImportOriginalLocked(item) {
		lib.mu.RUnlock()
		return
	}
	t := archiveTarget{root: lib.rootPaths()[item.Root], base: item.Base, folder: archiveFolder(item)}
	lib.mu.RUnlock()
	if t.folder == "" || t.checkBase() != nil {
		return
	}
	m, err := readProductManifest(t.dir())
	if err != nil || m.Source != sourceID || m.Detached {
		return
	}
	m.Detached = true
	_ = writeJSONAtomic(filepath.Join(t.dir(), archiveMarker), m)
}
