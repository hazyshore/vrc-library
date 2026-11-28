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
	faceUpdateMessage = "无法确认形态键清单完整。请在 AI 改模页更新该工程的 AI 工具，等 Unity 编译完再查；不能据此判断缺少某组键。"
	aiDeepSeekVision  = "deepseek-flash" // 能看图的 DeepSeek 模型：对话里有图时换成它
	aiKeepShots       = 2                // 发给 AI 时保留最近几张截图，更早的换成一句话，省 token
	aiMaxImages       = 2                // 一条消息最多附几张图
	aiMaxImageBytes   = 6 << 20          // 每张图 data URL 的长度上限
	aiFaceResult      = 64 << 10         // 超出模型单页预算时让调用方重读，不能截断列表 JSON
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

// AI 只读翻页不会改变工作台的撤销目标；只有实际请求写入时才读取完整权重快照。
func execFaceTool(project string, args map[string]any) (string, error) {
	delete(args, "all_weights")
	delete(args, "allWeights")
	action, _ := args["action"].(string)
	if action == "set" {
		target, _ := args["target"].(string)
		avatar, _, _, err := faceList(project, target)
		if err != nil {
			return "", err
		}
		if target == "" {
			args["target"] = avatar
		}
	}
	out, err := callUnity(project, "vrc_face", args)
	if err != nil || action != "list" && action != "" {
		return out, err
	}
	var page struct{ HasMore *bool }
	if !faceData(out, &page) {
		return "", faceError(out)
	}
	if page.HasMore == nil {
		return "", errors.New(faceUpdateMessage)
	}
	if len(out) > aiFaceResult {
		return "", errors.New("本页超过长度上限，尚未交付。使用相同 offset、更小的 limit 或 names_only=true 重读，不可据此判断形态键缺失")
	}
	return out, nil
}

// faceShot：vrc_face capture 的结果里取出截图，结果换成一句话（截图另外发）
func faceShot(name string, args map[string]any, result string) (string, string) {
	if (name != "vrc_face" && name != "vrc_avatar") || args["action"] != "capture" {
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

// faceShotText：截图（对比图）发给 AI 时附的话
const faceShotText = "这是刚拍的模型脸部截图。有参考图时拼成了一张对比图：左边是参考图（给过 ref_box 时只取脸那块），右边是模型现在的脸（程序按网格裁到眉毛上方到下巴、左右到脸边），" +
	"两边缩到一样高，青色横线是同样高度的刻度（每 10% 一条，中间那条深一点），右边红线是模型眼睛的高度。" +
	"按刻度比较眼睛、眉毛、鼻子、嘴、下巴各在多高、占多大，找出最不像的两三处再调。"

// aiShot：要作为下一条用户消息发给 AI 的一张图和附的话
type aiShot struct{ image, text string }

func bodyAngleName(angle string) string {
	switch angle {
	case "back":
		return "背面"
	case "side":
		return "侧面"
	case "three_quarter":
		return "斜侧面"
	}
	return "正面"
}

// bodyShotText：全身照发给 AI 时附的话
const bodyShotText = "这是刚拍的模型全身照（角度见上一步的 capture）。看衣服有没有穿上、有没有穿模（身体从衣服里穿出来、裙子插进腿里）、有没有漏掉或多出来的部件、颜色对不对；编辑模式下 MA 还没合并骨骼，衣服姿势可能和身体略有错位，这是正常的。"

// faceCaptureInfo：capture 结果里眼睛在截图里的高度（从上往下 0～1，没有时 0）和脸的范围 [x, y, w, h]（没有时 nil）
func faceCaptureInfo(result string) (float64, []float64) {
	var out struct {
		EyeY    float64   `json:"eyeY"`
		FaceBox []float64 `json:"faceBox"`
	}
	if !faceData(result, &out) {
		return 0, nil
	}
	if len(out.FaceBox) != 4 {
		out.FaceBox = nil
	}
	return out.EyeY, out.FaceBox
}

// faceBoxArg：capture 的 ref_box：[x, y, w, h]，参考图里脸的位置（0～1）
func faceBoxArg(v any) []float64 {
	list, ok := v.([]any)
	if !ok || len(list) != 4 {
		return nil
	}
	box := make([]float64, 4)
	for i, x := range list {
		f, ok := x.(float64)
		if !ok || f < 0 || f > 1 {
			return nil
		}
		box[i] = f
	}
	if box[2] < 0.05 || box[3] < 0.05 || box[0]+box[2] > 1.001 || box[1]+box[3] > 1.001 {
		return nil
	}
	return box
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
