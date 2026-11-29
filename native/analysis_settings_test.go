package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewLibrarySettingsDefaults(t *testing.T) {
	data := t.TempDir()
	lib := &library{dataDir: data}
	lib.loadAnalysisState()
	if !lib.settings.BoothEnabled || !lib.settings.AllowDelete {
		t.Fatal("a new library should enable BOOTH supplementation and recycling")
	}

	reloaded := &library{dataDir: data}
	reloaded.loadAnalysisState()
	if !reloaded.settings.BoothEnabled || !reloaded.settings.AllowDelete {
		t.Fatal("the defaults should survive a restart")
	}

	reloaded.settings.BoothEnabled = false
	reloaded.settings.AllowDelete = false
	if err := reloaded.saveSettings(); err != nil {
		t.Fatal(err)
	}
	reloaded = &library{dataDir: data}
	reloaded.loadAnalysisState()
	if reloaded.settings.BoothEnabled || reloaded.settings.AllowDelete {
		t.Fatal("turning off the settings should survive a restart")
	}
}

func TestExistingLibrarySettingsKeepTheirDefaults(t *testing.T) {
	for _, name := range []string{"settings.json", "accounts.json", "index.json", "booth.json", "listings.json.gz", backupLatest} {
		t.Run(name, func(t *testing.T) {
			lib := &library{dataDir: t.TempDir(), roots: []string{t.TempDir()}}
			path := lib.dataPath(name)
			if name == backupLatest {
				if err := os.MkdirAll(lib.backupDir(), 0o700); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(lib.backupDir(), name)
			}
			if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			lib.loadAnalysisState()
			if lib.settings.BoothEnabled || lib.settings.AllowDelete {
				t.Fatal("existing library settings must not be enabled by default")
			}
			if name == backupLatest && !lib.freshInstall {
				t.Fatal("a library with a backup should still offer recovery")
			}
		})
	}
}
