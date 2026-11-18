package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 商品、订单、称号与扣款保存在同一贡献文件中，只有原子写入成功才替换内存状态。
type shopProduct struct {
	TitleStyle  shopTitleStyle `json:"titleStyle,omitempty"`
	ID          string         `json:"id"`
	Revision    int            `json:"revision"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Image       string         `json:"image"`
	Kind        string         `json:"kind"` // title / custom
	Price       int            `json:"price"`
	Stock       int            `json:"stock"` // -1 不限，其他值为剩余库存
	Active      bool           `json:"active"`
	Title       string         `json:"title"`
	Days        int            `json:"days"`              // 0 永久；有效期从购买 / 当前到期时间开始
	Delivery    string         `json:"delivery"`          // auto / manual
	Content     string         `json:"content,omitempty"` // 仅管理员和购买者可见
}

type shopOrder struct {
	ID        string      `json:"id"`
	User      string      `json:"user"`
	Product   shopProduct `json:"product"` // 购买当时的完整快照，不受后续修改影响
	Time      int64       `json:"time"`
	Expires   int64       `json:"expires"`
	Status    string      `json:"status"` // pending / delivered / refunded
	Note      string      `json:"note"`
	HandledAt int64       `json:"handledAt,omitempty"`
}

type shopData struct {
	Products []shopProduct     `json:"products"`
	Orders   []shopOrder       `json:"orders"`
	Equipped map[string]string `json:"equipped"` // 用户 → 商品 ID
}

type shopTitle struct {
	Style    shopTitleStyle `json:"titleStyle,omitempty"`
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Expires  int64          `json:"expires"`
	Equipped bool           `json:"equipped"`
}

func shopID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func validShopID(id string, size int) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == size && id == strings.ToLower(id)
}

func (s *contribStore) shopTitlesLocked(user string, now int64) []shopTitle {
	titles := []shopTitle{}
	seen := map[string]int{}
	styles := map[string]shopTitleStyle{}
	for _, p := range s.data.Shop.Products {
		styles[p.ID] = p.TitleStyle
	}
	for _, o := range s.data.Shop.Orders {
		if !strings.EqualFold(o.User, user) || o.Product.Kind != "title" || o.Status != "delivered" {
			continue
		}
		t := shopTitle{ID: o.Product.ID, Title: o.Product.Title, Expires: o.Expires, Style: o.Product.TitleStyle}
		if style, ok := styles[t.ID]; ok {
			t.Style = style
		}
		if i, ok := seen[t.ID]; ok {
			titles[i] = t
		} else {
			seen[t.ID] = len(titles)
			titles = append(titles, t)
		}
	}
	for i := range titles {
		t := &titles[i]
		t.Equipped = (t.Expires == 0 || t.Expires > now) && s.data.Shop.Equipped[strings.ToLower(user)] == t.ID
	}
	return titles
}

func (s *contribStore) shopTitleLocked(user string, now int64) string {
	for _, t := range s.shopTitlesLocked(user, now) {
		if t.Equipped {
			return t.Title
		}
	}
	return ""
}

func (s *contribStore) saveShopLocked(next shopData, entry *contribEntry) error {
	data := s.data
	data.Shop = next
	if entry != nil {
		data.Entries = append(append([]contribEntry(nil), data.Entries...), *entry)
	}
	if err := writeJSONAtomic(s.path, data); err != nil {
		return fmt.Errorf("商店保存失败，请重试：%w", err)
	}
	s.data = data
	return nil
}

func (lib *library) shopAction(r *http.Request, b shopRequest) error {
	s := lib.contribs
	u := currentUser(r)
	if s == nil || u == nil || u.Role == roleGuest {
		return errors.New("请使用成员或管理员账号操作积分商店")
	}
	admin := u.Role == roleAdmin
	if b.Action != "buy" && b.Action != "equip" && !admin {
		return errors.New("只有管理员可以管理商品和发放记录")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if lib.accounts != nil {
		lib.accounts.mu.Lock()
		defer lib.accounts.mu.Unlock()
		a := lib.accounts.findLocked(u.Name)
		if a == nil || a.Disabled || a.Role != u.Role {
			return errors.New("账号状态已变化，请重新登录")
		}
	}
	// 所有字段均为值类型；单独复制切片和映射，失败时无需回滚已公布的状态。
	next := shopData{Products: append([]shopProduct{}, s.data.Shop.Products...), Orders: append([]shopOrder{}, s.data.Shop.Orders...), Equipped: map[string]string{}}
	for k, v := range s.data.Shop.Equipped {
		next.Equipped[k] = v
	}
	now := time.Now().Unix()
	var entry *contribEntry
	switch b.Action {
	case "save":
		p := b.Product
		p.Name, p.Description, p.Title, p.Content = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description), strings.TrimSpace(p.Title), strings.TrimSpace(p.Content)
		if p.Name == "" || utf8.RuneCountInString(p.Name) > 80 || utf8.RuneCountInString(p.Description) > 2000 {
			return errors.New("请填写商品名称（最多 80 字），说明最多 2000 字")
		}
		if p.Price < 1 || p.Price > 1000000 || p.Stock < -1 || p.Stock > 1000000 {
			return errors.New("价格需为 1～1000000 积分，库存需为 -1（不限）或 0～1000000")
		}
		if p.Kind != "title" && p.Kind != "custom" {
			return errors.New("请选择商品类型")
		}
		if p.Kind == "title" {
			if p.Title == "" || utf8.RuneCountInString(p.Title) > 24 || p.Days < 0 || p.Days > 3650 {
				return errors.New("称号需为 1～24 字，有效天数为 0（永久）或 1～3650")
			}
			p.Delivery, p.Content = "", ""
			style, err := normalizeShopTitleStyle(p.TitleStyle, filepath.Dir(s.path))
			if err != nil {
				return err
			}
			p.TitleStyle = style
		} else {
			p.Title, p.Days = "", 0
			p.TitleStyle = shopTitleStyle{}
			if p.Delivery != "auto" && p.Delivery != "manual" {
				return errors.New("请选择交付方式")
			}
			if utf8.RuneCountInString(p.Content) > 10000 || p.Delivery == "auto" && p.Content == "" {
				return errors.New("自动交付需填写文字或链接，最多 10000 字")
			}
			if p.Delivery == "manual" {
				p.Content = ""
			}
		}
		if p.Image != "" {
			if !validShopID(p.Image, 32) {
				return errors.New("商品图片无效，请重新上传")
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(s.path), "shop-images", p.Image+".jpg")); err != nil {
				return errors.New("商品图片不存在，请重新上传")
			}
		}
		if p.ID == "" {
			if len(next.Products) >= 1000 {
				return errors.New("商品数量已达 1000 件上限")
			}
			p.ID, p.Revision = shopID(), 1
			next.Products = append(next.Products, p)
		} else {
			found := false
			for i, old := range next.Products {
				if old.ID == p.ID {
					if old.Revision != p.Revision {
						return errors.New("商品已被更新，请刷新后重新编辑")
					}
					if old.Kind != p.Kind {
						return errors.New("已创建的商品不能更换类型，请新建商品")
					}
					p.Revision++
					next.Products[i] = p
					found = true
					break
				}
			}
			if !found {
				return errors.New("商品不存在")
			}
		}
	case "buy":
		if !validShopID(b.RequestID, 16) {
			return errors.New("兑换请求无效，请刷新重试")
		}
		for _, o := range next.Orders {
			if o.ID == b.RequestID && strings.EqualFold(o.User, u.Name) {
				if o.Product.ID != b.ID || o.Product.Revision != b.Revision {
					return errors.New("这次兑换请求已用于其他商品，请重新发起")
				}
				return nil
			}
		}
		idx := -1
		for i, p := range next.Products {
			if p.ID == b.ID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return errors.New("商品不存在")
		}
		p := next.Products[idx]
		if !p.Active || p.Stock == 0 {
			return errors.New("商品已下架或售罄")
		}
		if p.Revision != b.Revision {
			return errors.New("商品信息已变化，请刷新后核对价格再兑换")
		}
		balance := 0
		if st := s.statsLocked()[strings.ToLower(u.Name)]; st != nil {
			balance = st.Balance
		}
		if balance < p.Price {
			return fmt.Errorf("可用积分不足，当前有 %d 分", balance)
		}
		o := shopOrder{ID: b.RequestID, User: u.Name, Product: p, Time: now, Status: "delivered"}
		if p.Kind == "title" {
			start := now
			for _, t := range s.shopTitlesLocked(u.Name, now) {
				if t.ID == p.ID {
					if t.Expires == 0 {
						return errors.New("你已经永久拥有这个称号")
					}
					if t.Expires > start {
						start = t.Expires
					}
				}
			}
			if p.Days > 0 {
				o.Expires = start + int64(p.Days)*86400
			}
			next.Equipped[strings.ToLower(u.Name)] = p.ID
		} else if p.Delivery == "manual" {
			o.Status = "pending"
		}
		if p.Stock > 0 {
			next.Products[idx].Stock--
			next.Products[idx].Revision++
		}
		next.Orders = append(next.Orders, o)
		entry = &contribEntry{Time: now, User: u.Name, Kind: "shop_buy", Points: -p.Price, Text: "积分商店兑换「" + p.Name + "」"}
	case "equip":
		if b.ID != "" {
			valid := false
			for _, t := range s.shopTitlesLocked(u.Name, now) {
				if t.ID == b.ID && (t.Expires == 0 || t.Expires > now) {
					valid = true
				}
			}
			if !valid {
				return errors.New("这个称号尚未拥有或已到期")
			}
		}
		next.Equipped[strings.ToLower(u.Name)] = b.ID
	case "fulfill", "refund":
		idx := -1
		for i, o := range next.Orders {
			if o.ID == b.ID && strings.EqualFold(o.User, b.User) {
				idx = i
				break
			}
		}
		if idx < 0 {
			return errors.New("兑换记录不存在")
		}
		o := &next.Orders[idx]
		want := "delivered"
		if b.Action == "refund" {
			want = "refunded"
		}
		if o.Status == want {
			return nil
		}
		if o.Status != "pending" {
			return errors.New("这笔兑换已处理，请刷新记录")
		}
		b.Note = strings.TrimSpace(b.Note)
		if b.Note == "" || utf8.RuneCountInString(b.Note) > 2000 {
			return errors.New("请填写发放说明或退款原因（最多 2000 字）")
		}
		o.Status, o.Note, o.HandledAt = want, b.Note, now
		if b.Action == "refund" {
			balance := 0
			if st := s.statsLocked()[strings.ToLower(o.User)]; st != nil {
				balance = st.Balance
			}
			if balance > int(^uint(0)>>1)-o.Product.Price {
				return errors.New("对方积分已达上限")
			}
			entry = &contribEntry{Time: now, User: o.User, Kind: "shop_refund", Points: o.Product.Price, Text: "积分商店退款「" + o.Product.Name + "」：" + b.Note}
			for i, p := range next.Products {
				if p.ID == o.Product.ID && p.Stock >= 0 {
					next.Products[i].Stock++
					next.Products[i].Revision++
				}
			}
		}
	default:
		return errors.New("未知商店操作")
	}
	return s.saveShopLocked(next, entry)
}

type shopRequest struct {
	Action    string      `json:"action"`
	ID        string      `json:"id"`
	Revision  int         `json:"revision"`
	RequestID string      `json:"requestId"`
	User      string      `json:"user"`
	Note      string      `json:"note"`
	Product   shopProduct `json:"product"`
}

func (lib *library) handleShop(w http.ResponseWriter, r *http.Request) {
	if lib.contribs == nil {
		writeJSON(w, 503, map[string]string{"error": "积分系统尚未就绪"})
		return
	}
	if r.Method == http.MethodPost {
		u := currentUser(r)
		if u == nil || u.Role == roleGuest {
			writeJSON(w, 403, map[string]string{"error": "访客可以浏览商店，兑换需要成员账号"})
			return
		}
		var b shopRequest
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<17)).Decode(&b) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求格式错误"})
			return
		}
		if b.Action != "buy" && b.Action != "equip" && !isAdmin(r) {
			writeJSON(w, 403, map[string]string{"error": "只有管理员可以管理商店"})
			return
		}
		if err := lib.shopAction(r, b); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if b.Action == "refund" {
			lib.restoreIfFunded(b.User)
		}
	} else if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s := lib.contribs
	s.mu.Lock()
	products := []shopProduct{}
	for _, p := range s.data.Shop.Products {
		if isAdmin(r) || p.Active {
			if !isAdmin(r) {
				p.Content = ""
			}
			products = append(products, p)
		}
	}
	user := currentUserName(r)
	balance := 0
	if st := s.statsLocked()[strings.ToLower(user)]; st != nil {
		balance = st.Balance
	}
	equipped := s.shopEquippedTitleLocked(user, time.Now().Unix())
	out := map[string]any{"titleStyle": equipped.Style, "products": products, "balance": balance, "titles": s.shopTitlesLocked(user, time.Now().Unix()), "title": s.shopTitleLocked(user, time.Now().Unix()), "now": time.Now().Unix()}
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

func (lib *library) handleShopOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	if currentUser(r) == nil || currentUser(r).Role == roleGuest {
		writeJSON(w, 403, map[string]string{"error": "请使用成员账号查看兑换记录"})
		return
	}
	s := lib.contribs
	if s == nil {
		w.WriteHeader(503)
		return
	}
	s.mu.Lock()
	all := r.URL.Query().Get("all") == "1" && isAdmin(r)
	pending := r.URL.Query().Get("pending") == "1"
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 0 {
		page = 0
	}
	if page > 1000000 {
		page = 1000000
	}
	orders := []shopOrder{}
	for i := len(s.data.Shop.Orders) - 1; i >= 0; i-- {
		o := s.data.Shop.Orders[i]
		if !all && !strings.EqualFold(o.User, currentUserName(r)) || pending && o.Status != "pending" {
			continue
		}
		orders = append(orders, o)
	}
	total := len(orders)
	start := page * 30
	if start > total {
		start = total
	}
	end := start + 30
	if end > total {
		end = total
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"orders": orders[start:end], "total": total, "page": page})
}
