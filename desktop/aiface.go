package main

// AI 捏脸：用户在 AI 改模的对话里附一张参考图，AI 用 vrc_face（third_party/unity-mcp/Editor/Tools/VrcFace.cs）
// 读脸部的形态键、按图调数值、从正面拍一张脸再对比。截图不能放进工具结果（DeepSeek 只收用户消息里的图），
// 所以从结果里取出来，作为下一条用户消息发给 AI；页面上也显示出来。
// 第一次读到某个模型的形态键时记下原来的数值，「退回捏脸前」按它恢复（AI 改模关掉后就没了，Unity 的 Ctrl+Z 仍可用）。

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

const (
	aiDeepSeekVision = "deepseek-flash" // 能看图的 DeepSeek 模型：对话里有图时换成它
	aiKeepShots      = 2                // 发给 AI 时保留最近几张截图，更早的换成一句话，省 token
	aiMaxImages      = 2                // 一条消息最多附几张图
	aiMaxImageBytes  = 6 << 20          // 每张图 data URL 的长度上限
	aiFaceResult     = 64 << 10         // vrc_face list 的结果可能很长（几百个形态键），给它更大的截断上限
)

var aiImageURL = regexp.MustCompile(`^data:image/(png|jpeg|webp|gif);base64,[A-Za-z0-9+/=]+$`)

// checkImages：只收 data URL 形式的 PNG / JPEG / WebP / GIF
func checkImages(images []string) error {
	if len(images) > aiMaxImages {
		return errors.New("一次最多附 2 张图")
	}
	for _, img := range images {
		if len(img) > aiMaxImageBytes || !aiImageURL.MatchString(img) {
			return errors.New("图片格式不对或太大（要 PNG、JPEG、WebP 或 GIF，6 MB 以内）")
		}
	}
	return nil
}

// faceData：Unity 桥的回复是 {"status":"success","result":{"success":true,"data":{…}}}，也接受直接的 {"data":{…}}
func faceData(result string, into any) bool {
	var wrap struct {
		Data   json.RawMessage `json:"data"`
		Result struct {
			Data json.RawMessage `json:"data"`
		} `json:"result"`
	}
	if json.Unmarshal([]byte(result), &wrap) != nil {
		return false
	}
	data := wrap.Result.Data
	if len(data) == 0 {
		data = wrap.Data
	}
	return len(data) > 0 && json.Unmarshal(data, into) == nil
}

type aiFaceBefore struct {
	Avatar  string
	Weights map[string]float64
	Changed bool
}

// faceShot：vrc_face capture 的结果里取出截图，结果换成一句话（截图另外发）
func faceShot(name string, args map[string]any, result string) (string, string) {
	if name != "vrc_face" || args["action"] != "capture" {
		return result, ""
	}
	var out struct {
		Image string `json:"image"`
	}
	if !faceData(result, &out) || !aiImageURL.MatchString(out.Image) {
		return result, ""
	}
	return `{"success":true,"message":"拍好了，截图在下一条消息里"}`, out.Image
}

// noteFace：第一次读到这个模型的形态键时记下原值；调过就标记，页面显示「退回捏脸前」
func (j *aiJob) noteFace(args map[string]any, result string, failed bool) {
	if failed {
		return
	}
	action, _ := args["action"].(string)
	j.mu.Lock()
	defer j.mu.Unlock()
	switch action {
	case "list":
		var out struct {
			Avatar string `json:"avatar"`
			Shapes []struct {
				Name   string  `json:"name"`
				Weight float64 `json:"weight"`
			} `json:"blendShapes"`
		}
		if !faceData(result, &out) || out.Avatar == "" {
			return
		}
		if j.face != nil && j.face.Avatar == out.Avatar {
			return
		}
		before := &aiFaceBefore{Avatar: out.Avatar, Weights: map[string]float64{}}
		for _, s := range out.Shapes {
			before.Weights[s.Name] = s.Weight
		}
		j.face = before
	case "set":
		if j.face != nil && !strings.Contains(result, `"applied":0`) {
			j.face.Changed = true
		}
	}
}

// restoreFace：把这次对话里第一次读到的数值写回去
func (a *desktopApp) restoreFace(project string) error {
	j := a.aiJobFor(project)
	j.mu.Lock()
	face, busy := j.face, j.status != "idle"
	j.mu.Unlock()
	if busy {
		return errors.New("AI 还在做事，等它停下或先点停止")
	}
	if face == nil || !face.Changed {
		return errors.New("这次没有捏过脸")
	}
	weights := map[string]any{}
	for name, w := range face.Weights {
		weights[name] = w
	}
	out, err := callUnity(project, "vrc_face", map[string]any{"action": "set", "target": face.Avatar, "weights": weights})
	if err != nil {
		return err
	}
	if strings.Contains(out, `"success":false`) {
		return errors.New("Unity 没能恢复：" + out)
	}
	j.mu.Lock()
	face.Changed = false
	j.mu.Unlock()
	j.add(aiEvent{Kind: "text", Text: "已退回捏脸前的样子（" + face.Avatar + "）"})
	return nil
}

// aiImagesKept：发给 AI 时哪些消息带图：用户自己附的都带，AI 拍的截图只带最近 aiKeepShots 张
func aiImagesKept(history []aiMsg) []bool {
	keep := make([]bool, len(history))
	shots := 0
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if len(m.Images) == 0 {
			continue
		}
		if !m.Shot {
			keep[i] = true
		} else if shots < aiKeepShots {
			keep[i] = true
			shots++
		}
	}
	return keep
}

func aiHasImages(history []aiMsg) bool {
	for _, m := range history {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

// aiUserText：截图被省掉时，在文字里说一声
func aiUserText(m aiMsg, kept bool) string {
	if len(m.Images) > 0 && !kept {
		return m.Text + "（这张截图已省略，以后面更新的截图为准）"
	}
	return m.Text
}
