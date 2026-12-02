package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const boothLensOrigin = "https://booth.catlee.fun"
const boothLensTopK = 12

var boothLensKeyPattern = regexp.MustCompile(`^bl_live_[A-Za-z0-9._~+/-]+={0,4}$`)

var boothLensClient = &http.Client{
	Timeout:       120 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type boothLensConfig struct {
	Key string `json:"key"`
}

func (lib *library) loadBoothLens() boothLensConfig {
	var conf boothLensConfig
	if data, err := os.ReadFile(lib.dataPath("booth-lens.json")); err == nil {
		if json.Unmarshal(data, &conf) != nil {
			return boothLensConfig{}
		}
	}
	return conf
}

func (lib *library) handleBoothLensSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAdmin(r) {
		writeJSON(w, 403, map[string]string{"error": "需要管理员权限"})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Key   string `json:"key"`
		Clear bool   `json:"clear"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "BOOTH Lens 设置格式不对"})
		return
	}
	key := strings.TrimSpace(body.Key)
	if body.Clear {
		key = ""
	} else if len(key) > 512 || !boothLensKeyPattern.MatchString(key) {
		writeJSON(w, 400, map[string]string{"error": "请填写以 bl_live_ 开头的 BOOTH Lens API Key"})
		return
	}
	if err := writeJSONAtomic(lib.dataPath("booth-lens.json"), boothLensConfig{Key: key}); err != nil {
		writeJSON(w, 500, map[string]string{"error": "BOOTH Lens 设置保存失败"})
		return
	}
	writeJSON(w, 200, map[string]bool{"configured": key != ""})
}

type boothLensHit struct {
	ItemID   int64   `json:"item_id"`
	Name     string  `json:"name"`
	Image    string  `json:"image_url"`
	Evidence string  `json:"evidence_url"`
	Score    float64 `json:"score"`
}

type boothLensRateLimit struct{ seconds int }

func (limit boothLensRateLimit) Error() string {
	if limit.seconds > 0 {
		return fmt.Sprintf("BOOTH Lens 当前请求过多，请在 %d 秒后重试", limit.seconds)
	}
	return "BOOTH Lens 当前请求过多，请稍后重试"
}

func boothLensImage(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" || len(raw) > 4096 {
		return ""
	}
	if u.Scheme == "" && u.Host == "" && strings.HasPrefix(raw, "/api/image?") {
		return boothLensOrigin + raw
	}
	if u.Scheme == "https" && u.Host == "booth.catlee.fun" {
		return u.String()
	}
	return catalogImage(raw)
}

func requestBoothLens(ctx context.Context, client *http.Client, endpoint, key, pool string, jpeg []byte) ([]boothLensHit, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="files"; filename="query.jpg"`},
		"Content-Type":        {"image/jpeg"},
	})
	if err != nil {
		return nil, err
	}
	if _, err = part.Write(jpeg); err != nil {
		return nil, err
	}
	if err = form.WriteField("pool", pool); err != nil {
		return nil, err
	}
	if err = form.WriteField("topk", strconv.Itoa(boothLensTopK)); err != nil {
		return nil, err
	}
	if err = form.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", form.FormDataContentType())
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("暂时连不上 BOOTH Lens，请稍后重试")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, errors.New("BOOTH Lens API Key 无效或权限不足，请联系管理员检查设置")
	case http.StatusTooManyRequests:
		seconds, _ := strconv.Atoi(response.Header.Get("Retry-After"))
		return nil, boothLensRateLimit{seconds: seconds}
	case http.StatusServiceUnavailable:
		return nil, errors.New("BOOTH Lens 搜索服务暂时不可用，请稍后重试")
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return nil, errors.New("BOOTH Lens 无法处理这张图片，请换一张图片")
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("BOOTH Lens 搜索失败（HTTP %d）", response.StatusCode)
	}
	var found struct {
		Hits []boothLensHit `json:"hits"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&found); err != nil || found.Hits == nil {
		return nil, errors.New("BOOTH Lens 返回的搜索结果无法读取")
	}
	return found.Hits[:min(len(found.Hits), boothLensTopK)], nil
}

func (lib *library) boothLensResults(rows []boothLensHit, vis *visibility) []partHit {
	lib.mu.RLock()
	defer lib.mu.RUnlock()
	local := make(map[string]string)
	if lib.index != nil {
		for _, item := range lib.index.Items {
			if item.Booth != "" && local[item.Booth] == "" && vis.allows(lib, item) {
				local[item.Booth] = item.ID
			}
		}
	}
	hits := make([]partHit, 0, len(rows))
	seen := make(map[int64]bool)
	for _, row := range rows { // API 已按商品级排序，保留返回顺序。
		if row.ItemID <= 0 || seen[row.ItemID] {
			continue
		}
		id := strconv.FormatInt(row.ItemID, 10)
		title := firstRunes(strings.TrimSpace(row.Name), 200)
		if !vis.streamBoothVisible(lib, id, title) {
			continue
		}
		seen[row.ItemID] = true
		if title == "" {
			title = "BOOTH #" + id
		}
		thumb := boothLensImage(row.Evidence)
		if thumb == "" {
			thumb = boothLensImage(row.Image)
		}
		hits = append(hits, partHit{Booth: id, Title: title, URL: "https://booth.pm/ja/items/" + id,
			Thumb: thumb, Score: row.Score, InLib: local[id]})
	}
	return hits
}

func (lib *library) handleBoothLens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if user := currentUser(r); user == nil || user.Role == roleGuest || !user.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "BOOTH Lens 搜图需要「商品来源与 BOOTH」权限"})
		return
	}
	key := lib.loadBoothLens().Key
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, map[string]bool{"configured": key != ""})
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	if key == "" {
		writeJSON(w, 409, map[string]string{"error": "请先由管理员配置 BOOTH Lens API Key"})
		return
	}
	var body struct {
		Image   string `json:"image"`
		Pool    string `json:"pool"`
		Consent bool   `json:"consent"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, partFindImageMax*4/3+4096)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "参考图格式不对或超过 6 MB"})
		return
	}
	if !body.Consent || (body.Pool != "clothing" && body.Pool != "hair") {
		writeJSON(w, 400, map[string]string{"error": "请选择衣装或发型，并确认 BOOTH Lens 会收到并保存查询图片"})
		return
	}
	const jpegPrefix = "data:image/jpeg;base64,"
	image := partShrinkDataURL(body.Image, 1280)
	if image == "" {
		writeJSON(w, 400, map[string]string{"error": "这张参考图打不开，请换一张图片"})
		return
	}
	data, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(image, jpegPrefix))
	rows, err := requestBoothLens(r.Context(), boothLensClient, boothLensOrigin+"/api/search", key, body.Pool, data)
	if err != nil {
		status := http.StatusBadGateway
		if limit, ok := err.(boothLensRateLimit); ok {
			status = http.StatusTooManyRequests
			if limit.seconds > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(limit.seconds))
			}
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"hits": lib.boothLensResults(rows, lib.visibilityFor(r))})
}
