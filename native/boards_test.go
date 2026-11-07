package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func boardRequest(t *testing.T, lib *library, user, method, endpoint string, meta string, photo []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	contentType := ""
	if method == "POST" {
		form := multipart.NewWriter(&body)
		form.WriteField("meta", meta)
		if photo != nil {
			part, _ := form.CreateFormFile("photo", "p.png")
			part.Write(photo)
			part, _ = form.CreateFormFile("thumb", "t.png")
			part.Write(photo)
		}
		form.Close()
		contentType = form.FormDataContentType()
	}
	r := httptest.NewRequest(method, endpoint, &body)
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	r.Header.Set(csrfHeader, "1")
	r.Header.Set("User-Agent", "Mozilla/5.0 Chrome/140.0 Safari/537.36")
	token, _, err := lib.accounts.login(user, user+"-password", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	w := httptest.NewRecorder()
	lib.routes().ServeHTTP(w, r)
	return w
}

func TestBoards(t *testing.T) {
	lib := extensionFixture(t) // 管理员 boss、成员 member、访客 guest
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 6)))
	photo := img.Bytes()

	if w := boardRequest(t, lib, roleGuest, "POST", "/api/boards", `{"name":"x"}`, photo); w.Code != 403 {
		t.Fatalf("访客不能保存：%d", w.Code)
	}
	// 访客能用搭配图贴 BOOTH 链接（链接不对给 400，不是被权限挡住的 403）
	if w := extensionCall(t, lib, roleGuest, "/api/board-booth?ref=abc"); w.Code != 400 {
		t.Fatalf("访客查 BOOTH 商品：%d", w.Code)
	}
	if w := boardRequest(t, lib, roleMember, "POST", "/api/boards", `{"name":"无照片"}`, nil); w.Code != 400 {
		t.Fatalf("新建要带照片：%d %s", w.Code, w.Body)
	}
	if w := boardRequest(t, lib, roleMember, "POST", "/api/boards", `{"name":"假图"}`, []byte("not an image")); w.Code != 400 {
		t.Fatalf("不是图片要拒绝：%d", w.Code)
	}
	// 新建：坐标越界、颜色不对、外部图片地址都被清理
	meta := `{"name":"  第一套  ","size":0.2,"color":"red","style":"list","theme":"night","qr":true,"cards":[{"id":"a1","link":"javascript:alert(1)","caption":"Hair","label":"前髪","x":2,"y":-1,"px":0.5,"py":0.5,"image":"https://evil.example/x.png"},{"id":"booth:123456","image":"api/board-image?booth=123456","link":"https://booth.pm/ja/items/123456"}]}`
	w := boardRequest(t, lib, roleMember, "POST", "/api/boards", meta, photo)
	if w.Code != 200 {
		t.Fatalf("保存：%d %s", w.Code, w.Body)
	}
	var saved struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &saved)

	w = boardRequest(t, lib, roleMember, "GET", "/api/boards?id="+saved.ID, "", nil)
	var b savedBoard
	json.Unmarshal(w.Body.Bytes(), &b)
	if b.Style != "list" || b.Theme != "night" || b.QRMode != "each" || b.QRBg != "white" || b.QRContent != "list" || b.Cards[0].Link != "" || b.Cards[1].Link == "" || b.Name != "第一套" || b.Color != "#ee8fab" || b.Cards[0].X != 1 || b.Cards[0].Y != 0 || b.Cards[0].Image != "" || b.Cards[1].Image == "" {
		t.Fatalf("清理不对：%+v", b)
	}
	if w := boardRequest(t, lib, roleMember, "GET", "/api/boards?id="+saved.ID+"&f=photo", "", nil); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), photo) {
		t.Fatalf("照片：%d", w.Code)
	}
	// 覆盖保存不带照片：照片保留
	if w := boardRequest(t, lib, roleMember, "POST", "/api/boards", `{"id":"`+saved.ID+`","name":"改名"}`, nil); w.Code != 200 {
		t.Fatalf("覆盖保存：%d %s", w.Code, w.Body)
	}
	w = boardRequest(t, lib, roleMember, "GET", "/api/boards", "", nil)
	if !strings.Contains(w.Body.String(), `"name":"改名"`) {
		t.Fatalf("列表：%s", w.Body)
	}
	// 别的账号看不到
	if w := boardRequest(t, lib, "boss", "GET", "/api/boards", "", nil); strings.Contains(w.Body.String(), saved.ID) {
		t.Fatalf("管理员不应看到成员的搭配：%s", w.Body)
	}
	if w := boardRequest(t, lib, "boss", "GET", "/api/boards?id="+saved.ID, "", nil); w.Code != 404 {
		t.Fatalf("别人的搭配：%d", w.Code)
	}
	if w := boardRequest(t, lib, roleMember, "GET", "/api/boards?id=../../x", "", nil); w.Code != 400 {
		t.Fatalf("编号格式：%d", w.Code)
	}
	if w := boardRequest(t, lib, roleMember, "DELETE", "/api/boards?id="+saved.ID, "", nil); w.Code != 200 {
		t.Fatalf("删除：%d", w.Code)
	}
	if w := boardRequest(t, lib, roleMember, "POST", "/api/boards", `{"id":"`+saved.ID+`","name":"x"}`, nil); w.Code != 404 {
		t.Fatalf("删掉后覆盖保存应提示：%d", w.Code)
	}
}

