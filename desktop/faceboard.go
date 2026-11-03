package main

// 捏脸工作台（/face，页面 face.html）：左边参考图和模型现在的正脸并排，下面一条每一轮的截图；
// 右边按眼、眉、鼻、嘴、脸型、耳分组的滑条，可以自己拖，和捏之前不一样的高亮；下面说要求、让 AI 照图捏、拍一张、全部退回。
// AI 照图捏用的就是 AI 改模的对话（aifix_agent.go），对话里捏的每一轮也会出现在这里。
//
//	GET  /face?path=                          页面
//	GET  /api/face/state?path=                {avatar, mesh, shapes: [{name, weight, before, group}], rounds, reference, changed, error}
//	POST /api/face/set {path, weights}        自己拖滑条
//	POST /api/face/capture {path, angle}      拍一张，记成一轮
//	POST /api/face/round {path, id}           退回到某一轮
//	POST /api/face/reset {path}               全部退回捏之前
//	POST /api/face/reference {path, image}    换参考图（空字符串 = 去掉）
//	POST /api/face/ai {path, provider, text}  让 AI 照图捏（参考图还没发给这次对话时附上）

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed face.html
var facePage []byte

const faceMaxRounds = 30

type faceRound struct {
	ID      int                `json:"id"`
	Image   string             `json:"image"`
	At      int64              `json:"at"`
	By      string             `json:"by"` // ai | you
	Weights map[string]float64 `json:"-"`  // 拍的时候的数值，「退回这一轮」用
}

// faceSession：一个工程的捏脸记录。桌面版关掉就没了（Unity 的 Ctrl+Z 还在）。
type faceSession struct {
	mu        sync.Mutex
	avatar    string
	before    map[string]float64 // 第一次读到的数值
	touched   bool               // 捏过（「全部退回」能用）
	rounds    []faceRound
	nextID    int
	reference string
}

var faceSessions = struct {
	sync.Mutex
	m map[string]*faceSession
}{m: map[string]*faceSession{}}

func faceSessionFor(project string) *faceSession {
	key := strings.ToLower(filepath.Clean(project))
	faceSessions.Lock()
	defer faceSessions.Unlock()
	s := faceSessions.m[key]
	if s == nil {
		s = &faceSession{}
		faceSessions.m[key] = s
	}
	return s
}

type faceShape struct {
	Name   string  `json:"name"`
	Weight float64 `json:"weight"`
}

func parseFaceList(result string) (string, string, []faceShape, bool) {
	var out struct {
		Avatar string      `json:"avatar"`
		Mesh   string      `json:"mesh"`
		Shapes []faceShape `json:"blendShapes"`
	}
	if !faceData(result, &out) || out.Avatar == "" {
		return "", "", nil, false
	}
	return out.Avatar, out.Mesh, out.Shapes, true
}

// note：vrc_face 的结果。第一次读到这个模型时记下原值；set 调到了就算捏过
func (s *faceSession) note(args map[string]any, result string, failed bool) {
	if failed {
		return
	}
	action, _ := args["action"].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch action {
	case "list":
		avatar, _, shapes, ok := parseFaceList(result)
		if !ok || avatar == s.avatar && s.before != nil {
			return
		}
		s.avatar, s.before, s.touched, s.rounds = avatar, map[string]float64{}, false, nil
		for _, sh := range shapes {
			s.before[sh.Name] = sh.Weight
		}
	case "set":
		if s.before != nil && !strings.Contains(result, `"applied":0`) {
			s.touched = true
		}
	}
}

func (s *faceSession) changed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.before != nil && s.touched
}

// faceList：读一次形态键，顺便记下原值
func faceList(project, avatar string) (string, string, []faceShape, error) {
	args := map[string]any{"action": "list"}
	if avatar != "" {
		args["target"] = avatar
	}
	out, err := callUnity(project, "vrc_face", args)
	if err != nil {
		return "", "", nil, err
	}
	name, mesh, shapes, ok := parseFaceList(out)
	if !ok {
		return "", "", nil, faceError(out)
	}
	faceSessionFor(project).note(args, out, false)
	return name, mesh, shapes, nil
}

// faceError：Unity 回的错误里的那句话
func faceError(out string) error {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Result  struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(out), &e)
	for _, msg := range []string{e.Result.Error, e.Result.Message, e.Error, e.Message} {
		if msg != "" {
			return errors.New(msg)
		}
	}
	return errors.New("Unity 的回复看不懂，可能 AI 工具是旧版，先在 AI 改模页更新")
}

