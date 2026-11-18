package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func giftFixture(t *testing.T) *library {
	t.Helper()
	dir := t.TempDir()
	accounts := loadAccounts(dir)
	accounts.Accounts = []*account{
		{Name: "Ann", Role: roleMember, DailyLimit: 1 << 30},
		{Name: "Bob", Role: roleMember},
		{Name: "Boss", Role: roleAdmin},
		{Name: "Visitor", Role: roleGuest},
		{Name: "Paused", Role: roleMember, Disabled: true, AutoOff: autoOffPoints},
		{Name: "Manual", Role: roleMember, Disabled: true},
	}
	s := loadContrib(filepath.Join(dir, "contrib.json"))
	s.data.Entries = []contribEntry{{Time: time.Now().Unix(), User: "Ann", Kind: "upload", Points: 50}}
	s.save()
	t.Cleanup(func() {
		s.mu.Lock()
		if s.saveTimer != nil {
			s.saveTimer.Stop()
		}
		s.mu.Unlock()
	})
	return &library{accounts: accounts, contribs: s}
}

func TestContribGiftAtomicAndReplay(t *testing.T) {
	lib := giftFixture(t)
	s := lib.contribs
	id := strings.Repeat("a", 32)
	if err := lib.giftContrib("ann", "BOB", 20, id); err != nil {
		t.Fatal(err)
	}
	if s.balance("Ann") != 30 || s.balance("Bob") != 20 {
		t.Fatal("双方余额错误")
	}
	loaded := loadContrib(s.path)
	if loaded.balance("Ann") != 30 || loaded.balance("Bob") != 20 {
		t.Fatal("双方记录必须一起落盘")
	}
	lib.contribs = loaded
	if err := lib.giftContrib("Ann", "Bob", 20, id); err != nil {
		t.Fatal(err)
	}
	if loaded.balance("Ann") != 30 || len(loaded.data.Entries) != 3 {
		t.Fatal("重启后重试不能重复扣款")
	}
	if err := lib.giftContrib("Ann", "Bob", 21, id); err == nil {
		t.Fatal("同一请求不能更换数量")
	}
	if err := lib.giftContrib("Ann", "Boss", 20, id); err == nil {
		t.Fatal("同一请求不能更换接收者")
	}
	loaded.mu.Lock()
	stats := loaded.statsLocked()
	days := loaded.dailyLocked("Bob", 30, false)
	loaded.mu.Unlock()
	if stats["ann"].Earned != 50 || stats["bob"].Earned != 0 || days[len(days)-1].Points != 0 {
		t.Fatal("赠送不能计入贡献排名")
	}
}

func TestContribGiftTrendMetrics(t *testing.T) {
	lib := giftFixture(t)
	lib.contribs.data.Entries[0].Points = 8000
	lib.contribs.data.Entries[0].Time = time.Now().AddDate(0, 0, -1).Unix()
	if err := lib.giftContrib("Ann", "Bob", 3000, strings.Repeat("a", 32)); err != nil {
		t.Fatal(err)
	}
	s := lib.contribs
	s.mu.Lock()
	all := s.dailyLocked("", 30, true)[29]
	own := s.dailyLocked("Ann", 30, true)[29]
	earned := s.dailyLocked("Ann", 30, false)[29]
	s.mu.Unlock()
	if all.Open != 8000 || all.Close != 8000 || all.Low != 8000 || all.High != 8000 {
		t.Fatalf("合计不应出现赠送影线：%+v", all)
	}
	if own.Close-own.Open != -3000 || earned.Close != 8000 || earned.Points != 0 {
		t.Fatalf("区分余额与贡献：%+v %+v", own, earned)
	}
	for metric, want := range map[string]int{"earned": 8000, "balance": 5000} {
		r := httptest.NewRequest("GET", "/api/contrib?trend=Ann&metric="+metric, nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, lib.accounts.userByName("Boss")))
		w := httptest.NewRecorder()
		lib.handleContrib(w, r)
		var out struct {
			Kline string
			Daily []contribDay
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.Kline != metric || out.Daily[len(out.Daily)-1].Close != want {
			t.Fatal(w.Body.String())
		}
	}
}

func TestContribGiftValidationAndSaveFailure(t *testing.T) {
	lib := giftFixture(t)
	for _, c := range []struct {
		from, to string
		points   int
	}{
		{"Ann", "ann", 1}, {"Ann", "Bob", 0}, {"Ann", "Bob", -1},
		{"Ann", "Bob", 51}, {"Ann", "missing", 1}, {"Ann", "Visitor", 1},
		{"Visitor", "Bob", 1}, {"Paused", "Bob", 1}, {"missing", "Bob", 1},
	} {
		if err := lib.giftContrib(c.from, c.to, c.points, strings.Repeat("b", 32)); err == nil {
			t.Fatalf("应拒绝 %+v", c)
		}
	}
	if err := lib.giftContrib("Ann", "Bob", 1, "invalid"); err == nil {
		t.Fatal("无效请求 ID")
	}
	s := lib.contribs
	goodPath := s.path
	s.path = filepath.Join(t.TempDir(), "missing", "contrib.json")
	if err := lib.giftContrib("Ann", "Bob", 10, strings.Repeat("c", 32)); err == nil {
		t.Fatal("应报告保存失败")
	}
	if s.balance("Ann") != 50 || s.balance("Bob") != 0 || len(s.data.Entries) != 1 {
		t.Fatal("保存失败必须回滚双方")
	}
	s.path = goodPath
	if err := lib.giftContrib("Ann", "Bob", 10, strings.Repeat("c", 32)); err != nil {
		t.Fatal(err)
	}
}

