package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestLocalRecoveryPreservesAccount(t *testing.T) {
	dir := t.TempDir()
	s := loadAccounts(dir)
	if _, err := s.bootstrap("Owner", "initial-pass", []string{"Airi"}); err != nil {
		t.Fatal(err)
	}
	if err := s.update("Owner", func(a *account) error { a.Favorites = []string{"coat"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.adminAction("Owner", "create", "friend", "member-pass", roleMember); err != nil {
		t.Fatal(err)
	}
	original, _, err := s.login("Owner", "initial-pass", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	s.fails["g:owner"] = &failure{until: time.Now().Add(time.Hour)}
	s.fails["i:127.0.0.1"] = &failure{until: time.Now().Add(time.Hour)}
	s.fails["i:192.0.2.1"] = &failure{until: time.Now().Add(time.Hour)}
	var input, output bytes.Buffer
	enc := json.NewEncoder(&input)
	for _, req := range []map[string]string{
		{"action": "list"},
		{"action": "reset", "name": "friend", "password": "new-member-pass"},
		{"action": "reset", "name": "unknown", "password": "guess-pass"},
		{"action": "reset", "name": "Owner", "password": "x"},
		{"action": "reset", "name": "Owner", "password": "replacement-pass"},
	} {
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
	}
	s.serveLocalRecovery(&input, &output)
	dec := json.NewDecoder(&output)
	var names struct{ Names []string }
	if err := dec.Decode(&names); err != nil || len(names.Names) != 1 || names.Names[0] != "Owner" {
		t.Fatal(names, err)
	}
	for i := 0; i < 4; i++ {
		var result struct{ Error string }
		if err := dec.Decode(&result); err != nil || (result.Error == "") != (i == 3) {
			t.Fatal(i, result, err)
		}
	}
	if _, _, err := s.login("Owner", "replacement-pass", "127.0.0.1"); err != nil || s.fails["i:192.0.2.1"] == nil {
		t.Fatal("wrong lockout scope", err)
	}
	s = loadAccounts(dir)
	if s.userByToken(original) != nil {
		t.Fatal("old session survived restart")
	}
	if _, _, err := s.login("Owner", "initial-pass", "127.0.0.1"); err == nil {
		t.Fatal("old password accepted")
	}
	_, a, err := s.login("Owner", "replacement-pass", "127.0.0.1")
	if err != nil || a.Name != "Owner" || len(a.Favorites) != 1 || a.Favorites[0] != "coat" || len(a.MyAvatars) != 1 {
		t.Fatal("original account not preserved", err)
	}
}
