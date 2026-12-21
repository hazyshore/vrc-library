package main

import (
	"bytes"
	"context"
	"embed"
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

//go:embed booth_lens_defaults
var boothLensDefaults embed.FS

var builtinBoothLensKey = func() string {
	data, _ := boothLensDefaults.ReadFile("booth_lens_defaults/local.key")
	key := strings.TrimSpace(string(data))
	if !validBoothLensKey(key) {
		return ""
	}
	return key
}()

func validBoothLensKey(key string) bool {
	return len(key) <= 512 && boothLensKeyPattern.MatchString(key)
}

var boothLensClient = &http.Client{
	Timeout:       120 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type boothLensConfig struct {
	Key      string `json:"key,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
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

const boothLensDailyLimit = 3

var errBoothLensExhausted = errors.New("今天的 3 次共享额度已用完。明天再试，或到 BOOTH Lens 官网注册并填写个人 Key。")

// 与 BOOTH Lens 一样，按北京时间零点重置，不依赖 NAS 的系统时区。
func boothLensDay(now time.Time) string {
	return now.UTC().Add(8 * time.Hour).Format(time.DateOnly)
}

func boothLensRemaining(a *account, day string) int {
	if a.LensDay != day {
		return boothLensDailyLimit
	}
	return max(0, boothLensDailyLimit-a.LensUsed)
}

// 先在账号锁内占用一次并落盘，避免多个标签页同时使用最后一次额度。
// 请求失败只退回原来那一天的次数，不改动新一天的用量。
func (s *accountStore) changeBoothLensUsage(user *account, day string, reserve bool) error {
	if s == nil {
		return errors.New("无法读取素材库账号")
	}
	return s.update(user.Name, func(a *account) error {
		if a.Created != user.Created {
			return errors.New("素材库账号已变更")
		}
		if !reserve {
			if a.LensDay == day && a.LensUsed > 0 {
				a.LensUsed--
			}
			return nil
		}
		if boothLensRemaining(a, day) == 0 {
			return errBoothLensExhausted
		}
		if a.LensDay != day {
			a.LensDay, a.LensUsed = day, 0
		}
		a.LensUsed++
		return nil
	})
}

func boothLensPersonalFile(a *account) string {
	return "booth-lens-" + buyerProfile("booth-lens", a) + ".json"
}

type boothLensAccess struct {
	Configured       bool `json:"configured"`
	Personal         bool `json:"personal"`
	Shared           bool `json:"shared"`
	DailyLimit       int  `json:"dailyLimit"`
	Remaining        int  `json:"remaining"`
	BuiltinAvailable bool `json:"builtinAvailable"`
	BuiltinShared    bool `json:"builtinShared"`
	key              string
}

func (lib *library) boothLensAccess(user *account) (boothLensAccess, error) {
	var personal boothLensConfig
	if err := lib.readStoreConfig(boothLensPersonalFile(user), &personal); err != nil && !os.IsNotExist(err) {
		return boothLensAccess{}, errors.New("个人 Key 读取失败，请重新保存或清除")
	}
	conf := lib.loadBoothLens()
	var shared string
	useBuiltin := !conf.Disabled && conf.Key == "" && builtinBoothLensKey != ""
	if useBuiltin {
		shared = builtinBoothLensKey
	} else if !conf.Disabled {
		shared = conf.Key
	}
	key := personal.Key
	if key == "" {
		key = shared
	}
	return boothLensAccess{
		Configured: key != "", Personal: personal.Key != "", Shared: shared != "",
		DailyLimit: boothLensDailyLimit, Remaining: boothLensRemaining(user, boothLensDay(time.Now())), key: key,
		BuiltinAvailable: builtinBoothLensKey != "", BuiltinShared: useBuiltin,
	}, nil
}

func (lib *library) handleBoothLensSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user := currentUser(r)
	if user == nil || user.Role == roleGuest || !user.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "需要「商品来源与 BOOTH」权限"})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, 405, map[string]string{"error": "需要 POST"})
		return
	}
	var body struct {
		Key        string `json:"key"`
		Clear      bool   `json:"clear"`
		Personal   bool   `json:"personal"`
		UseBuiltin bool   `json:"useBuiltin"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "BOOTH Lens 设置格式不对"})
		return
	}
	if !body.Personal && !isAdmin(r) {
		writeJSON(w, 403, map[string]string{"error": "只有管理员能修改共享 Key"})
		return
	}
	if body.UseBuiltin && (body.Personal || body.Clear || builtinBoothLensKey == "") {
		writeJSON(w, 400, map[string]string{"error": "当前无法恢复内置共享 Key"})
		return
	}
	key := strings.TrimSpace(body.Key)
	if body.Clear || body.UseBuiltin {
		key = ""
	} else if !validBoothLensKey(key) {
		writeJSON(w, 400, map[string]string{"error": "请填写以 bl_live_ 开头的 BOOTH Lens API Key"})
		return
	}
	var err error
	if body.Personal {
		name := boothLensPersonalFile(user)
		if body.Clear {
			err = os.Remove(lib.dataPath(name))
			if os.IsNotExist(err) {
				err = nil
			}
		} else {
			err = lib.writeStoreConfig(name, boothLensConfig{Key: key})
		}
	} else {
		err = writeJSONAtomic(lib.dataPath("booth-lens.json"), boothLensConfig{Key: key, Disabled: body.Clear})
	}
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "BOOTH Lens 设置保存失败"})
		return
	}
	access, err := lib.boothLensAccess(user)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, access)
}

