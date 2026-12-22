package main

import (
	"errors"
	"strings"
)

// Each top-level store belongs to exactly one selectable category.
var migrationGroups = map[string][]string{
	"settings":    {"settings.json", "import-covers"},
	"records":     {"moves.json", "migration-dates.json"},
	"booth":       {"booth.json", "intros"},
	"accounts":    {"accounts.json"},
	"boards":      {"boards"},
	"shop":        {"contrib.json", "shop-images"},
	"notices":     {"notices.json"},
	"profiles":    {"part-profiles.json"},
	"credentials": {"credentials.bin"},
	"network":     {"network.bin"},
}

func defaultMigrationGroups(credentials bool) []string {
	groups := []string{"settings", "records", "booth", "accounts", "boards", "shop", "notices", "profiles"}
	if credentials {
		groups = append(groups, "credentials")
	}
	return groups
}

func validateMigrationGroups(groups []string) error {
	if len(groups) == 0 {
		return errors.New("请至少选择一项迁移内容")
	}
	seen := map[string]bool{}
	for _, group := range groups {
		if migrationGroups[group] == nil || seen[group] {
			return errors.New("迁移范围包含未知或重复项目")
		}
		seen[group] = true
	}
	if seen["credentials"] && !seen["accounts"] {
		return errors.New("携带 BOOTH 登录时，请同时选择所属的素材库账号")
	}
	return nil
}

func migrationIncludes(groups []string, name string) bool {
	root, _, _ := strings.Cut(name, "/")
	for _, group := range groups {
		if containsString(migrationGroups[group], root) {
			return true
		}
	}
	return false
}