// addRound：记一轮截图和当时的数值（AI 拍的也记）
func (s *faceSession) addRound(project, image, by string) faceRound {
	s.mu.Lock()
	avatar := s.avatar
	s.mu.Unlock()
	weights := map[string]float64{}
	if _, _, shapes, err := faceList(project, avatar); err == nil {
		for _, sh := range shapes {
			weights[sh.Name] = sh.Weight
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	r := faceRound{ID: s.nextID, Image: image, At: time.Now().Unix(), By: by, Weights: weights}
	s.rounds = append(s.rounds, r)
	if len(s.rounds) > faceMaxRounds {
		s.rounds = s.rounds[len(s.rounds)-faceMaxRounds:]
	}
	return r
}

func (s *faceSession) roundList() []faceRound {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]faceRound{}, s.rounds...)
}

func (a *desktopApp) faceBusy(project string) error {
	j := a.aiJobFor(project)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status != "idle" {
		return errors.New("AI 还在捏，等它停下或先点停止")
	}
	return nil
}

func faceSet(project, avatar string, weights map[string]any) (string, error) {
	out, err := callUnity(project, "vrc_face", map[string]any{"action": "set", "target": avatar, "weights": weights})
	if err != nil {
		return "", err
	}
	if strings.Contains(out, `"success":false`) || strings.Contains(out, `"status":"error"`) {
		return "", faceError(out)
	}
	return out, nil
}

// restoreFace：全部退回第一次读到的数值
func (a *desktopApp) restoreFace(project string) error {
	if err := a.faceBusy(project); err != nil {
		return err
	}
	s := faceSessionFor(project)
	s.mu.Lock()
	avatar, before, touched := s.avatar, s.before, s.touched
	s.mu.Unlock()
	if before == nil || !touched {
		return errors.New("这次没有捏过脸")
	}
	weights := map[string]any{}
	for name, w := range before {
		weights[name] = w
	}
	if _, err := faceSet(project, avatar, weights); err != nil {
		return errors.New("Unity 没能恢复：" + err.Error())
	}
	s.mu.Lock()
	s.touched = false
	s.mu.Unlock()
	a.aiJobFor(project).add(aiEvent{Kind: "text", Text: "已退回捏脸前的样子（" + avatar + "）"})
	return nil
}

/* ---------- 分组：按形态键名猜是哪个部位 ---------- */

var faceGroups = []struct {
	id string
	re *regexp.Regexp
}{
	// 表情先认：「目_笑い」是表情不是眼型
	{"expression", regexp.MustCompile(`(?i)笑|怒|困|泣|驚|照れ|ウィンク|wink|smile|angry|sad|joy|sorrow|fun|surprise|まばたき|blink|閉じ|close|はぅ|なごみ|じと|にやり|><|＞＜|^(あ|い|う|え|お|ん|ワ|ω|□|▲|∧)$`)},
	{"eye", regexp.MustCompile(`(?i)目|瞳|眼|まぶた|瞼|まつ毛|まつげ|睫|二重|ハイライト|eye|pupil|iris|lash|lid`)},
	{"brow", regexp.MustCompile(`(?i)眉|brow`)},
	{"nose", regexp.MustCompile(`(?i)鼻|nose`)},
	{"mouth", regexp.MustCompile(`(?i)口|唇|歯|舌|牙|八重歯|mouth|lip|teeth|tooth|tongue|fang`)},
	{"ear", regexp.MustCompile(`(?i)耳|(^|[_\s.\-])ears?($|[_\s.\-])`)},
	{"shape", regexp.MustCompile(`(?i)輪郭|顎|あご|アゴ|頬|ほお|ほほ|顔|cheek|jaw|chin|face|head`)},
}

func faceGroup(name string) string {
	for _, g := range faceGroups {
		if g.re.MatchString(name) {
			return g.id
		}
	}
	return "other"
}

/* ---------- 接口 ---------- */

