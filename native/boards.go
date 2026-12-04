package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/webp"
)

// 保存的搭配图（board.js）：每个账号一个文件夹 boards/<账号名摘要>/<搭配编号>/，里面
//   board.json（名称、颜色、卡片位置和文字）、photo（拍照图原文件）、thumb（列表用的预览图，浏览器画好传上来）。
// 访客账号常是几个人共用，不能保存。库内卡片按素材编号或商品号读图，从 PNG 导入的卡片可自带缩略图。

type boardCard struct {
	ID         string     `json:"id"`
	Cover      string     `json:"cover"`
	Image      string     `json:"image"`
	Title      string     `json:"title"`
	Caption    string     `json:"caption"`
	Label      string     `json:"label"`
	Shop       string     `json:"shop"`
	ShopURL    string     `json:"shopUrl,omitempty"`
	Link       string     `json:"link"` // 商品链接
	X          float64    `json:"x"`
	Y          float64    `json:"y"`
	PX         float64    `json:"px"`
	PY         float64    `json:"py"`
	LineHidden bool       `json:"lineHidden,omitempty"`
	More       []boardPin `json:"more,omitempty"` // 同一件素材的其他线头（极简署名里一件指向好几处）
}

type boardPin struct {
	PX         float64 `json:"px"`
	PY         float64 `json:"py"`
	LineHidden bool    `json:"lineHidden,omitempty"`
}

type savedBoard struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	Updated   int64       `json:"updated"`
	Size      float64     `json:"size"`
	TextSize  float64     `json:"textSize"` // 文字大小（卡片里的字的倍数，0.6～1.6）
	Color     string      `json:"color"`
	Theme     string      `json:"theme"`        // 风格预设（board.js BOARD_THEMES）
	Style     string      `json:"style"`        // glow 发光卡片 | list 编号清单
	QR        bool        `json:"qr,omitempty"` // 0.85.2：每件素材旁边印二维码（之后改用 QRMode）
	QRMode    string      `json:"qrMode"`       // "" 不印 | each 每件一个 | one 整张一个
	QRLink    string      `json:"qrLink"`       // 整张一个时扫码打开的链接
	QRX       float64     `json:"qrX"`
	QRY       float64     `json:"qrY"`
	QRSize    float64     `json:"qrSize"`
	QRBg      string      `json:"qrBg"`           // white | glass | none
	QRContent string      `json:"qrContent"`      // 整张一个：list 素材清单 | link 自填链接
	ShowID    bool        `json:"showId"`         // 卡片上显示 BOOTH 商品号
	Sign      *boardSign  `json:"sign,omitempty"` // 署名水印（0.148.21）
	Cards     []boardCard `json:"cards"`
}

// boardSign：照片上的一行署名（标照片来源）。Text 空 = 不印
type boardSign struct {
	Text  string   `json:"text"`
	Pos   string   `json:"pos"`         // bl 左下 | bc 下中 | br 右下
	Font  string   `json:"font"`        // kai 楷体 | song 宋体 | fang 仿宋 | hei 粗黑 | sans 细体 | hand 英文手写 | serif 英文斜体
	Deco  string   `json:"deco"`        // plain 普通 | outline 描边 | seal 印章 | dash 两边横线 | vert 竖排
	Size  float64  `json:"size"`        // 字号倍数 0.5～2.5
	Color string   `json:"color"`       // #rrggbb（0.148.22 以前只有 white | black）
	X     *float64 `json:"x,omitempty"` // 拖过之后的中心位置（按照片比例）；没拖过时空，按 Pos 放
	Y     *float64 `json:"y,omitempty"`
}

const (
	boardMaxPhoto = 30 << 20
	boardMaxThumb = 2 << 20
	boardMaxCards = 60
	boardMaxCount = 300
	boardMaxMeta  = 2 << 20
)

var boardThemes = map[string]bool{"sweet": true, "magazine": true, "night": true, "journal": true, "bubble": true, "minimal": true,
	"ticket": true, "game": true, "notify": true, "sticky": true, "film": true, "neon": true, "credit": true}

var (
	boardsMu     sync.Mutex
	boardIDRe    = regexp.MustCompile(`^[0-9a-f]{16}$`)
	boardColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	boardImageRe = regexp.MustCompile(`^api/board-image\?booth=\d{4,9}$`)
)

