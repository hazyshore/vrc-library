package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 两条记录在同一次原子写入中落盘。余额检查与扣分共用贡献锁，
// 锁顺序与兑换一致：贡献记录 → 账号；后台保存也持有贡献锁。
func (lib *library) giftContrib(from, to string, points int, id string) error {
	if lib.accounts == nil || lib.contribs == nil || from == "" {
		return errors.New("需要登录后赠送积分")
	}
	to = strings.TrimSpace(to)
	if points <= 0 {
		return errors.New("赠送积分必须是正整数")
	}
	if strings.EqualFold(from, to) {
		return errors.New("请选择其他成员")
	}
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 16 {
		return errors.New("赠送请求无效，请刷新后重试")
	}
	id = strings.ToLower(id)
	s := lib.contribs
	s.mu.Lock()
	defer s.mu.Unlock()
	// 同一请求重试（包括重启之后）返回原结果，不能重复扣分。
	for _, e := range s.data.Entries {
		if e.Kind == "gift_out" && e.GiftID == id && strings.EqualFold(e.User, from) {
			if e.Points != -points || !strings.EqualFold(e.Peer, to) {
				return errors.New("这次赠送请求的成员或数量已变化，请重新发起")
			}
			return nil
		}
	}
	lib.accounts.mu.Lock()
	defer lib.accounts.mu.Unlock()
	sender, recipient := lib.accounts.findLocked(from), lib.accounts.findLocked(to)
	if sender == nil || sender.Disabled || (sender.Role != roleAdmin && sender.Role != roleMember) {
		return errors.New("这个账号不能赠送积分")
	}
	if recipient == nil || (recipient.Role != roleAdmin && recipient.Role != roleMember) {
		return errors.New("请选择存在的成员或管理员账号")
	}
	stats := s.statsLocked()
	balance, targetBalance := 0, 0
	if st := stats[strings.ToLower(sender.Name)]; st != nil {
		balance = st.Balance
	}
	if st := stats[strings.ToLower(recipient.Name)]; st != nil {
		targetBalance = st.Balance
	}
	if points > balance {
		return fmt.Errorf("可用积分不足，当前有 %d 分", balance)
	}
	if targetBalance > int(^uint(0)>>1)-points {
		return errors.New("对方的积分已达上限")
	}
	now, before := time.Now().Unix(), len(s.data.Entries)
	s.data.Entries = append(s.data.Entries,
		contribEntry{Time: now, User: sender.Name, Kind: "gift_out", Points: -points, Text: fmt.Sprintf("赠送 %d 积分给 %s", points, recipient.Name), GiftID: id, Peer: recipient.Name},
		contribEntry{Time: now, User: recipient.Name, Kind: "gift_in", Points: points, Text: fmt.Sprintf("收到 %s 赠送的 %d 积分", sender.Name, points), GiftID: id, Peer: sender.Name},
	)
	if err := writeJSONAtomic(s.path, s.data); err != nil {
		s.data.Entries = s.data.Entries[:before]
		return fmt.Errorf("赠送保存失败，请重试：%w", err)
	}
	return nil
}