func (a *desktopApp) handleFaceAPI(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && r.URL.Path == "/face" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(facePage)
		return true
	}
	if !strings.HasPrefix(r.URL.Path, "/api/face/") {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Path, Provider, Text, Image, Angle string
		ID                                 int
		Weights                            map[string]float64
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, aiMaxImageBytes+1<<20)).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
			return true
		}
	}
	project := body.Path
	if r.Method == http.MethodGet {
		project = r.URL.Query().Get("path")
	}
	if !aiReady(w, project) {
		return true
	}
	// Unity 没开时 callUnity 会等很久（编译期间的重试），这里直接说
	if _, online := mcpPort(project); !online && r.URL.Path != "/api/face/reference" {
		if r.Method == http.MethodGet {
			writeJSON(w, 200, map[string]any{"error": "连不上 Unity：请打开这个工程，并确认 AI 改模页里 AI 工具已装好", "shapes": []any{}, "rounds": faceSessionFor(project).roundList()})
			return true
		}
		if r.URL.Path != "/api/face/ai" {
			writeJSON(w, 409, map[string]string{"error": "连不上 Unity：请打开这个工程"})
			return true
		}
	}
	s := faceSessionFor(project)
	fail := func(code int, err error) bool {
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return true
	}
	switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/face/") {
	case "GET state":
		s.mu.Lock()
		avatar := s.avatar
		s.mu.Unlock()
		out := map[string]any{}
		name, mesh, shapes, err := faceList(project, avatar)
		if err != nil && avatar != "" { // 记着的模型不在场景里了：让 Unity 自己找
			name, mesh, shapes, err = faceList(project, "")
		}
		if err != nil {
			out["error"] = err.Error()
		}
		s.mu.Lock()
		list := []map[string]any{}
		for _, sh := range shapes {
			before, ok := s.before[sh.Name]
			if !ok {
				before = sh.Weight
			}
			list = append(list, map[string]any{"name": sh.Name, "weight": sh.Weight, "before": before, "group": faceGroup(sh.Name)})
		}
		out["avatar"], out["mesh"], out["shapes"] = name, mesh, list
		out["rounds"], out["reference"], out["changed"] = append([]faceRound{}, s.rounds...), s.reference, s.before != nil && s.touched
		s.mu.Unlock()
		writeJSON(w, 200, out)
	case "POST set":
		if err := a.faceBusy(project); err != nil {
			return fail(409, err)
		}
		if len(body.Weights) == 0 || len(body.Weights) > 500 {
			return fail(400, errors.New("没有要改的滑条"))
		}
		s.mu.Lock()
		avatar := s.avatar
		s.mu.Unlock()
		weights := map[string]any{}
		for k, v := range body.Weights {
			weights[k] = v
		}
		out, err := faceSet(project, avatar, weights)
		if err != nil {
			return fail(502, err)
		}
		s.note(map[string]any{"action": "set"}, out, false)
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST capture":
		if err := a.faceBusy(project); err != nil {
			return fail(409, err)
		}
		angle := body.Angle
		if angle != "three_quarter" && angle != "side" {
			angle = "front"
		}
		s.mu.Lock()
		avatar := s.avatar
		s.mu.Unlock()
		out, err := callUnity(project, "vrc_face", map[string]any{"action": "capture", "target": avatar, "angle": angle})
		if err != nil {
			return fail(502, err)
		}
		_, shot := faceShot("vrc_face", map[string]any{"action": "capture"}, out)
		if shot == "" {
			return fail(502, faceError(out))
		}
		writeJSON(w, 200, s.addRound(project, shot, "you"))
	case "POST round":
		if err := a.faceBusy(project); err != nil {
			return fail(409, err)
		}
		s.mu.Lock()
		var round *faceRound
		for i := range s.rounds {
			if s.rounds[i].ID == body.ID {
				round = &s.rounds[i]
			}
		}
		avatar := s.avatar
		weights := map[string]any{}
		if round != nil {
			for k, v := range round.Weights {
				weights[k] = v
			}
		}
		s.mu.Unlock()
		if round == nil || len(weights) == 0 {
			return fail(404, errors.New("这一轮没有记下数值"))
		}
		out, err := faceSet(project, avatar, weights)
		if err != nil {
			return fail(502, err)
		}
		s.note(map[string]any{"action": "set"}, out, false)
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST reset":
		if err := a.restoreFace(project); err != nil {
			return fail(409, err)
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST reference":
		if body.Image != "" {
			if err := checkImages([]string{body.Image}); err != nil {
				return fail(400, err)
			}
		}
		s.mu.Lock()
		s.reference = body.Image
		s.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})
	case "POST ai":
		s.mu.Lock()
		ref := s.reference
		s.mu.Unlock()
		text := strings.TrimSpace(body.Text)
		if text == "" {
			if ref == "" {
				return fail(400, errors.New("先放一张参考图，或说说要怎么捏"))
			}
			text = "照参考图给模型捏脸"
		}
		var images []string
		if ref != "" && !a.faceRefSent(project, ref) {
			images = []string{ref}
		}
		if err := a.startChat(project, body.Provider, "【捏脸工作台】"+text, images...); err != nil {
			return fail(409, err)
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 404, map[string]string{"error": "没有这个接口"})
	}
	return true
}

// faceRefSent：这张参考图已经在这次对话里发过了，不用再发
func (a *desktopApp) faceRefSent(project, ref string) bool {
	j := a.aiJobFor(project)
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, m := range j.history {
		for _, img := range m.Images {
			if img == ref {
				return true
			}
		}
	}
	return false
}
