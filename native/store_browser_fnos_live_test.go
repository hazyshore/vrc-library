package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// Explicit opt-in local Chromium fixture, no credentials or external requests.
func TestFnosBrowserLiveCDP(t *testing.T) {
	endpoint := os.Getenv("VRC_FNOS_CDP_URL")
	if endpoint == "" {
		t.Skip("local Chromium fixture not requested")
	}
	lib := extensionFixture(t)
	c := storeBrowserSettings{Mode: "fnos", CDPURL: endpoint, ViewURL: "https://nas.example/app/fygo-browser/browser.html"}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	first, err := lib.fnosBrowserCommand(ctx, c, map[string]any{"action": "navigate", "url": "about:blank"})
	if err != nil || first["tab"] == "" {
		t.Fatal("real CDP create/activate failed", err)
	}
	second, err := lib.fnosBrowserCommand(ctx, c, map[string]any{"action": "navigate", "url": "about:blank"})
	if err != nil || second["tab"] != first["tab"] {
		t.Fatal("real CDP attach/navigate/reuse failed", err)
	}
	third, err := lib.fnosBrowserCommand(ctx, c, map[string]any{"action": "snapshot"})
	if err != nil || third["url"] != "about:blank" {
		t.Fatal("real CDP tab lookup failed", err)
	}
}
