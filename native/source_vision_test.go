package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Google 识图 API：从网页检测结果里挑商店商品页和 BOOTH 图床上的商品图，按证据强弱排序；
// 密钥放请求头；密钥 / 计费 / 额度问题要让整个任务暂停。
func TestVisionCandidates(t *testing.T) {
	var web visionWeb
	json.Unmarshal([]byte(`{
	  "pagesWithMatchingImages": [
	    {"url": "https://example.com/blog/post", "pageTitle": "某博客", "fullMatchingImages": [{"url": "https://booth.pximg.net/abc/i/111111/x_base_resized.jpg"}]},
	    {"url": "https://booth.pm/ja/items/222222", "pageTitle": "<b>Cat</b> Techwear &amp; more", "partialMatchingImages": [{"url": "https://booth.pximg.net/c/72x72_a2_g5/def/i/222222/y.jpg"}]},
	    {"url": "https://shop.booth.pm/items/333333", "pageTitle": "Exact", "fullMatchingImages": [{"url": "https://example.com/a.jpg"}]},
	    {"url": "https://someone.gumroad.com/l/abc", "pageTitle": "Gum", "partialMatchingImages": [{"url": "https://example.com/b.jpg"}]}
	  ],
	  "visuallySimilarImages": [{"url": "https://booth.pximg.net/zz/i/444444/z.jpg"}, {"url": "https://booth.pximg.net/zz/i/111111/w.jpg"}],
	  "bestGuessLabels": [{"label": "cat techwear"}]
	}`), &web)
	got := visionCandidates(web)
	var ids []string
	for _, c := range got {
		n, _ := normalizeSource(c.sourceCandidate)
		ids = append(ids, n.URL)
	}
	want := []string{
		"https://booth.pm/ja/items/333333",  // 商品页有完全相同的图
		"https://booth.pm/ja/items/222222",  // 商品页有部分相同的图
		"https://someone.gumroad.com/l/abc", // 同上（Gumroad）
		"https://booth.pm/ja/items/111111",  // 别的网页里出现的 BOOTH 商品图完全相同
		"https://booth.pm/ja/items/444444",  // 相似
	}
	if strings.Join(ids, " ") != strings.Join(want, " ") {
		t.Fatalf("候选或顺序不对：\n得到 %v\n期望 %v", ids, want)
	}
	if got[1].Name != "Cat Techwear & more" || !strings.HasPrefix(got[1].Thumb, "https://booth.pximg.net/") {
		t.Fatalf("商品页标题应去掉标签、带上 BOOTH 图：%+v", got[1])
	}
	if !strings.Contains(got[3].Evidence, "完全相同") || !strings.Contains(got[4].Evidence, "相似") {
		t.Fatalf("证据说明不对：%q %q", got[3].Evidence, got[4].Evidence)
	}
}

func TestCallVision(t *testing.T) {
	status, body := 200, `{"responses":[{"webDetection":{"pagesWithMatchingImages":[{"url":"https://booth.pm/ja/items/5070785","pageTitle":"Karin","fullMatchingImages":[{"url":"https://x"}]}]}}]}`
	var gotKey, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("X-Goog-Api-Key"), r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), "WEB_DETECTION") {
			t.Errorf("请求里没有 WEB_DETECTION：%s", b)
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	old := visionURL
	visionURL = srv.URL
	defer func() { visionURL = old }()

	res, err := searchVision(context.Background(), "AIzaSyTESTKEY0123456789abcdefghijklmn", []byte("jpeg"))
	if err != nil || !res.Complete || len(res.Candidates) != 1 || res.Candidates[0].URL != "https://booth.pm/ja/items/5070785" {
		t.Fatalf("应得到 1 个候选：%+v %v", res, err)
	}
	if gotKey == "" || strings.Contains(gotQuery, "key=") {
		t.Fatalf("密钥应在请求头、不在网址里：header=%q query=%q", gotKey, gotQuery)
	}

	for _, tc := range []struct {
		status int
		body   string
		want   string
		block  bool
	}{
		{400, `{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}`, "密钥不对", true},
		{403, `{"error":{"code":403,"message":"This API method requires billing to be enabled.","status":"PERMISSION_DENIED"}}`, "计费", true},
		{403, `{"error":{"code":403,"message":"Cloud Vision API has not been used in project 123 before or it is disabled.","status":"PERMISSION_DENIED"}}`, "启用", true},
		{429, `{"error":{"code":429,"message":"Quota exceeded","status":"RESOURCE_EXHAUSTED"}}`, "额度", true},
		{500, `{"error":{"code":500,"message":"Internal error","status":"INTERNAL"}}`, "HTTP 500", false},
	} {
		status, body = tc.status, tc.body
		res, err := searchVision(context.Background(), "AIzaSyTESTKEY0123456789abcdefghijklmn", []byte("jpeg"))
		msg := res.Error
		if err != nil {
			msg = err.Error()
		}
		if !strings.Contains(msg, tc.want) || res.Blocked != tc.block {
			t.Errorf("HTTP %d：得到 %q blocked=%v，期望含 %q blocked=%v", tc.status, msg, res.Blocked, tc.want, tc.block)
		}
	}
}

func TestVisionKeyPattern(t *testing.T) {
	for k, ok := range map[string]bool{
		"AIzaSyTESTKEY0123456789abcdefghijklmn": true,
		"short":                                 false,
		"AIza key with spaces 0123456789abcdef": false,
	} {
		if visionKeyPattern.MatchString(k) != ok {
			t.Errorf("%q 期望 %v", k, ok)
		}
	}
}
