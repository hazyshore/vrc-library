package main

type boothPurchases struct {
	self    map[string]bool
	members []map[string]bool
}

func (p boothPurchases) status(id string) string {
	if id == "" {
		return ""
	}
	if p.self[id] {
		return "self"
	}
	for _, ids := range p.members {
		if ids[id] {
			return "member"
		}
	}
	return ""
}

// Each saved set is immutable once published. A list request can check its page
// against those sets without walking purchase histories or holding their locks.
func (lib *library) boothPurchasesFor(viewer *account) boothPurchases {
	var out boothPurchases
	if viewer == nil || (viewer.Role != roleAdmin && viewer.Role != roleMember) || lib.accounts == nil {
		return out
	}
	var users []string
	lib.accounts.mu.Lock()
	for _, a := range lib.accounts.Accounts {
		if !a.Disabled && (a.Role == roleAdmin || a.Role == roleMember) {
			users = append(users, a.Name)
		}
	}
	lib.accounts.mu.Unlock()

	boothAcct.Lock()
	lib.loadBoothAccounts()
	connected := users[:0]
	for _, user := range users {
		if boothAcct.all[user].Cookie != "" {
			connected = append(connected, user)
		}
	}
	boothAcct.Unlock()

	boothOwnedState.Lock()
	defer boothOwnedState.Unlock()
	for _, user := range connected {
		ids := lib.loadOwnedStateLocked(user).purchases
		if user == viewer.Name {
			out.self = ids
		} else if len(ids) != 0 {
			out.members = append(out.members, ids)
		}
	}
	return out
}
