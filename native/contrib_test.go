package main

import (
	"path/filepath"
	"testing"
	"time"
)

// 贡献值：同一个素材同一类只算一次（整理 7 天内只算一次），撤销批次扣回，兑换扣分并加今天的额外额度
func TestContribAwardRevokeRedeem(t *testing.T) {
	dir := t.TempDir()
	s := loadContrib(filepath.Join(dir, "contrib.json"))

	if got := s.award("Ann", "bind", "绑定", contribBind, []string{"bind:a", "bind:b"}, nil); got != 2*contribBind {
		t.Fatalf("两个新素材应得 %d 分，得到 %d", 2*contribBind, got)
	}
	if got := s.award("ann", "bind", "再绑一次", contribBind, []string{"bind:a"}, nil); got != 0 {
		t.Fatalf("同一个素材（账号名大小写不同）不应再得分，得到 %d", got)
	}
	if got := s.award("Bob", "bind", "别人绑", contribBind, []string{"bind:a"}, nil); got != contribBind {
		t.Fatalf("别的账号照样得分，得到 %d", got)
	}

	if got := s.award("Ann", "organize", "移动", contribOrganize, []string{"move:X", "move:Y"}, []string{"batch1"}); got != 2 {
		t.Fatalf("整理两个素材应得 2 分，得到 %d", got)
	}
	if got := s.award("Ann", "organize", "又移动", contribOrganize, []string{"move:X"}, []string{"batch2"}); got != 0 {
		t.Fatalf("7 天内再移动同一个素材不得分，得到 %d", got)
	}
	// 撤销 batch1：那 2 分作废，之后重新整理同一个素材又能得分
	s.revoke("batch1")
	if b := s.balance("Ann"); b != 2*contribBind {
		t.Fatalf("撤销后应只剩绑定的 %d 分，得到 %d", 2*contribBind, b)
	}
	if got := s.award("Ann", "organize", "重新移动", contribOrganize, []string{"move:X"}, []string{"batch3"}); got != 1 {
		t.Fatalf("撤销后重新整理应得分，得到 %d", got)
	}
	// 冷却过了也能再得分
	s.mu.Lock()
	s.earned[contribUserKey("Ann", "move:X")] = time.Now().Add(-8 * 24 * time.Hour)
	s.mu.Unlock()
	if got := s.award("Ann", "organize", "很久以后", contribOrganize, []string{"move:X"}, nil); got != 1 {
		t.Fatalf("7 天后再整理应得分，得到 %d", got)
	}

	// 存盘后重新读回，统计不变
	s.save()
	again := loadContrib(filepath.Join(dir, "contrib.json"))
	if again.balance("Ann") != s.balance("Ann") {
		t.Fatalf("重新读回后分数应一致：%d / %d", again.balance("Ann"), s.balance("Ann"))
	}

	// 兑换：成员有每日限量才能换；分不够拒绝；换完扣分、今天额度增加
	lib := &library{contribs: s, accounts: &accountStore{dir: dir, Accounts: []*account{
		{Name: "Ann", Role: roleMember, DailyLimit: 1 << 30},
		{Name: "Boss", Role: roleAdmin},
	}}}
	if err := lib.redeemContrib("Boss", 1); err == nil {
		t.Fatal("没有限量的账号不需要兑换")
	}
	if err := lib.redeemContrib("Ann", 100); err == nil {
		t.Fatal("分不够应拒绝")
	}
	s.award("Ann", "adjust", "管理员加分", 20, nil, nil)
	before := s.balance("Ann")
	if err := lib.redeemContrib("Ann", 1); err != nil {
		t.Fatal(err)
	}
	if s.balance("Ann") != before-contribDefaultRate {
		t.Fatalf("兑换 1 GB 应扣 %d 分：%d → %d", contribDefaultRate, before, s.balance("Ann"))
	}
	q := lib.accounts.quota("Ann")
	if q.Limit != 2<<30 || q.Bonus != 1<<30 {
		t.Fatalf("今天额度应是 1 GB 限量 + 1 GB 兑换：%+v", q)
	}
	s.mu.Lock()
	st := s.statsLocked()["ann"]
	s.mu.Unlock()
	if st.Earned != before || st.Kinds["redeem"] != 0 {
		t.Fatalf("兑换不算进累计得分：%+v", st)
	}
}

