package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func shopTestRequest(lib *library, user, method, url string, body []byte) *http.Request {
	r := httptest.NewRequest(method, url, bytes.NewReader(body))
	return r.WithContext(context.WithValue(r.Context(), ctxKey{}, lib.accounts.userByName(user)))
}
func shopTestProduct(t *testing.T, lib *library, kind, delivery string, days, stock int) shopProduct {
	t.Helper()
	p := shopProduct{Name: "测试商品", Kind: kind, Price: 10, Stock: stock, Active: true, Title: "星光收藏家", Days: days, Delivery: delivery, Content: "https://example.org/private SECRET"}
	if err := lib.shopAction(shopTestRequest(lib, "Boss", "POST", "/api/shop", nil), shopRequest{Action: "save", Product: p}); err != nil {
		t.Fatal(err)
	}
	return lib.contribs.data.Shop.Products[len(lib.contribs.data.Shop.Products)-1]
}
func shopTestAction(lib *library, user string, b shopRequest) error {
	return lib.shopAction(shopTestRequest(lib, user, "POST", "/api/shop", nil), b)
}

func TestShopTitleAtomicReplayExpiryAndRenewal(t *testing.T) {
	lib := giftFixture(t)
	p := shopTestProduct(t, lib, "title", "", 7, -1)
	b := shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: strings.Repeat("a", 32)}
	if err := shopTestAction(lib, "Ann", b); err != nil {
		t.Fatal(err)
	}
	s := lib.contribs
	if s.balance("Ann") != 40 || s.data.Shop.Orders[0].Expires < time.Now().Add(7*24*time.Hour-time.Second).Unix() {
		t.Fatal("积分或有效期错误")
	}
	first := s.data.Shop.Orders[0].Expires
	lib.contribs = loadContrib(s.path)
	s = lib.contribs
	if err := shopTestAction(lib, "Ann", b); err != nil || s.balance("Ann") != 40 || len(s.data.Shop.Orders) != 1 {
		t.Fatalf("重启重试重复扣分：%v", err)
	}
	bad := b
	bad.Revision++
	if shopTestAction(lib, "Ann", bad) == nil {
		t.Fatal("请求不能变更商品版本")
	}
	b.RequestID = strings.Repeat("b", 32)
	if err := shopTestAction(lib, "Ann", b); err != nil {
		t.Fatal(err)
	}
	if s.data.Shop.Orders[1].Expires != first+7*86400 {
		t.Fatal("未从当前有效期续期")
	}
	s.mu.Lock()
	if s.statsLocked()["ann"].Earned != 50 || s.dailyLocked("Ann", 30, false)[29].Points != 50 {
		t.Fatal("商店消费影响贡献得分")
	}
	if s.shopTitleLocked("Ann", s.data.Shop.Orders[1].Expires) != "" || s.shopTitleLocked("Ann", time.Now().Unix()) != p.Title {
		t.Fatal("称号到期展示错误")
	}
	s.data.Shop.Orders[1].Expires = time.Now().Unix() - 1
	s.mu.Unlock()
	if shopTestAction(lib, "Ann", shopRequest{Action: "equip", ID: p.ID}) == nil {
		t.Fatal("不能佩戴到期称号")
	}
	p2 := shopTestProduct(t, lib, "title", "", 0, -1)
	b.ID, b.Revision, b.RequestID = p2.ID, p2.Revision, strings.Repeat("c", 32)
	if err := shopTestAction(lib, "Ann", b); err != nil {
		t.Fatal(err)
	}
	b.RequestID = strings.Repeat("d", 32)
	if shopTestAction(lib, "Ann", b) == nil {
		t.Fatal("不能重复购买永久称号")
	}
	if err := shopTestAction(lib, "Ann", shopRequest{Action: "equip"}); err != nil {
		t.Fatal(err)
	}
	if s.shopTitleLocked("Ann", time.Now().Unix()) != "" {
		t.Fatal("取消佩戴未生效")
	}
}

func TestShopStockConcurrencyAndPersistenceFailure(t *testing.T) {
	lib := giftFixture(t)
	p := shopTestProduct(t, lib, "custom", "auto", 0, 1)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if shopTestAction(lib, "Ann", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: shopID()}) == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if success != 1 || lib.contribs.balance("Ann") != 40 || lib.contribs.data.Shop.Products[0].Stock != 0 {
		t.Fatal("超卖或重复扣款")
	}
	if shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: p}) == nil {
		t.Fatal("旧编辑不能覆盖扣减后的库存")
	}
	p = shopTestProduct(t, lib, "custom", "auto", 0, -1)
	s := lib.contribs
	path := s.path
	s.path = t.TempDir() // 原子替换到目录必定失败
	before := len(s.data.Shop.Orders)
	if shopTestAction(lib, "Ann", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: shopID()}) == nil {
		t.Fatal("应报告保存失败")
	}
	if s.balance("Ann") != 40 || len(s.data.Shop.Orders) != before {
		t.Fatal("保存失败不应扣款或创建订单")
	}
	s.path = path
	loaded := loadContrib(path)
	if loaded.balance("Ann") != 40 || len(loaded.data.Shop.Orders) != before {
		t.Fatal("磁盘状态不一致")
	}
}

