package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// 只接收结构化外观选项，不接受 CSS、HTML 或外部图标地址。
type shopTitleStyle struct {
	Preset       string `json:"preset,omitempty"`
	Color        string `json:"color,omitempty"`
	Color2       string `json:"color2,omitempty"`
	Background   string `json:"background,omitempty"`
	Border       string `json:"border,omitempty"`
	OutlineColor string `json:"outlineColor,omitempty"`
	Frame        string `json:"frame,omitempty"` // soft / outline / plain / solid
	Icon         string `json:"icon,omitempty"`
	IconImage    string `json:"iconImage,omitempty"`
	Gradient     bool   `json:"gradient,omitempty"`
	Bold         bool   `json:"bold,omitempty"`
	Outline      bool   `json:"outline,omitempty"`
	Glow         bool   `json:"glow,omitempty"`
}

var shopHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func normalizeShopTitleStyle(style shopTitleStyle, dir string) (shopTitleStyle, error) {
	// 旧商品保留原有主题色外观，编辑器选择样式后才写入完整配置。
	if style == (shopTitleStyle{}) {
		return style, nil
	}
	valid := func(value string, options ...string) bool {
		for _, option := range options {
			if value == option {
				return true
			}
		}
		return false
	}
	if !valid(style.Preset, "classic", "ice", "rose", "amethyst", "gold", "custom") ||
		!valid(style.Frame, "soft", "outline", "plain", "solid") ||
		!valid(style.Icon, "", "star", "crown", "gem", "spark", "heart", "custom") {
		return style, errors.New("称号样式选项无效，请重新选择预设")
	}
	for _, color := range []*string{&style.Color, &style.Color2, &style.Background, &style.Border, &style.OutlineColor} {
		if !shopHexColor.MatchString(*color) {
			return style, errors.New("称号颜色需要使用六位十六进制颜色")
		}
		*color = strings.ToLower(*color)
	}
	if style.Icon == "custom" {
		if !validShopID(style.IconImage, 32) {
			return style, errors.New("请上传称号图标")
		}
		if _, err := os.Stat(filepath.Join(dir, "shop-images", style.IconImage+".png")); err != nil {
			return style, errors.New("称号图标不存在，请重新上传")
		}
	} else {
		style.IconImage = ""
	}
	return style, nil
}

func (s *contribStore) shopEquippedTitleLocked(user string, now int64) shopTitle {
	for _, title := range s.shopTitlesLocked(user, now) {
		if title.Equipped {
			return title
		}
	}
	return shopTitle{}
}