// 管理员改得分规则：之后按新分数算，0 = 不计分；和默认一样的不单独记
func TestContribCustomPoints(t *testing.T) {
	lib := &library{contribs: loadContrib(filepath.Join(t.TempDir(), "contrib.json"))}
	if lib.contribs.pts("upload") != contribUpload {
		t.Fatal("没改过时用默认分数")
	}
	if err := lib.setContribPoints(map[string]int{"upload": 8, "organize": 0}); err != nil {
		t.Fatal(err)
	}
	if lib.contribs.pts("upload") != 8 || lib.contribs.pts("organize") != 0 {
		t.Fatalf("改后应是 8 和 0：%d %d", lib.contribs.pts("upload"), lib.contribs.pts("organize"))
	}
	if got := lib.contribs.award("Ann", "organize", "移动", lib.contribs.pts("organize"), []string{"move:X"}, nil); got != 0 {
		t.Fatalf("设成 0 的不计分，得到 %d", got)
	}
	if err := lib.setContribPoints(map[string]int{"upload": -1}); err == nil {
		t.Fatal("负数应拒绝")
	}
	if err := lib.setContribPoints(map[string]int{"nope": 1}); err == nil {
		t.Fatal("未知规则应拒绝")
	}
	if err := lib.setContribPoints(map[string]int{"upload": contribUpload}); err != nil || len(lib.contribs.data.Points) != 1 {
		t.Fatalf("改回默认就不单独记：%v %v", err, lib.contribs.data.Points)
	}
	var nilStore *contribStore
	if nilStore.pts("bind") != contribBind {
		t.Fatal("没有贡献记录时（测试里）用默认分数")
	}
}

// 按天统计：最近 30 天每天一项（没得分的是 0），今天的分算进 today；兑换、撤销的不算；可以只看某个账号。
func TestContribDaily(t *testing.T) {
	s := loadContrib(t.TempDir() + "/contrib.json")
	s.award("kid", "upload", "上传", 5, []string{"a"}, nil)
	s.award("kid", "bind", "绑定", 3, []string{"b"}, nil)
	s.award("boss", "organize", "整理", 1, []string{"c"}, []string{"batch1"})
	s.award("kid", "redeem", "兑换", -2, nil, nil)
	s.mu.Lock()
	old := time.Now().AddDate(0, 0, -3).Unix()
	s.data.Entries = append(s.data.Entries, contribEntry{Time: old, User: "kid", Kind: "fix", Points: 4})
	s.mu.Unlock()
	s.revoke("batch1")

	s.mu.Lock()
	all, kid := s.dailyLocked("", 0, false), s.dailyLocked("KID", 90, false)
	kidBalance := s.dailyLocked("kid", 0, true)
	stats := s.statsLocked()
	s.mu.Unlock()
	if len(all) != 30 || len(kid) != 90 {
		t.Fatalf("天数不对：%d %d", len(all), len(kid))
	}
	if last := all[29]; last.Day != time.Now().Format("2006-01-02") || last.Points != 8 || last.Kinds["upload"] != 5 {
		t.Fatalf("今天应是 5+3（兑换、撤销的不算）：%+v", last)
	}
	if all[26].Points != 4 {
		t.Fatalf("3 天前应有 4 分：%+v", all[26])
	}
	if stats["kid"].Today != 8 || stats["boss"] != nil { // boss 唯一的一笔撤销了
		t.Fatalf("今天的得分不对：%+v %+v", stats["kid"], stats["boss"])
	}
	// K 线：后补的 3 天前那笔按时间排进去；累计得分只涨，可用积分把兑换也算上
	if d := all[26]; d.Open != 0 || d.Close != 4 || d.High != 4 || d.Low != 4 {
		t.Fatalf("3 天前的 K 线不对：%+v", d)
	}
	if d := all[29]; d.Open != 4 || d.Close != 12 || d.High != 12 || d.Low != 9 {
		t.Fatalf("今天的累计得分 K 线不对：%+v", d)
	}
	if d := kidBalance[29]; d.Open != 4 || d.High != 12 || d.Low != 9 || d.Close != 10 || d.Points != 8 || d.Kinds["redeem"] != -2 {
		t.Fatalf("今天的可用积分 K 线应是 4 → 最高 12 → 兑换后 10：%+v", d)
	}
	if all[27].Prev != 4 || all[29].Prev != 0 || kidBalance[29].Prev != 0 {
		t.Fatalf("前一天的增减不对：%+v %+v", all[27], all[29])
	}
	if d := kidBalance[28]; d.Open != 4 || d.Close != 4 || d.Points != 0 {
		t.Fatalf("没有记录的日子开盘等于收盘：%+v", d)
	}
}
