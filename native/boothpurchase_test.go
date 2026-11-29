package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestMaterialPurchaseBadgeUsesViewerAndActiveMembers(t *testing.T) {
	resetOwnedState()
	defer resetOwnedState()
	lib := extensionFixture(t)
	if err := lib.accounts.adminAction("boss", "create", "paused", "paused-password", roleMember); err != nil {
		t.Fatal(err)
	}
	if err := lib.accounts.adminAction("boss", "disable", "paused", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(lib.dataPath("booth-owned"), 0o700); err != nil {
		t.Fatal(err)
	}
	save := func(user string, items ...boothOwned) {
		t.Helper()
		if err := lib.setBoothAccount(user, func(a *boothAccount) { a.Cookie = "private-fixture-cookie-" + user }); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONAtomic(lib.ownedPath(user), boothOwnedSaved{Synced: 1, Items: items}); err != nil {
			t.Fatal(err)
		}
	}
	purchase := func(id string) boothOwned {
		return boothOwned{ID: id, Kinds: []string{"purchase"}, Title: "private-fixture-purchase"}
	}
	save("boss", purchase("1234501"), purchase("1234502"))
	save(roleMember, boothOwned{ID: "1234501", Kinds: []string{"gift"}}, purchase("1234502"), purchase("1234503"),
		boothOwned{ID: "1234504", Kinds: []string{"free"}}, boothOwned{ID: "1234506", Kinds: []string{"gift"}})
	save(roleGuest, purchase("1234504"))
	save("paused", purchase("1234505"))

	items := lib.index.Items
	for i, id := range []string{"1234501", "1234502", "1234503", "1234504", "1234505", "1234506"} {
		items[i].Booth = id
	}
	list := func(user string) map[string]string {
		t.Helper()
		w := extensionCall(t, lib, user, "/api/items")
		var out struct {
			Items []itemView `json:"items"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Items) == 0 {
			t.Fatalf("%s list: %d %s", user, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "private-fixture-") {
			t.Fatalf("list exposed purchase records for %s", user)
		}
		status := map[string]string{}
		for _, item := range out.Items {
			if item.BoothPurchase != "" {
				status[item.Booth] = item.BoothPurchase
			}
		}
		return status
	}
	if got := list("boss"); len(got) != 4 || got["1234501"] != "self" || got["1234502"] != "self" || got["1234503"] != "member" || got["1234506"] != "member" {
		t.Fatalf("administrator badges: %v", got)
	}
	if got := list(roleMember); len(got) != 4 || got["1234501"] != "self" || got["1234502"] != "self" || got["1234503"] != "self" || got["1234506"] != "self" {
		t.Fatalf("member badges: %v", got)
	}
	if got := list(roleGuest); len(got) != 0 {
		t.Fatalf("guest saw purchase statuses: %v", got)
	}
	// Passive detail must agree with the list so opening a card cannot lose its badge.
	for user, want := range map[string]string{"boss": "member", roleMember: "self"} {
		w := extensionCall(t, lib, user, "/api/item?passive=1&id="+items[5].ID)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"boothPurchase":"`+want+`"`) {
			t.Fatalf("%s gift detail status: %d %s", user, w.Code, w.Body)
		}
	}
	before := lib.catalogRevision.Load()
	w := extensionPost(t, lib, roleMember, "/api/booth-owned", `{"action":"cookie","cookie":""}`)
	got := list("boss")
	if w.Code != 200 || lib.catalogRevision.Load() <= before || got["1234503"] != "" || got["1234506"] != "" {
		t.Fatalf("disconnect must invalidate the group badge: %d %s", w.Code, w.Body)
	}
	if got := list(roleMember)["1234501"]; got != "member" {
		t.Fatalf("a member with no BOOTH connection can still see the group badge: %q", got)
	}
}
