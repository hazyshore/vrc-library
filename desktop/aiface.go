package main

// AI 捏脸：用户在 AI 改模的对话里附一张参考图，AI 用 vrc_face（third_party/unity-mcp/Editor/Tools/VrcFace.cs）
// 读脸部的形态键、按图调数值、从正面拍一张脸再对比。截图不能放进工具结果（DeepSeek 只收用户消息里的图），
// 所以从结果里取出来，作为下一条用户消息发给 AI；页面上也显示出来。
// 捏之前的数值、每一轮的截图记在 faceSession 里（faceboard.go），对话和捏脸工作台共用。

import (
	"encoding/json"
	"errors"
	"regexp"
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
