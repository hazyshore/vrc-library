package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 自动搜图的「Google 识图 API」引擎：Google Cloud Vision 的网页检测（WEB_DETECTION）。
// 官方接口，按次计费（每月前 1000 次免费），不用浏览器、不会遇到验证码。素材库直接调用，
// 经「访问 BOOTH 的代理」（boothNet：Google 接口在国内要走代理，代理不可用时回退直连）。
// 从结果里收集：含相同 / 相似图片的商店商品页，以及 BOOTH 图床（booth.pximg.net/…/i/<商品号>/…）上的商品图。
// API 密钥存在数据目录 source-vision.json，不进普通备份、不回传给页面。

const visionEndpoint = "https://vision.googleapis.com/v1/images:annotate"

var (
	visionClient = &http.Client{Timeout: 45 * time.Second, Transport: boothNet,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	visionMu  sync.Mutex
	visionKey string
	// 测试里替换成假服务器
	visionURL = visionEndpoint
)

var visionKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_\-]{30,60}$`)

func (lib *library) loadVisionKey() string {
	visionMu.Lock()
	defer visionMu.Unlock()
	if visionKey == "" {
		var c struct {
			Key string `json:"key"`
		}
		if b, err := os.ReadFile(lib.dataPath("source-vision.json")); err == nil && json.Unmarshal(b, &c) == nil {
			visionKey = c.Key
		}
	}
	return visionKey
}

type visionImage struct {
	URL string `json:"url"`
}

type visionWeb struct {
	Pages []struct {
		URL     string        `json:"url"`
		Title   string        `json:"pageTitle"`
		Full    []visionImage `json:"fullMatchingImages"`
		Partial []visionImage `json:"partialMatchingImages"`
	} `json:"pagesWithMatchingImages"`
	Full    []visionImage `json:"fullMatchingImages"`
	Partial []visionImage `json:"partialMatchingImages"`
	Similar []visionImage `json:"visuallySimilarImages"`
	Best    []struct {
		Label string `json:"label"`
	} `json:"bestGuessLabels"`
}

// callVision：把封面（JPEG）发给 Vision API，返回网页检测结果。
func callVision(ctx context.Context, key string, jpeg []byte) (visionWeb, error) {
	body, _ := json.Marshal(map[string]any{"requests": []any{map[string]any{
		"image":    map[string]string{"content": base64.StdEncoding.EncodeToString(jpeg)},
		"features": []any{map[string]any{"type": "WEB_DETECTION", "maxResults": 50}},
	}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, visionURL, bytes.NewReader(body))
	if err != nil {
		return visionWeb{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", key) // 放请求头，不放网址里（免得出现在日志）
	res, err := visionClient.Do(req)
	if err != nil {
		return visionWeb{}, errors.New("连不上 Google 识图 API（国内需要设好「访问 BOOTH 的代理」）")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	var out struct {
		Responses []struct {
			Web   visionWeb `json:"webDetection"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"responses"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &out) != nil {
		return visionWeb{}, fmt.Errorf("Google 识图 API 返回 HTTP %d，格式无法识别", res.StatusCode)
	}
	if out.Error != nil || res.StatusCode != 200 {
		msg, status := "", ""
		if out.Error != nil {
			msg, status = out.Error.Message, out.Error.Status
		}
		return visionWeb{}, &visionError{code: res.StatusCode, status: status, msg: msg}
	}
	if len(out.Responses) == 0 {
		return visionWeb{}, errors.New("Google 识图 API 没有返回结果")
	}
	if e := out.Responses[0].Error; e != nil {
		return visionWeb{}, errors.New("Google 识图 API：" + e.Message)
	}
	return out.Responses[0].Web, nil
}

type visionError struct {
	code        int
	status, msg string
}

// fatal：密钥 / 计费 / 配额问题，后面的素材也会一样失败，整个任务应暂停。
func (e *visionError) fatal() bool {
	return e.code == 400 && strings.Contains(e.msg, "API key") || e.code == 401 || e.code == 403 || e.code == 429
}

func (e *visionError) Error() string {
	low := strings.ToLower(e.msg)
	switch {
	case strings.Contains(low, "api key not valid") || e.code == 401:
		return "Google 识图 API 密钥不对，请在自动搜图里重新填写"
	case strings.Contains(low, "billing"):
		return "Google Cloud 项目还没开通计费，Vision API 需要绑定付款方式才能用（每月前 1000 次免费）"
	case strings.Contains(low, "has not been used") || strings.Contains(low, "is disabled") || e.status == "PERMISSION_DENIED" && strings.Contains(low, "vision"):
		return "Google Cloud 项目里还没启用 Cloud Vision API，请在控制台「API 和服务」里启用"
	case e.code == 429 || e.status == "RESOURCE_EXHAUSTED":
		return "Google 识图 API 额度用完或请求太快，稍后再试"
	case e.code == 403:
		return "Google 识图 API 拒绝访问（密钥限制了来源或 API？）：" + e.msg
	}
	if e.msg != "" {
		return fmt.Sprintf("Google 识图 API 出错（HTTP %d）：%s", e.code, e.msg)
	}
	return fmt.Sprintf("Google 识图 API 出错（HTTP %d）", e.code)
}

var boothImageItem = regexp.MustCompile(`^https://booth\.pximg\.net/(?:c/[^/]+/)?(?:[^/]+/)?i/(\d{3,10})/`)

var tagPattern = regexp.MustCompile(`<[^>]*>`)