func TestContribGiftConcurrentSpending(t *testing.T) {
	lib := giftFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				_ = lib.giftContrib("Ann", "Bob", 3, fmt.Sprintf("%032x", i+1))
			} else {
				_ = lib.redeemContrib("Ann", 1)
			}
		}(i)
	}
	wg.Wait()
	s := lib.contribs
	if s.balance("Ann") < 0 {
		t.Fatal("赠送和兑换不能超支")
	}
	bonus := lib.accounts.quota("Ann").Bonus >> 30
	if s.balance("Ann")+s.balance("Bob")+int(bonus)*contribDefaultRate != 50 {
		t.Fatal("总积分必须守恒")
	}
	s.save()
	loaded := loadContrib(s.path)
	if loaded.balance("Ann") != s.balance("Ann") || loaded.balance("Bob") != s.balance("Bob") {
		t.Fatal("并发后持久化不一致")
	}
}

func TestContribGiftConcurrentReplay(t *testing.T) {
	lib := giftFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := lib.giftContrib("Ann", "Bob", 10, strings.Repeat("d", 32)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if lib.contribs.balance("Ann") != 40 || lib.contribs.balance("Bob") != 10 {
		t.Fatal("并发重试重复扣款")
	}
}

func TestContribGiftUpkeepAndRecovery(t *testing.T) {
	lib := giftFixture(t)
	s := lib.contribs
	if err := s.setUpkeep(20, 0, 0); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.data.Upkeep.Days["ann"] = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	s.mu.Unlock()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = lib.giftContrib("Ann", "Bob", 40, strings.Repeat("1", 32))
	}()
	go func() {
		defer wg.Done()
		lib.upkeepTick(time.Now())
	}()
	wg.Wait()
	if s.balance("Ann") < 0 || s.balance("Bob") < 0 {
		t.Fatal("每日扣分与赠送不能超支")
	}

	// 模拟积分已落盘、进程在恢复账号前退出，定时维护应补完恢复。
	lib = giftFixture(t)
	if err := lib.giftContrib("Ann", "Paused", 5, strings.Repeat("2", 32)); err != nil {
		t.Fatal(err)
	}
	lib.contribs = loadContrib(lib.contribs.path)
	defer func() {
		lib.contribs.mu.Lock()
		if lib.contribs.saveTimer != nil {
			lib.contribs.saveTimer.Stop()
		}
		lib.contribs.mu.Unlock()
	}()
	lib.upkeepTick(time.Now())
	if lib.accounts.userByName("Paused").Disabled {
		t.Fatal("持久化赠送后的恢复应能补完")
	}
}

func TestContribGiftAPIAndRestore(t *testing.T) {
	lib := giftFixture(t)
	call := func(name, body string) *httptest.ResponseRecorder {
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/contrib", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, lib.accounts.userByName(name)))
		w := httptest.NewRecorder()
		lib.handleContrib(w, r)
		return w
	}
	for i, recipient := range []string{"Paused", "Manual", "Boss", "Bob"} {
		body := fmt.Sprintf(`{"action":"gift","user":%q,"points":5,"giftId":"%032x","from":"Boss"}`, recipient, i+1)
		if w := call("Ann", body); w.Code != 200 {
			t.Fatalf("赠送失败 %d %s", w.Code, w.Body.String())
		}
	}
	if lib.contribs.balance("Ann") != 30 || lib.contribs.balance("Boss") != 5 {
		t.Fatal("必须从登录账号扣款")
	}
	if lib.accounts.userByName("Paused").Disabled || !lib.accounts.userByName("Manual").Disabled {
		t.Fatal("只恢复因积分不足停用的账号")
	}
	if w := call("Boss", `{"action":"gift","user":"Ann","points":2,"giftId":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := call("Visitor", `{"action":"gift","user":"Ann","points":1,"giftId":"ffffffffffffffffffffffffffffffff"}`); w.Code != 403 {
		t.Fatal("访客不能赠送")
	}
	var out struct {
		Recipients []string
		Recent     []contribEntry
	}
	if err := json.Unmarshal(call("Bob", "").Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, name := range out.Recipients {
		if name == "Bob" || name == "Visitor" {
			t.Fatal("接收人列表不应包含自己或访客")
		}
	}
	if len(out.Recent) != 1 || out.Recent[0].Kind != "gift_in" || out.Recent[0].Peer != "Ann" {
		t.Fatal("成员应看到自己的收赠记录", out.Recent)
	}
}