func (lib *library) boardsDir(user string) string {
	sum := sha256.Sum256([]byte(user))
	return filepath.Join(lib.dataPath("boards"), hex.EncodeToString(sum[:8]))
}

func boardClip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func clamp01(v float64) float64 {
	if v != v || v < 0 { // NaN 也当 0
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// Imported boards keep a bounded offline cover alongside each product link.
func validBoardThumbnail(src string) bool {
	if len(src) > 384<<10 {
		return false
	}
	prefix, encoded, ok := strings.Cut(src, ",")
	if !ok || (prefix != "data:image/png;base64" && prefix != "data:image/webp;base64") {
		return false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	decode := png.DecodeConfig
	if prefix == "data:image/webp;base64" {
		decode = webp.DecodeConfig
	}
	config, err := decode(bytes.NewReader(data))
	return err == nil && config.Width > 0 && config.Height > 0 && config.Width <= 1024 && config.Height <= 1024
}

// cleanBoard：只留认得的字段和合理的值（前端传来的，不可信）。
func cleanBoard(b *savedBoard) {
	b.Name = boardClip(b.Name, 60)
	if b.Size < 0.08 || b.Size > 0.4 || b.Size != b.Size {
		b.Size = 0.2
	}
	if b.TextSize < 0.6 || b.TextSize > 1.6 || b.TextSize != b.TextSize {
		b.TextSize = 1 // 旧的搭配没有这一项
	}
	if b.QR && b.QRMode == "" {
		b.QRMode = "each"
	}
	b.QR = false
	if b.QRMode != "each" && b.QRMode != "one" {
		b.QRMode = ""
	}
	if b.QRLink = boardClip(b.QRLink, 300); !strings.HasPrefix(b.QRLink, "https://") && !strings.HasPrefix(b.QRLink, "http://") {
		b.QRLink = ""
	}
	b.QRX, b.QRY = clamp01(b.QRX), clamp01(b.QRY)
	if b.QRSize < 0.05 || b.QRSize > 0.4 || b.QRSize != b.QRSize {
		b.QRSize = 0.16
	}
	if b.QRContent != "link" {
		b.QRContent = "list"
	}
	if b.QRBg != "glass" && b.QRBg != "none" {
		b.QRBg = "white"
	}
	if s := b.Sign; s != nil {
		s.Text = boardClip(s.Text, 60)
		if s.Pos != "bl" && s.Pos != "br" {
			s.Pos = "bc"
		}
		switch s.Font {
		case "kai", "song", "fang", "hei", "sans", "hand", "serif":
		default:
			s.Font = "kai"
		}
		switch s.Deco {
		case "outline", "seal", "dash", "vert":
		default:
			s.Deco = "plain"
		}
		if s.Size < 0.5 || s.Size > 2.5 || s.Size != s.Size {
			s.Size = 1
		}
		switch {
		case boardColorRe.MatchString(s.Color):
			s.Color = strings.ToLower(s.Color)
		case s.Color == "black":
			s.Color = "#16181d"
		default:
			s.Color = "#ffffff"
		}
		if s.X == nil || s.Y == nil || *s.X != *s.X || *s.Y != *s.Y {
			s.X, s.Y = nil, nil
		} else {
			x, y := clamp01(*s.X), clamp01(*s.Y)
			s.X, s.Y = &x, &y
		}
	}
	if !boardThemes[b.Theme] {
		b.Theme = ""
	}
	if b.Style != "list" {
		b.Style = "glow"
	}
	if !boardColorRe.MatchString(b.Color) {
		b.Color = "#ee8fab"
	}
	if len(b.Cards) > boardMaxCards {
		b.Cards = b.Cards[:boardMaxCards]
	}
	for i := range b.Cards {
		c := &b.Cards[i]
		c.ID, c.Cover = boardClip(c.ID, 80), boardClip(c.Cover, 300)
		c.Title, c.Caption, c.Label, c.Shop = boardClip(c.Title, 200), boardClip(c.Caption, 120), boardClip(c.Label, 40), boardClip(c.Shop, 80)
		if c.ShopURL = boardClip(c.ShopURL, 300); !strings.HasPrefix(c.ShopURL, "https://") {
			c.ShopURL = ""
		}
		if c.Link = boardClip(c.Link, 300); !strings.HasPrefix(c.Link, "https://") && !strings.HasPrefix(c.Link, "http://") {
			c.Link = ""
		}
		if !boardImageRe.MatchString(c.Image) && !validBoardThumbnail(c.Image) {
			c.Image = ""
		}
		c.X, c.Y, c.PX, c.PY = clamp01(c.X), clamp01(c.Y), clamp01(c.PX), clamp01(c.PY)
		if len(c.More) > 8 {
			c.More = c.More[:8]
		}
		for j := range c.More {
			c.More[j].PX, c.More[j].PY = clamp01(c.More[j].PX), clamp01(c.More[j].PY)
		}
	}
}

func readBoard(dir string) (*savedBoard, error) {
	data, err := os.ReadFile(filepath.Join(dir, "board.json"))
	if err != nil {
		return nil, err
	}
	var b savedBoard
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// saveUpload：把表单里的一个文件存成 dir/name（先写临时文件再改名）；要是图片、不超过 limit。没有这个文件返回 false。
func saveUpload(r *http.Request, field, dir, name string, limit int64) (bool, error) {
	file, _, err := r.FormFile(field)
	if err == http.ErrMissingFile {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	if !strings.HasPrefix(http.DetectContentType(head[:n]), "image/") {
		return false, errBoard("只能保存图片")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	tmp := filepath.Join(dir, name+".tmp")
	out, err := os.Create(tmp)
	if err != nil {
		return false, err
	}
	written, err := io.Copy(out, io.LimitReader(file, limit+1))
	out.Close()
	if err == nil && written > limit {
		err = errBoard("图片太大")
	}
	if err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, os.Rename(tmp, filepath.Join(dir, name))
}

type errBoard string

func (e errBoard) Error() string { return string(e) }

func (lib *library) streamBoardVisible(vis *visibility, b *savedBoard) bool {
	if vis == nil || !vis.streamer {
		return true
	}
	if streamAdultText(b.Name) {
		return false
	}
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	for _, card := range b.Cards {
		if item := lib.item(card.ID); item != nil && !vis.allows(lib, item) {
			return false
		}
		if !vis.streamBoothVisible(lib, parseBoothRef(card.Link), card.Title+" "+card.Caption+" "+card.Label) {
			return false
		}
	}
	return true
}

// handleBoards：
//
//	GET    /api/boards                  我的搭配列表
//	GET    /api/boards?id=X             一个搭配的内容
//	GET    /api/boards?id=X&f=photo     拍照图 / f=thumb 预览图
//	POST   /api/boards                  表单：meta（JSON，带 id 是覆盖保存）、photo（新建必带）、thumb
//	DELETE /api/boards?id=X
func (lib *library) handleBoards(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil || user.Role == roleGuest {
		writeJSON(w, 403, map[string]string{"error": "访客账号不能保存搭配图"})
		return
	}
	root := lib.boardsDir(user.Name)
	id := r.URL.Query().Get("id")
	if id != "" && !boardIDRe.MatchString(id) {
		writeJSON(w, 400, map[string]string{"error": "搭配编号不对"})
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("checkDraft") == "1" {
		var draft savedBoard
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&draft) != nil {
			writeJSON(w, 400, map[string]string{"error": "草稿格式错误"})
			return
		}
		writeJSON(w, 200, map[string]bool{"visible": lib.streamBoardVisible(lib.visibilityFor(r), &draft)})
		return
	}
	boardsMu.Lock()
	defer boardsMu.Unlock()
	switch r.Method {
	case http.MethodGet:
		vis := lib.visibilityFor(r)
		if id == "" {
			entries, _ := os.ReadDir(root)
			list := []map[string]any{}
			for _, e := range entries {
				if b, err := readBoard(filepath.Join(root, e.Name())); err == nil && e.Name() == b.ID && lib.streamBoardVisible(vis, b) {
					list = append(list, map[string]any{"id": b.ID, "name": b.Name, "updated": b.Updated, "cards": len(b.Cards)})
				}
			}
			sort.Slice(list, func(i, j int) bool { return list[i]["updated"].(int64) > list[j]["updated"].(int64) })
			writeJSON(w, 200, map[string]any{"boards": list, "limit": boardMaxCount})
			return
		}
		dir := filepath.Join(root, id)
		b, err := readBoard(dir)
		if err != nil || !lib.streamBoardVisible(vis, b) {
			writeJSON(w, 404, map[string]string{"error": "这个搭配当前不可见"})
			return
		}
		switch f := r.URL.Query().Get("f"); f {
		case "photo", "thumb":
			data, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				http.Error(w, "没有这张图", 404)
				return
			}
			w.Header().Set("Content-Type", http.DetectContentType(data))
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=31536000") // 地址里带更新时间，改了就换地址
			w.Write(data)
		default:
			writeJSON(w, 200, b)
		}
	case http.MethodPatch:
		var req struct{ Name string }
		if id == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || strings.TrimSpace(req.Name) == "" {
			writeJSON(w, 400, map[string]string{"error": "请填写搭配名称"})
			return
		}
		dir := filepath.Join(root, id)
		b, err := readBoard(dir)
		if err != nil || !lib.streamBoardVisible(lib.visibilityFor(r), b) {
			writeJSON(w, 404, map[string]string{"error": "找不到这个搭配"})
			return
		}
		b.Name = boardClip(req.Name, 60)
		b.Updated = time.Now().UnixMilli()
		data, _ := json.MarshalIndent(b, "", "  ")
		if err := writeBytesAtomic(filepath.Join(dir, "board.json"), data); err != nil {
			writeJSON(w, 500, map[string]string{"error": "搭配名称保存失败"})
			return
		}
		writeJSON(w, 200, map[string]string{"name": b.Name})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, boardMaxPhoto+boardMaxThumb+boardMaxMeta+(1<<20))
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeJSON(w, 400, map[string]string{"error": "照片太大或上传中断（照片不超过 30 MB）"})
			return
		}
		defer r.MultipartForm.RemoveAll()
		var b savedBoard
		meta := r.FormValue("meta")
		if len(meta) > boardMaxMeta {
			writeJSON(w, 400, map[string]string{"error": "搭配编辑数据超过 2 MB"})
			return
		}
		if err := json.Unmarshal([]byte(meta), &b); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		cleanBoard(&b)
		isNew := b.ID == ""
		if isNew {
			entries, _ := os.ReadDir(root)
			if len(entries) >= boardMaxCount {
				writeJSON(w, 400, map[string]string{"error": "已达到搭配保存上限。可更新已有搭配，或先导出带编辑数据的 PNG 留存。"})
				return
			}
			var raw [8]byte
			rand.Read(raw[:])
			b.ID = hex.EncodeToString(raw[:])
		} else if !boardIDRe.MatchString(b.ID) {
			writeJSON(w, 400, map[string]string{"error": "搭配编号不对"})
			return
		}
		dir := filepath.Join(root, b.ID)
		if !isNew {
			if _, err := os.Stat(filepath.Join(dir, "board.json")); err != nil {
				writeJSON(w, 404, map[string]string{"error": "这个搭配已经被删掉了，请另存为新的"})
				return
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		fail := func(err error) {
			if isNew {
				os.RemoveAll(dir)
			}
			code := 500
			if _, ok := err.(errBoard); ok {
				code = 400
			}
			writeJSON(w, code, map[string]string{"error": err.Error()})
		}
		got, err := saveUpload(r, "photo", dir, "photo", boardMaxPhoto)
		if err == nil && isNew && !got {
			err = errBoard("新建的搭配要带照片")
		}
		if err == nil {
			_, err = saveUpload(r, "thumb", dir, "thumb", boardMaxThumb)
		}
		if err != nil {
			fail(err)
			return
		}
		b.Updated = time.Now().UnixMilli()
		data, _ := json.MarshalIndent(b, "", "  ")
		if err := writeBytesAtomic(filepath.Join(dir, "board.json"), data); err != nil {
			fail(err)
			return
		}
		writeJSON(w, 200, map[string]any{"id": b.ID, "updated": b.Updated})
	case http.MethodDelete:
		if id == "" {
			writeJSON(w, 400, map[string]string{"error": "缺少搭配编号"})
			return
		}
		if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		writeJSON(w, 405, map[string]string{"error": "不支持的请求"})
	}
}