func TestShopDeliveryPrivacyAndRefund(t *testing.T) {
	lib := giftFixture(t)
	p := shopTestProduct(t, lib, "custom", "auto", 0, -1)
	if err := shopTestAction(lib, "Ann", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: shopID()}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Ann", "Bob", "Visitor"} {
		w := httptest.NewRecorder()
		lib.handleShop(w, shopTestRequest(lib, name, "GET", "/api/shop", nil))
		if strings.Contains(w.Body.String(), "SECRET") {
			t.Fatalf("商品列表泄露交付内容给 %s", name)
		}
	}
	for _, name := range []string{"Ann", "Bob", "Boss", "Visitor"} {
		w := httptest.NewRecorder()
		lib.handleShopOrders(w, shopTestRequest(lib, name, "GET", "/api/shop/orders?all=1", nil))
		want := name == "Ann" || name == "Boss"
		if strings.Contains(w.Body.String(), "SECRET") != want {
			t.Fatalf("兑换内容权限错误：%s %s", name, w.Body.String())
		}
	}
	// 上架后改内容，不影响买家的原始领取内容。
	p.Content = "NEW"
	if err := shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: p}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lib.contribs.data.Shop.Orders[0].Product.Content, "SECRET") {
		t.Fatal("商品修改不应改写历史兑换")
	}
	p = shopTestProduct(t, lib, "custom", "manual", 0, 2)
	id := shopID()
	if err := shopTestAction(lib, "Ann", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: id}); err != nil {
		t.Fatal(err)
	}
	b := shopRequest{Action: "refund", ID: id, User: "Ann", Note: "暂时无法提供"}
	if err := shopTestAction(lib, "Bob", b); err == nil {
		t.Fatal("成员不能退款")
	}
	if err := shopTestAction(lib, "Boss", b); err != nil {
		t.Fatal(err)
	}
	if err := shopTestAction(lib, "Boss", b); err != nil || lib.contribs.balance("Ann") != 40 {
		t.Fatal("退款重复到账")
	}
	if lib.contribs.data.Shop.Products[1].Stock != 2 {
		t.Fatal("退款未恢复库存")
	}
	b.Action = "fulfill"
	if shopTestAction(lib, "Boss", b) == nil {
		t.Fatal("退款后不能发放")
	}
	p = lib.contribs.data.Shop.Products[1]
	id = shopID()
	if err := shopTestAction(lib, "Ann", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: id}); err != nil {
		t.Fatal(err)
	}
	b = shopRequest{Action: "fulfill", ID: id, User: "Ann", Note: "已发到约定地址"}
	if err := shopTestAction(lib, "Boss", b); err != nil {
		t.Fatal(err)
	}
	if o := lib.contribs.data.Shop.Orders[2]; o.Status != "delivered" || o.Note != b.Note {
		t.Fatal("发放未保存")
	}
	if err := shopTestAction(lib, "Boss", b); err != nil {
		t.Fatal(err)
	}
	if lib.contribs.balance("Ann") != 30 {
		t.Fatal("发放不应再次扣分")
	}
}

func TestShopPermissionsAndImages(t *testing.T) {
	lib := giftFixture(t)
	p := shopTestProduct(t, lib, "title", "", 0, -1)
	for _, name := range []string{"Visitor", "Paused", "Manual"} {
		if err := shopTestAction(lib, name, shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: shopID()}); err == nil {
			t.Fatalf("%s 不应兑换", name)
		}
	}
	if shopTestAction(lib, "Bob", shopRequest{Action: "buy", ID: p.ID, Revision: p.Revision, RequestID: shopID()}) == nil {
		t.Fatal("余额不足应拒绝")
	}
	if shopTestAction(lib, "Bob", shopRequest{Action: "equip", ID: p.ID}) == nil {
		t.Fatal("不能佩戴未购买称号")
	}
	if !guestAllowed("GET", "/api/shop") || guestAllowed("POST", "/api/shop") || requiredRole("POST", "/api/shop") != roleMember {
		t.Fatal("商店路由权限错误")
	}
	src := image.NewRGBA(image.Rect(0, 0, 1280, 800))
	for y := 0; y < 800; y++ {
		for x := 0; x < 1280; x++ {
			src.Set(x, y, color.RGBA{255, uint8(x % 255), 10, 255})
		}
	}
	var pngData bytes.Buffer
	_ = png.Encode(&pngData, src)
	w := httptest.NewRecorder()
	lib.handleShopImage(w, shopTestRequest(lib, "Bob", "POST", "/api/shop/image", pngData.Bytes()))
	if w.Code != 403 {
		t.Fatal("成员不能传商品图")
	}
	w = httptest.NewRecorder()
	lib.handleShopImage(w, shopTestRequest(lib, "Boss", "POST", "/api/shop/image", pngData.Bytes()))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var result struct {
		Image         string
		Width, Height int
	}
	_ = json.Unmarshal(w.Body.Bytes(), &result)
	if result.Width != 640 || result.Height != 640 {
		t.Fatal("输出应缩小为 640 方图")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(lib.contribs.path), "shop-images", result.Image+".jpg"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 640 || cfg.Height != 640 {
		t.Fatal("保存的文件不是缩小的 JPG")
	}
	p.Image = result.Image
	if err := shopTestAction(lib, "Boss", shopRequest{Action: "save", Product: p}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{[]byte("<svg onload=alert(1)></svg>"), bytes.Repeat([]byte("x"), 2<<20+1)} {
		w = httptest.NewRecorder()
		lib.handleShopImage(w, shopTestRequest(lib, "Boss", "POST", "/api/shop/image", bad))
		if w.Code != 400 {
			t.Fatal("应拒绝无效或过大图片")
		}
	}
	w = httptest.NewRecorder()
	lib.handleShopImage(w, shopTestRequest(lib, "Ann", "GET", "/api/shop/image?id=../../contrib", nil))
	if w.Code != 404 {
		t.Fatal("路径必须限于图片 ID")
	}
}
