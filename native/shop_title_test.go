package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testTitleStyle() shopTitleStyle {
	return shopTitleStyle{Preset: "gold", Color: "#FFE4A0", Color2: "#F7C862", Background: "#352919", Border: "#B78B40", OutlineColor: "#20180f", Frame: "solid", Icon: "crown", Gradient: true, Bold: true, Glow: true}
}

func TestShopTitleStyleUpdatesOwnedTitlesWithoutChangingOrders(t *testing.T) {
	lib := giftFixture(t)
	p := shopTestProduct(t, lib, "title", "", 7, -1)
	if err := shopTestAction(lib, "Ann", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: shopID()}); err != nil {
		t.Fatal(err)
	}
	before := lib.contribs.data.Shop.Orders[0]
	p.TitleStyle = testTitleStyle()
	if err := shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: p}); err != nil {
		t.Fatal(err)
	}
	lib.contribs = loadContrib(lib.contribs.path)
	after := lib.contribs.data.Shop.Orders[0]
	if before != after || lib.contribs.balance("Ann") != 40 {
		t.Fatal("样式编辑不应改订单、有效期或余额")
	}
	style := lib.contribs.shopEquippedTitleLocked("Ann", time.Now().Unix()).Style
	if style.Preset != "gold" || style.Color != "#ffe4a0" {
		t.Fatalf("已拥有称号未同步样式：%+v", style)
	}
	for _, endpoint := range []string{"/api/shop", "/api/contrib"} {
		w := httptest.NewRecorder()
		r := shopTestRequest(lib, "Ann", "GET", endpoint, nil)
		if endpoint == "/api/shop" {
			lib.handleShop(w, r)
		} else {
			lib.handleContrib(w, r)
		}
		var out struct {
			TitleStyle shopTitleStyle
			Board      []struct {
				User       string
				TitleStyle shopTitleStyle
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := out.TitleStyle
		if endpoint == "/api/contrib" {
			for _, row := range out.Board {
				if row.User == "Ann" {
					got = row.TitleStyle
				}
			}
		}
		if got != style {
			t.Fatalf("展示接口样式不一致：%s %+v", endpoint, got)
		}
	}
	if got := lib.contribs.shopEquippedTitleLocked("Ann", before.Expires); got.Title != "" || got.Style != (shopTitleStyle{}) {
		t.Fatal("到期后不应返回佩戴样式")
	}
}

func TestShopTitleStyleValidation(t *testing.T) {
	lib := giftFixture(t)
	p := shopTestProduct(t, lib, "title", "", 0, -1)
	for _, change := range []func(*shopTitleStyle){
		func(s *shopTitleStyle) { s.Color = "red; background:url(https://example.com)" },
		func(s *shopTitleStyle) { s.Color2 = "#fff" },
		func(s *shopTitleStyle) { s.Frame = "<img onerror=alert(1)>" },
		func(s *shopTitleStyle) { s.Preset = "unknown" },
		func(s *shopTitleStyle) { s.Icon = "https://example.com/icon.svg" },
		func(s *shopTitleStyle) { s.Icon = "custom"; s.IconImage = "../../accounts" },
		func(s *shopTitleStyle) { s.Icon = "custom"; s.IconImage = shopID() + shopID() },
	} {
		bad := p
		bad.TitleStyle = testTitleStyle()
		change(&bad.TitleStyle)
		if err := shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: bad}); err == nil {
			t.Fatalf("应拒绝无效样式 %+v", bad.TitleStyle)
		}
	}
	if lib.contribs.data.Shop.Products[0].Revision != p.Revision {
		t.Fatal("错误样式不能改写商品")
	}
	if _, err := normalizeShopTitleStyle(shopTitleStyle{}, t.TempDir()); err != nil {
		t.Fatal("旧商品无样式配置需兼容")
	}
	custom := shopTestProduct(t, lib, "custom", "auto", 0, -1)
	custom.TitleStyle = testTitleStyle()
	if err := shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: custom}); err != nil {
		t.Fatal(err)
	}
	if lib.contribs.data.Shop.Products[1].TitleStyle != (shopTitleStyle{}) {
		t.Fatal("普通商品不应附带称号样式")
	}
}

func TestShopTitleIconPreservesTransparencyAndSize(t *testing.T) {
	lib := giftFixture(t)
	src := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := 128; y < 384; y++ {
		for x := 128; x < 384; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 100, G: 180, B: 210, A: 220})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, src)
	w := httptest.NewRecorder()
	lib.handleShopImage(w, shopTestRequest(lib, "Boss", "POST", "/api/shop/image?kind=icon", buf.Bytes()))
	var result struct {
		Image         string
		Width, Height int
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if result.Width != 128 || result.Height != 128 {
		t.Fatal("图标必须缩小至 128 方图")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(lib.contribs.path), "shop-images", result.Image+".png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, alpha := img.At(0, 0).RGBA()
	if alpha != 0 {
		t.Fatal("透明背景未保留")
	}
	p := shopTestProduct(t, lib, "title", "", 0, -1)
	p.TitleStyle = testTitleStyle()
	p.TitleStyle.Icon = "custom"
	p.TitleStyle.IconImage = result.Image
	if err = shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: p}); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	lib.handleShopImage(w, shopTestRequest(lib, "Visitor", "GET", "/api/shop/image?kind=icon&id="+result.Image, nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatal("图标读取错误")
	}
}