type boothLensHit struct {
	ItemID   int64   `json:"item_id"`
	Name     string  `json:"name"`
	Image    string  `json:"image_url"`
	Evidence string  `json:"evidence_url"`
	Score    float64 `json:"score"`
	Hearts   int     `json:"hearts"`
}

type boothLensInstance struct {
	Group string         `json:"group"`
	Pool  string         `json:"pool"`
	Box   []float64      `json:"box"`
	Tier  string         `json:"tier"`
	Hits  []boothLensHit `json:"hits"`
}

type boothLensResponse struct {
	Hits      []boothLensHit      `json:"hits"`
	Instances []boothLensInstance `json:"instances"`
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

func requestBoothLens(ctx context.Context, client *http.Client, key, pool string, decompose bool, jpeg []byte) (*boothLensResponse, error) {
	endpoint, fileField, option, value := "/api/search", "files", "pool", pool
	if decompose {
		endpoint, fileField, option, value = "/api/decompose", "file", "detail", "full"
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="` + fileField + `"; filename="query.jpg"`},
		"Content-Type":        {"image/jpeg"},
	})
	if err != nil {
		return nil, err
	}
	if _, err = part.Write(jpeg); err != nil {
		return nil, err
	}
	if err = form.WriteField(option, value); err != nil {
		return nil, err
	}
	if err = form.WriteField("topk", strconv.Itoa(boothLensTopK)); err != nil {
		return nil, err
	}
	if err = form.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, boothLensOrigin+endpoint, &body)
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
		return nil, errors.New("BOOTH Lens API Key 无效或权限不足，请检查个人 Key 或联系管理员")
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
	var found boothLensResponse
	if err = json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&found); err != nil ||
		(decompose && found.Instances == nil) || (!decompose && found.Hits == nil) {
		return nil, errors.New("BOOTH Lens 返回的搜索结果无法读取")
	}
	return &found, nil
}

func (lib *library) boothLensResults(found *boothLensResponse, vis *visibility, user string) map[string]any {
	_, owned := lib.catalogOwnedStatus(user)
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
	filter := func(rows []boothLensHit) []partHit {
		rows = rows[:min(len(rows), boothLensTopK)]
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
				Thumb: thumb, Score: row.Score, InLib: local[id], Owned: len(owned[id]) > 0, Hearts: row.Hearts})
		}
		return hits
	}
	if found.Instances == nil {
		return map[string]any{"hits": filter(found.Hits)}
	}
	instances := make([]map[string]any, 0, len(found.Instances))
	for _, instance := range found.Instances {
		instances = append(instances, map[string]any{
			"group": firstRunes(instance.Group, 40), "pool": firstRunes(instance.Pool, 24),
			"box": instance.Box, "tier": firstRunes(instance.Tier, 24), "hits": filter(instance.Hits),
		})
	}
	return map[string]any{"instances": instances}
}

func (lib *library) handleBoothLens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user := currentUser(r)
	if user == nil || user.Role == roleGuest || !user.can(permBooth) {
		writeJSON(w, 403, map[string]string{"error": "BOOTH Lens 搜图需要「商品来源与 BOOTH」权限"})
		return
	}
	access, err := lib.boothLensAccess(user)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, access)
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	if !access.Configured {
		writeJSON(w, 409, map[string]string{"error": "请到 BOOTH Lens 官网注册并填写个人 Key，或联系管理员配置共享 Key"})
		return
	}
	var body struct {
		Image     string `json:"image"`
		Pool      string `json:"pool"`
		Decompose bool   `json:"decompose"`
		Consent   bool   `json:"consent"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, partFindImageMax*4/3+4096)).Decode(&body) != nil {
		writeJSON(w, 400, map[string]string{"error": "参考图格式不对或超过 6 MB"})
		return
	}
	if !body.Consent || (!body.Decompose && body.Pool != "clothing" && body.Pool != "hair" && body.Pool != "accessories") {
		writeJSON(w, 400, map[string]string{"error": "请选择检索方式，并确认 BOOTH Lens 会收到并保存查询图片"})
		return
	}
	const jpegPrefix = "data:image/jpeg;base64,"
	image := partShrinkDataURL(body.Image, 1280)
	if image == "" {
		writeJSON(w, 400, map[string]string{"error": "这张参考图打不开，请换一张图片"})
		return
	}
	data, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(image, jpegPrefix))
	day := boothLensDay(time.Now())
	if !access.Personal {
		if err := lib.accounts.changeBoothLensUsage(user, day, true); err != nil {
			if errors.Is(err, errBoothLensExhausted) {
				writeJSON(w, 429, map[string]string{"error": err.Error()})
			} else {
				writeJSON(w, 500, map[string]string{"error": "无法记录 BOOTH Lens 共享额度，请稍后重试"})
			}
			return
		}
	}
	found, err := requestBoothLens(r.Context(), boothLensClient, access.key, body.Pool, body.Decompose, data)
	if err != nil {
		if !access.Personal {
			if refundErr := lib.accounts.changeBoothLensUsage(user, day, false); refundErr != nil {
				writeJSON(w, 500, map[string]string{"error": "BOOTH Lens 查询失败，未能退回共享额度"})
				return
			}
		}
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
	writeJSON(w, 200, lib.boothLensResults(found, lib.visibilityFor(r), user.Name))
}