// visionCandidates：按证据强弱排序（商品页里有完全相同的图 > 部分相同 > BOOTH 商品图完全相同 > 部分相同 > 相似）。
func visionCandidates(web visionWeb) []sourceSearchCandidate {
	type pick struct {
		c    sourceSearchCandidate
		rank int
	}
	var picks []pick
	seen := map[string]int{} // 规范化后的链接 → picks 下标
	add := func(raw, name, evidence, thumb string, rank int) {
		c, err := normalizeSource(sourceCandidate{URL: raw})
		if err != nil {
			return
		}
		switch c.Platform {
		case "booth", "gumroad", "jinxxy", "itch.io", "payhip":
		default:
			return
		}
		if i, ok := seen[c.URL]; ok {
			if rank < picks[i].rank {
				picks[i].rank, picks[i].c.Evidence = rank, evidence
			}
			if picks[i].c.Name == "" {
				picks[i].c.Name = name
			}
			if picks[i].c.Thumb == "" {
				picks[i].c.Thumb = thumb
			}
			return
		}
		seen[c.URL] = len(picks)
		picks = append(picks, pick{sourceSearchCandidate{sourceCandidate: sourceCandidate{URL: c.URL, Name: name, Thumb: thumb, Evidence: evidence}}, rank})
	}
	boothImage := func(img, kind string, rank int) {
		if m := boothImageItem.FindStringSubmatch(img); m != nil {
			add("https://booth.pm/ja/items/"+m[1], "", "Google 识图 API："+kind, img, rank)
		}
	}
	for _, p := range web.Pages {
		name := strings.TrimSpace(html.UnescapeString(tagPattern.ReplaceAllString(p.Title, "")))
		thumb := ""
		for _, im := range append(append([]visionImage{}, p.Full...), p.Partial...) {
			if boothImageItem.MatchString(im.URL) {
				thumb = im.URL
				break
			}
		}
		if len(p.Full) > 0 {
			add(p.URL, name, "Google 识图 API：商品页里有和封面完全相同的图", thumb, 0)
		} else {
			add(p.URL, name, "Google 识图 API：商品页里有和封面部分相同的图", thumb, 1)
		}
		for _, im := range p.Full {
			boothImage(im.URL, "BOOTH 商品图和封面完全相同", 2)
		}
		for _, im := range p.Partial {
			boothImage(im.URL, "BOOTH 商品图和封面部分相同", 3)
		}
	}
	for _, im := range web.Full {
		boothImage(im.URL, "BOOTH 商品图和封面完全相同", 2)
	}
	for _, im := range web.Partial {
		boothImage(im.URL, "BOOTH 商品图和封面部分相同", 3)
	}
	for _, im := range web.Similar {
		boothImage(im.URL, "BOOTH 商品图和封面相似（不一定是同一个商品）", 4)
	}
	// 稳定排序：同等证据保持 Google 给的顺序
	for i := 1; i < len(picks); i++ {
		for k := i; k > 0 && picks[k].rank < picks[k-1].rank; k-- {
			picks[k], picks[k-1] = picks[k-1], picks[k]
		}
	}
	out := make([]sourceSearchCandidate, 0, len(picks))
	for _, p := range picks {
		out = append(out, p.c)
	}
	return out
}

// searchVision：一个素材走一次 Vision API，候选的 BOOTH 商品图顺便取回来当预览。
func searchVision(ctx context.Context, key string, jpeg []byte) (sourceSearchResult, error) {
	web, err := callVision(ctx, key, jpeg)
	if err != nil {
		var ve *visionError
		if errors.As(err, &ve) && ve.fatal() {
			return sourceSearchResult{Error: err.Error(), Blocked: true, Complete: true}, nil
		}
		return sourceSearchResult{}, err
	}
	result := sourceSearchResult{Complete: true, Candidates: visionCandidates(web)}
	if len(web.Best) > 0 {
		result.Query = web.Best[0].Label
	}
	if len(result.Candidates) > 6 {
		result.Candidates = result.Candidates[:6]
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 2)
	for i := range result.Candidates {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			result.Candidates[i].Image = autoBoothThumb(ctx, result.Candidates[i].Thumb)
		}(i)
	}
	wg.Wait()
	return result, nil
}

// handleSourceVision：GET /api/source-vision {hasKey}；POST {key} 保存（"" 清除）。只有管理员。
func (lib *library) handleSourceVision(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var b struct {
			Key string `json:"key"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		key := strings.TrimSpace(b.Key)
		if key != "" && !visionKeyPattern.MatchString(key) {
			writeJSON(w, 400, map[string]string{"error": "API 密钥格式不对（Google Cloud 控制台 →「API 和服务」→「凭据」里创建的 API 密钥，一般以 AIza 开头）"})
			return
		}
		if err := writeJSONAtomic(lib.dataPath("source-vision.json"), map[string]string{"key": key}); err != nil {
			writeJSON(w, 500, map[string]string{"error": "保存失败"})
			return
		}
		visionMu.Lock()
		visionKey = key
		visionMu.Unlock()
		if key != "" {
			lib.note(r, "settings", "设置 Google 识图 API 密钥")
		} else {
			lib.note(r, "settings", "清除 Google 识图 API 密钥")
		}
	} else if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "需要 GET 或 POST"})
		return
	}
	writeJSON(w, 200, map[string]bool{"hasKey": lib.loadVisionKey() != ""})
}
