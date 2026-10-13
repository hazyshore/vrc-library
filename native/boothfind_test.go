package main

import (
	"image"
	"image/color"
	"math/bits"
	"testing"
)

func TestParseBoothSearch(t *testing.T) {
	page := `<ul><li class="item-card l-card " data-product-brand="radiant-iseo" data-product-id="6320235" data-product-name="x..." data-product-price="1600">
<div class="item-card__thumbnail-images"><a data-original="https://booth.pximg.net/c/300x300_a2_g5/a/i/6320235/1_base_resized.jpg"></a>
<a data-original="https://booth.pximg.net/c/300x300_a2_g5/a/i/6320235/2_base_resized.jpg"></a></div>
<a class="item-card__title-anchor--multiline nav" href="https://booth.pm/ja/items/6320235">【✧₊⁺Angelic Melody✧₊⁺】エンジェリック &amp; メロディ</a>
<div class="item-card__shop-name">Radiant-iseo</div></li>
<li class="item-card l-card " data-product-id="5830329" data-product-price="2000"><a class="item-card__title-anchor--multiline">Angelic_Lapin</a></li></ul>`
	got := parseBoothSearch(page)
	if len(got) != 2 {
		t.Fatalf("got %d cards", len(got))
	}
	c := got[0]
	if c.ID != "6320235" || c.Shop != "Radiant-iseo" || c.Price != "¥ 1,600" || len(c.images) != 2 || c.Name != "【✧₊⁺Angelic Melody✧₊⁺】エンジェリック & メロディ" {
		t.Fatalf("bad card: %+v", c)
	}
}

func TestParseBoothRef(t *testing.T) {
	for in, want := range map[string]string{
		"6320235":                                    "6320235",
		" https://booth.pm/ja/items/6320235 ":        "6320235",
		"https://radiant-iseo.booth.pm/items/123456": "123456",
		"Angelic": "",
	} {
		if got := parseBoothRef(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestTitleScore(t *testing.T) {
	local := cleanTitle("【✧₊⁺Angelic Melody✧₊⁺】")
	if s := titleScore(local, "【✧₊⁺Angelic Melody✧₊⁺】エンジェリック メロディ８アバター対応"); s != 1 {
		t.Errorf("same title score %v", s)
	}
	if s := titleScore(local, "Angelic_Lapin(101アバター対応)"); s >= 0.7 {
		t.Errorf("different title scored %v", s)
	}
}

func gradient(w, h int, flip bool) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			fx, fy := x*256/w, y*256/h
			v := uint8((fx*3 + fy*5) / 8)
			if (fx/64+fy/64)%2 == 0 {
				v = 255 - v
			}
			if flip {
				v = 255 - v
			}
			img.Set(x, y, color.RGBA{v, v / 2, 255 - v, 255})
		}
	}
	return img
}

func TestDHashSameImageDifferentSize(t *testing.T) {
	big, small, other := gradient(1200, 1200, false), gradient(300, 300, false), gradient(300, 300, true)
	if d := bits.OnesCount64(dHash(big) ^ dHash(small)); d > coverMatchMax {
		t.Errorf("same image distance %d", d)
	}
	if d := bits.OnesCount64(dHash(big) ^ dHash(other)); d <= coverMatchMax {
		t.Errorf("different image distance %d", d)
	}
}
