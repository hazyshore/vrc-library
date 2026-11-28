package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

// 账号维持（管理员可在「贡献」里改）：
//   - 成员每天扣 Daily 分（贡献可用分）；扣到 0 自动停用。管理员给他加分、可用分大于 0 时自动恢复（管理员手动停用的不会被自动恢复）。
//   - 新成员送 Welcome 分（第一次成为成员时送一次；功能刚启用时已有的成员也各送一次）。
//   - 从没登录过的非管理员账号，创建 Expire 天后自动删除（功能启用前创建的，从启用那天起算）。
//   - 管理员不受影响。每日扣分和赠送只影响可用分，不进排行榜和趋势。

const (
	upkeepDefaultDaily   = 1
	upkeepDefaultWelcome = 7
	upkeepDefaultExpire  = 7
	upkeepCheckEvery     = 10 * time.Minute
	autoOffPoints        = "points" // account.AutoOff：因贡献分扣光被停用
)

type upkeepConfig struct {
	Daily   int               `json:"daily"`   // 每天扣几分；0 = 不扣
	Welcome int               `json:"welcome"` // 新成员送几分
	Expire  int               `json:"expire"`  // 从没登录过的账号创建几天后删除；0 = 不删
	Since   int64             `json:"since"`   // 启用时间：之前创建的账号从这时起算
	Days    map[string]string `json:"days"`    // 成员（小写）→ 上次扣分（或入册）的日期
}

// 只影响可用分、不算「得分」的类别（排行、趋势里不出现）
func balanceOnlyKind(kind string) bool {
	return kind == "redeem" || kind == "upkeep" || kind == "welcome" || kind == "gift_out" || kind == "gift_in" || kind == "shop_buy" || kind == "shop_refund"
}

// upkeepLocked：配置；第一次用时按默认值建好。调用方持有 s.mu。
func (s *contribStore) upkeepLocked() *upkeepConfig {
	if s.data.Upkeep == nil {
		s.data.Upkeep = &upkeepConfig{Daily: upkeepDefaultDaily, Welcome: upkeepDefaultWelcome, Expire: upkeepDefaultExpire, Since: time.Now().Unix()}
		s.saveLater()
	}
	if s.data.Upkeep.Days == nil {
		s.data.Upkeep.Days = map[string]string{}
	}
	return s.data.Upkeep
}

func (s *contribStore) upkeepSettings() upkeepConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := *s.upkeepLocked()
	u.Days = nil
	return u
}

