package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func migrationFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	store := loadAccounts(dir)
	if _, err := store.bootstrap("source", "source-password", nil); err != nil {
		t.Fatal(err)
	}
	if err := store.update("source", func(a *account) error { a.Favorites = []string{"coat"}; a.Streamer = true; return nil }); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"notices.json": `[{"id":"one","title":"公告"}]`, "contrib.json": `{"entries":[{"user":"source"}]}`, "part-profiles.json": `{"coat":{"kind":"clothes"}}`, "assistant.json": `{"key":"private-fixture-value"}`, "sessions.json": `{"private-session":{}}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestMigrationPrivacyAndRestore(t *testing.T) {
	src, dst := migrationFixture(t), t.TempDir()
	for _, password := range []string{"", "fixture-password"} {
		t.Run(map[bool]string{true: "with-credentials", false: "without-credentials"}[password != ""], func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "backup.zip")
			if err := exportOfflineMigration(src, out, password); err != nil {
				t.Fatal(err)
			}
			z, err := zip.OpenReader(out)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range z.File {
				if f.Name == "sessions.json" || f.Name == "assistant.json" {
					t.Fatal("secret file exposed")
				}
			}
			z.Close()
			if password != "" {
				if _, _, err := stageMigration(out, t.TempDir(), "wrong-password", ""); err == nil {
					t.Fatal("wrong password accepted")
				}
			}
			stage := filepath.Join(dst, migrationPending)
			s, _, err := stageMigration(out, filepath.Join(stage, "new"), password, "")
			if err != nil || s.Accounts != 1 || s.Entries != 1 || s.Notices != 1 || s.Profiles != 1 {
				t.Fatal(s, err)
			}
			if err = prepareMigrationPlan(stage, password != ""); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dst, "sessions.json"), []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
			if err = applyPendingMigration(dst); err != nil {
				t.Fatal(err)
			}
			st := loadAccounts(dst)
			if len(st.Accounts) != 1 || !st.Accounts[0].checkPassword("source-password") || !st.Accounts[0].Streamer || len(st.Accounts[0].Favorites) != 1 {
				t.Fatal("lost source account")
			}
			if _, err = os.Stat(filepath.Join(dst, "sessions.json")); !os.IsNotExist(err) {
				t.Fatal("session not cleared")
			}
			b, err := os.ReadFile(filepath.Join(dst, "assistant.json"))
			if password != "" && (err != nil || !bytes.Contains(b, []byte("private-fixture-value"))) {
				t.Fatal("credential missing")
			}
			if password == "" && !os.IsNotExist(err) {
				t.Fatal("credential unexpectedly restored")
			}
			os.RemoveAll(filepath.Join(dst, migrationWork))
		})
	}
}
func TestMigrationRejectsUnexpectedFiles(t *testing.T) {
	for _, name := range []string{"../accounts.json", "boards/../../outside", "sessions.json", "assistant.json", "boards/0123456789abcdef/0123456789abcdef/other"} {
		path := filepath.Join(t.TempDir(), "bad.zip")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("{}"))
		zw.Close()
		f.Close()
		if _, _, err := stageMigration(path, t.TempDir(), "", ""); err == nil {
			t.Fatal(name)
		}
	}
	if requiredRole("GET", "/api/migration") != roleAdmin || requiredRole("POST", "/api/migration") != roleAdmin {
		t.Fatal("admin only")
	}
}
func TestPendingMigrationResumesAfterRename(t *testing.T) {
	src, dst := migrationFixture(t), migrationFixture(t)
	zipPath := filepath.Join(t.TempDir(), "copy.zip")
	if err := exportOfflineMigration(src, zipPath, ""); err != nil {
		t.Fatal(err)
	}
	pending := filepath.Join(dst, migrationPending)
	if _, _, err := stageMigration(zipPath, filepath.Join(pending, "new"), "", ""); err != nil {
		t.Fatal(err)
	}
	if err := prepareMigrationPlan(pending, false); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(pending, "old")
	os.Mkdir(old, 0700)
	if err := os.Rename(filepath.Join(dst, "accounts.json"), filepath.Join(old, "accounts.json")); err != nil {
		t.Fatal(err)
	}
	if err := applyPendingMigration(dst); err != nil {
		t.Fatal(err)
	}
	if len(loadAccounts(dst).Accounts) != 1 {
		t.Fatal("lost accounts after restart")
	}
}
func TestMigrationDatesAndBackupIsolation(t *testing.T) {
	dir := t.TempDir()
	idx := &Index{Items: []*Item{{ID: "new", Files: []FileEntry{{Name: "coat.zip", Size: 123}}}}}
	b, _ := json.Marshal(migrationDates{Files: map[string]int64{contentKey(idx.Items[0]): 8765}})
	os.WriteFile(filepath.Join(dir, "migration-dates.json"), b, 0600)
	if !restoreMigrationDates(dir, idx) || idx.Items[0].Added != 8765 {
		t.Fatal("lost date after directory changed")
	}
	old := deployment
	defer func() { deployment = old }()
	deployment = fnosTestDeployment
	if !strings.HasSuffix((&library{roots: []string{dir}}).backupDir(), ".vrc-library-test") {
		t.Fatal("test backup shares the production slot")
	}
}

func TestMigrationInterruptedRollback(t *testing.T) {
	src, dst := migrationFixture(t), t.TempDir()
	pending := filepath.Join(dst, migrationPending)
	zipPath := filepath.Join(t.TempDir(), "archive.zip")
	if err := exportOfflineMigration(src, zipPath, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := stageMigration(zipPath, filepath.Join(pending, "new"), "", ""); err != nil {
		t.Fatal(err)
	}
	if err := prepareMigrationPlan(pending, false); err != nil {
		t.Fatal(err)
	}
	// Simulate shutdown halfway through recovery, after one replacement
	// was published and an existing directory without a source was moved aside.
	old := filepath.Join(pending, "old")
	if err := os.Mkdir(old, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "accounts.json"), []byte("original accounts"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(pending, "new", "accounts.json"), filepath.Join(dst, "accounts.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(old, "boards"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pending, "rollback"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := applyPendingMigration(dst); err == nil {
		t.Fatal("expected rollback report")
	}
	data, err := os.ReadFile(filepath.Join(dst, "accounts.json"))
	if err != nil || string(data) != "original accounts" {
		t.Fatal("original accounts lost", err)
	}
	if _, err = os.Stat(filepath.Join(dst, "boards")); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(pending); !os.IsNotExist(err) {
		t.Fatal("restore still pending")
	}
}