// 极简署名：风格名认得；同一件素材的其他线头保存下来，坐标夹到 0～1，最多 8 个
func TestBoardCreditPins(t *testing.T) {
	lib := extensionFixture(t)
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 6)))
	more := `[{"px":0.2,"py":0.3},{"px":2,"py":-1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1},{"px":0.1,"py":0.1}]`
	w := boardRequest(t, lib, roleMember, "POST", "/api/boards", `{"name":"署名","theme":"credit","textSize":1.3,"cards":[{"id":"a1","caption":"Sugar","label":"Body:","shop":"Pirouette","x":0.2,"y":0.5,"px":0.5,"py":0.5,"more":`+more+`}]}`, img.Bytes())
	if w.Code != 200 {
		t.Fatalf("保存：%d %s", w.Code, w.Body)
	}
	var saved struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &saved)
	var b savedBoard
	json.Unmarshal(boardRequest(t, lib, roleMember, "GET", "/api/boards?id="+saved.ID, "", nil).Body.Bytes(), &b)
	if b.Theme != "credit" || b.TextSize != 1.3 || len(b.Cards) != 1 || len(b.Cards[0].More) != 8 || b.Cards[0].More[0].PX != 0.2 || b.Cards[0].More[1].PX != 1 || b.Cards[0].More[1].PY != 0 {
		t.Fatalf("极简署名和多个线头：%+v", b)
	}
}

// 文字大小：超出范围、旧的没有这一项时按 1
func TestBoardTextSize(t *testing.T) {
	for in, want := range map[float64]float64{0: 1, 0.5: 1, 2: 1, 0.6: 0.6, 1.6: 1.6} {
		b := savedBoard{TextSize: in}
		cleanBoard(&b)
		if b.TextSize != want {
			t.Fatalf("%v → %v，应该是 %v", in, b.TextSize, want)
		}
	}
}

// 署名水印：不认识的位置、字体、颜色回到默认，大小超范围按 1，文字最多 60 个字；旧的白字 / 黑字换成色值；拖到的位置夹在 0～1
func TestBoardSign(t *testing.T) {
	b := savedBoard{Sign: &boardSign{Text: "  📷 " + strings.Repeat("字", 80), Pos: "top", Font: "comic", Deco: "glitter", Size: 9, Color: "red"}}
	cleanBoard(&b)
	s := b.Sign
	if len([]rune(s.Text)) != 60 || s.Pos != "bc" || s.Font != "kai" || s.Deco != "plain" || s.Size != 1 || s.Color != "#ffffff" || s.X != nil {
		t.Fatalf("署名没清理好：%+v", s)
	}
	b = savedBoard{Sign: &boardSign{Text: "x", Color: "black"}}
	cleanBoard(&b)
	if b.Sign.Color != "#16181d" {
		t.Fatalf("旧的黑字：%s", b.Sign.Color)
	}
	x, y := 1.7, 0.25
	b = savedBoard{Sign: &boardSign{Text: "Photo by 小明", Pos: "br", Font: "fang", Deco: "seal", Size: 1.5, Color: "#C4262E", X: &x, Y: &y}}
	cleanBoard(&b)
	s = b.Sign
	if s.Text != "Photo by 小明" || s.Pos != "br" || s.Font != "fang" || s.Deco != "seal" || s.Size != 1.5 || s.Color != "#c4262e" || *s.X != 1 || *s.Y != 0.25 {
		t.Fatalf("合法的要留下（位置夹到 0～1）：%+v", s)
	}
	b = savedBoard{Sign: &boardSign{Text: "x", X: &x}}
	cleanBoard(&b)
	if b.Sign.X != nil || b.Sign.Y != nil {
		t.Fatal("只给了 x 没给 y：当没拖过")
	}
}