func (s *contribStore) setUpkeep(daily, welcome, expire int) error {
	if daily < 0 || daily > 1000 || welcome < 0 || welcome > 100000 || expire < 0 || expire > 3650 {
		return errors.New("每天扣分 0～1000、新成员赠送 0～100000、未登录删除 0～3650 天")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.upkeepLocked()
	u.Daily, u.Welcome, u.Expire = daily, welcome, expire
	s.saveLater()
	return nil
}

// enrollMember：成员第一次被记进来时送分，并把今天记成已扣（当天不扣）。已经记过的不再送。
func (lib *library) enrollMember(name string, now time.Time) {
	s := lib.contribs
	s.mu.Lock()
	u := s.upkeepLocked()
	key := strings.ToLower(name)
	if _, ok := u.Days[key]; ok {
		s.mu.Unlock()
		return
	}
	u.Days[key] = now.Format("2006-01-02")
	welcome := u.Welcome
	s.saveLater()
	s.mu.Unlock()
	if welcome > 0 {
		s.award(name, "welcome", fmt.Sprintf("新成员赠送 %d 分", welcome), welcome, nil, nil)
	}
}

// upkeepTick：每天给成员扣分、扣光的停用；删掉创建后一直没登录的过期账号。
func (lib *library) upkeepTick(now time.Time) {
	if lib.accounts == nil || lib.contribs == nil {
		return
	}
	today := now.Format("2006-01-02")
	cfg := lib.contribs.upkeepSettings()
	type row struct {
		name, role    string
		disabled      bool
		created, seen int64
	}
	var rows []row
	lib.accounts.mu.Lock()
	for _, a := range lib.accounts.Accounts {
		rows = append(rows, row{a.Name, a.Role, a.Disabled, a.Created, a.LastSeen})
	}
	lib.accounts.mu.Unlock()

	alive := map[string]bool{}
	for _, a := range rows {
		alive[strings.ToLower(a.name)] = true
		// 从没登录过：创建（或启用这个功能）满 Expire 天就删
		if cfg.Expire > 0 && a.role != roleAdmin && a.seen == 0 {
			start := max(a.created, cfg.Since)
			if now.Unix()-start >= int64(cfg.Expire)*86400 {
				if err := lib.accounts.adminAction("", "delete", a.name, "", ""); err != nil {
					log.Printf("账号维持：删除 %s 失败：%v", a.name, err)
				} else {
					delete(alive, strings.ToLower(a.name))
					lib.catalogRevision.Add(1)
					log.Printf("账号维持：%s 创建 %d 天一直没登录，已自动删除", a.name, cfg.Expire)
					lib.activity.add(a.name, "account", fmt.Sprintf("创建 %d 天一直没登录，账号已自动注销", cfg.Expire))
				}
				continue
			}
		}
		if a.role == roleMember && a.disabled {
			lib.restoreIfFunded(a.name) // 赠送落盘后中断或账号保存失败，下一轮继续恢复。
		}
		if a.role != roleMember || a.disabled {
			continue
		}
		lib.enrollMember(a.name, now)
		if cfg.Daily <= 0 {
			continue
		}
		s := lib.contribs
		s.mu.Lock()
		u := s.upkeepLocked()
		key := strings.ToLower(a.name)
		due := u.Days[key] < today
		if due {
			u.Days[key] = today // 停机几天回来也只扣一天
			s.saveLater()
		}
		if !due {
			s.mu.Unlock()
			continue
		}
		bal := 0
		if st := s.statsLocked()[key]; st != nil {
			bal = st.Balance
		}
		if bal > 0 {
			d := min(cfg.Daily, bal)
			s.data.Entries = append(s.data.Entries, contribEntry{Time: now.Unix(), User: a.name, Kind: "upkeep", Points: -d, Text: fmt.Sprintf("每日扣 %d 分", d)})
			bal -= d
		}
		if bal <= 0 {
			if err := lib.accounts.autoDisable(a.name, autoOffPoints); err == nil {
				lib.catalogRevision.Add(1)
				log.Printf("账号维持：%s 贡献分扣光，已停用", a.name)
				lib.activity.add(a.name, "account", "贡献分扣光，账号已自动停用（管理员加分后自动恢复）")
			}
		}
		s.mu.Unlock()
	}
	// 删掉的账号不再记
	lib.contribs.mu.Lock()
	u := lib.contribs.upkeepLocked()
	for k := range u.Days {
		if !alive[k] {
			delete(u.Days, k)
			lib.contribs.saveLater()
		}
	}
	lib.contribs.mu.Unlock()
}

func (lib *library) upkeepLoop() {
	for {
		lib.upkeepTick(time.Now())
		time.Sleep(upkeepCheckEvery)
	}
}

// restoreIfFunded：因为扣光被停用的成员，可用分回到 0 以上就恢复。
func (lib *library) restoreIfFunded(name string) bool {
	if lib.accounts == nil || lib.contribs.balance(name) <= 0 {
		return false
	}
	if lib.accounts.autoEnable(name, autoOffPoints) {
		lib.catalogRevision.Add(1)
		lib.activity.add(name, "account", "贡献分已补上，账号自动恢复")
		return true
	}
	return false
}

// autoDisable：系统停用（记下原因，好自动恢复）。
func (s *accountStore) autoDisable(name, reason string) error {
	return s.update(name, func(a *account) error {
		if a.Role == roleAdmin || a.Disabled {
			return errors.New("跳过")
		}
		a.Disabled, a.AutoOff = true, reason
		s.revokeLocked(a.Name)
		s.saveSessionsLocked()
		return nil
	})
}

// autoEnable：只恢复因 reason 被系统停用的账号；管理员手动停用的不动。
func (s *accountStore) autoEnable(name, reason string) bool {
	return s.update(name, func(a *account) error {
		if !a.Disabled || a.AutoOff != reason {
			return errors.New("跳过")
		}
		a.Disabled, a.AutoOff = false, ""
		return nil
	}) == nil
}
