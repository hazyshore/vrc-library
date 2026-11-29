package main

import (
	"path/filepath"
	"testing"
	"time"
)

// 账号维持：新成员送分、每天扣一次、扣光停用、加分自动恢复；从没登录过的账号满 7 天删除；管理员不受影响
func TestUpkeep(t *testing.T) {
	lib := &library{contribs: loadContrib(filepath.Join(t.TempDir(), "contrib.json")), accounts: loadAccounts(t.TempDir())}
	s := lib.accounts
	s.bootstrap("boss", "boss-password", nil)
	s.adminAction("boss", "create", "kid", "kid-password", "member")
	s.adminAction("boss", "create", "ghost", "ghost-password", "member")
	s.adminAction("boss", "create", "peek", "peek-password", "guest")
	s.update("kid", func(a *account) error { a.LastSeen = 1; return nil }) // 登录过
	day := func(n int) time.Time { return time.Date(2026, 11, 1+n, 9, 0, 0, 0, time.Local) }
	lib.contribs.mu.Lock()
	lib.contribs.upkeepLocked().Since = day(0).Unix()
	lib.contribs.mu.Unlock()
	s.update("ghost", func(a *account) error { a.Created = day(0).Unix(); return nil })
	s.update("peek", func(a *account) error { a.Created = day(0).Unix(); return nil })

	// 第一天：成员入册，各送 7 分，当天不扣
	lib.upkeepTick(day(0))
	lib.upkeepTick(day(0).Add(time.Hour))
	if b := lib.contribs.balance("kid"); b != 7 {
		t.Fatalf("新成员应送 7 分、当天不扣：%d", b)
	}
	if lib.contribs.balance("boss") != 0 || lib.contribs.balance("peek") != 0 {
		t.Fatal("管理员和访客不送分")
	}
	// 之后每天扣 1 分，同一天只扣一次
	lib.upkeepTick(day(1))
	lib.upkeepTick(day(1).Add(2 * time.Hour))
	if b := lib.contribs.balance("kid"); b != 6 {
		t.Fatalf("第二天应扣 1 分：%d", b)
	}
	// 赠送和扣分不算「得分」
	lib.contribs.mu.Lock()
	st := lib.contribs.statsLocked()["kid"]
	lib.contribs.mu.Unlock()
	if st.Earned != 0 || st.Balance != 6 {
		t.Fatalf("赠送和扣分只动可用分：%+v", st)
	}

	// 第 7 天：从没登录过的成员和访客都删掉；登录过的、管理员不删
	for n := 2; n <= 7; n++ {
		lib.upkeepTick(day(n))
	}
	if s.userByName("ghost") != nil || s.userByName("peek") != nil {
		t.Fatal("创建 7 天一直没登录的账号应删除")
	}
	if s.userByName("kid") == nil || s.userByName("boss") == nil {
		t.Fatal("登录过的账号和管理员不能删")
	}
	if b := lib.contribs.balance("kid"); b != 0 || !s.userByName("kid").Disabled || s.userByName("kid").AutoOff != autoOffPoints {
		t.Fatalf("7 分扣完应停用：%d %+v", b, s.userByName("kid"))
	}
	lib.upkeepTick(day(8))
	if b := lib.contribs.balance("kid"); b != 0 {
		t.Fatalf("停用后不再扣成负数：%d", b)
	}

	// 管理员加分：自动恢复
	lib.contribs.award("kid", "adjust", "管理员 boss：补分", 5, nil, nil)
	if !lib.restoreIfFunded("kid") || s.userByName("kid").Disabled {
		t.Fatal("加分后应自动恢复")
	}
	// 管理员手动停用的：加分也不自动恢复
	s.adminAction("boss", "disable", "kid", "", "")
	if lib.restoreIfFunded("kid") || !s.userByName("kid").Disabled {
		t.Fatal("管理员手动停用的不能被自动恢复")
	}

	// 同一个人删掉重建：重新算新成员；改回成员不重复送
	s.adminAction("boss", "enable", "kid", "", "")
	s.adminAction("boss", "role", "kid", "", "guest")
	s.adminAction("boss", "role", "kid", "", "member")
	lib.enrollMember("kid", day(9))
	if b := lib.contribs.balance("kid"); b != 5 {
		t.Fatalf("以前当过成员的不再送：%d", b)
	}

	// 关掉每日扣分 / 未登录删除
	if err := lib.contribs.setUpkeep(0, 7, 0); err != nil {
		t.Fatal(err)
	}
	s.adminAction("boss", "create", "late", "late-password", "member")
	s.update("late", func(a *account) error { a.Created = day(0).Unix(); return nil })
	lib.upkeepTick(day(30))
	if s.userByName("late") == nil || lib.contribs.balance("kid") != 5 {
		t.Fatal("关掉后不扣分、不删账号")
	}
	if err := lib.contribs.setUpkeep(-1, 0, 0); err == nil {
		t.Fatal("负数应拒绝")
	}
}
