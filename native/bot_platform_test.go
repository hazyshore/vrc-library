package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestBotPlatformRoutesShareOneContract(t *testing.T) {
	b := newBotTest(t)
	token := b.token("kid", "catalog:read", "share:create", "share:revoke", "spell:create")
	readOnly := b.token("kid", "catalog:read")
	itemID := b.itemID("Maya Dress")
	for _, prefix := range []string{botPrefix, legacyBotPrefix} {
		if w, _ := b.do(http.MethodGet, prefix+"info", "", ""); w.Code != 401 {
			t.Fatalf("unauthenticated %sinfo: %d", prefix, w.Code)
		}
		if w, info := b.do(http.MethodGet, prefix+"info", token, ""); w.Code != 200 ||
			info["audienceChannelPattern"] != botChannelPattern.String() {
			t.Fatalf("capability discovery on %s: %d %v", prefix, w.Code, info)
		}
		if w, _ := b.do(http.MethodGet, prefix+"items/"+itemID, token, ""); w.Code != 200 {
			t.Fatalf("detail on %s: %d", prefix, w.Code)
		}
	}
	payload := map[string]any{
		"itemId": itemID, "mode": "file", "maxBytes": 1024, "idempotencyKey": idemKey("discord-attach"),
		"audience": map[string]string{"channel": "discord", "conversation": "123456789012345678"},
	}
	body, _ := json.Marshal(payload)
	if w, _ := b.do(http.MethodPost, botPrefix+"shares", readOnly, string(body)); w.Code != 403 {
		t.Fatalf("platform labels must not grant write scopes: %d", w.Code)
	}
	w, share := b.do(http.MethodPost, botPrefix+"shares", token, string(body))
	if w.Code != 200 || share["status"] != "ready" || len(b.lib.bot.Shares) != 1 ||
		b.lib.bot.Shares[0].Audience["channel"] != "discord" {
		t.Fatalf("Discord share: %d %v", w.Code, share)
	}
	w, replay := b.do(http.MethodPost, legacyBotPrefix+"shares", token, string(body))
	if w.Code != 200 || replay["id"] != share["id"] || replay["deliveryUrl"] != share["deliveryUrl"] {
		t.Fatalf("idempotent retry across prefixes: %d %v", w.Code, replay)
	}
	delivery, err := url.Parse(share["deliveryUrl"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := b.do(http.MethodGet, delivery.Path, "", ""); w.Code != 200 || w.Body.String() != "PK-maya-dress-content" {
		t.Fatalf("ticket download: %d", w.Code)
	}
	payload["audience"] = map[string]string{"channel": "telegram", "conversation": "-1001234567890"}
	body, _ = json.Marshal(payload)
	if w, result := b.do(http.MethodPost, botPrefix+"shares", token, string(body)); w.Code != 409 || result["code"] != "idempotency_conflict" {
		t.Fatalf("different platform must not replace a prior idempotent request: %d %v", w.Code, result)
	}
	payload["idempotencyKey"] = idemKey("telegram-spell")
	body, _ = json.Marshal(payload)
	w, spell := b.do(http.MethodPost, botPrefix+"spells", token, string(body))
	if w.Code != 200 || spell["id"] == nil || len(b.lib.bot.Spells) != 1 || b.lib.bot.Spells[0].Audience["channel"] != "telegram" {
		t.Fatalf("Telegram spell response: %d", w.Code)
	}
}

func TestBotAudiencePlatformIdentifier(t *testing.T) {
	for _, platform := range []string{"qq", "discord", "telegram", "matrix", "custom_chat-2"} {
		audience, ok := cleanAudience(map[string]string{"channel": platform, "conversation": "room:测试"})
		if !ok || audience["channel"] != platform || audience["conversation"] != "room:测试" {
			t.Errorf("valid platform %q was rejected", platform)
		}
	}
	for _, platform := range []string{"", "Discord", "https://discord.com", "../qq", strings.Repeat("a", 33)} {
		if _, ok := cleanAudience(map[string]string{"channel": platform}); ok {
			t.Errorf("invalid platform %q was accepted", platform)
		}
	}
	if _, ok := cleanAudience(map[string]string{"channel": "discord", "conversation": "one\ntwo"}); ok {
		t.Error("control characters in conversation were accepted")
	}
}
