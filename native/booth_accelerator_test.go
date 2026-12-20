package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClashImportUsesOnlyStaticNodes(t *testing.T) {
	nodes, err := parseClashNodes(strings.NewReader(`
mixed-port: 7890
allow-lan: true
external-controller: 0.0.0.0:9090
proxy-providers:
  remote:
    url: https://example.com/subscription
proxies:
  - name: Tokyo
    type: vless
    server: tokyo.example.com
    port: 443
    uuid: test-credential
    reality-opts:
      public-key: example
      ca: /var/private
    dialer-proxy: Other
  - name: Direct
    type: direct
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 || nodes[0].Name != "Tokyo" {
		t.Fatalf("unexpected nodes: %#v", nodes)
	}
	options := nodes[0].Options
	if options["uuid"] != "test-credential" || options["dialer-proxy"] != nil ||
		options["reality-opts"].(map[string]any)["ca"] != nil {
		t.Fatalf("unexpected node options: %#v", options)
	}
	for _, yaml := range []string{
		"proxy-providers: {provider: {type: http}}",
		"proxies: [{name: A, type: http, server: localhost, port: 8080}]\n---\nproxies: []",
		"proxies: [{name: A, type: http, server: localhost, port: 8080}, {name: A, type: http, server: localhost, port: 8081}]",
	} {
		if _, err := parseClashNodes(strings.NewReader(yaml)); err == nil {
			t.Fatalf("accepted unexpected config %q", yaml)
		}
	}
}

type testBoothEngine struct {
	node any
}

func (e *testBoothEngine) apply(_ context.Context, config map[string]any) (*url.URL, error) {
	if config["server"] == "bad.example.com" {
		return nil, errors.New("cannot start node")
	}
	e.node = config["server"]
	return url.Parse("http://vrc:private@127.0.0.1:12345")
}

func (e *testBoothEngine) stop(context.Context) error {
	e.node = nil
	return nil
}

func (e *testBoothEngine) delay(context.Context, map[string]any) (int64, error) {
	return 42, nil
}

func TestBoothAcceleratorPreservesExternalProxyAndWorkingNode(t *testing.T) {
	network := &proxyFallback{direct: newDirectTransport()}
	route := &proxyFallback{direct: network.direct}
	network.managed = route
	engine := &testBoothEngine{}
	a := &boothAccelerator{path: filepath.Join(t.TempDir(), "booth-accelerator.json"), route: route, network: network, engine: engine}
	external, _ := parseProxyURL("http://example.com:7890")
	network.set(external)
	booth, _ := http.NewRequest("GET", "https://accounts.booth.pm/dashboard", nil)
	other, _ := http.NewRequest("GET", "https://booth.pm.example.com", nil)
	nodes := []clashNode{
		{"Tokyo", map[string]any{"server": "tokyo.example.com"}},
		{"Broken", map[string]any{"server": "bad.example.com"}},
	}
	ctx := context.Background()
	if err := a.update(ctx, "import", "", false, nodes); err != nil {
		t.Fatal(err)
	}
	if engine.node != nil || network.forRequest(booth) != network {
		t.Fatal("import enabled the proxy")
	}
	if err := a.update(ctx, "enable", "", true, nil); err != nil {
		t.Fatal(err)
	}
	if network.forRequest(booth) != route || network.forRequest(other) != network || engine.node != "tokyo.example.com" {
		t.Fatal("managed proxy was not scoped to BOOTH")
	}
	if err := a.update(ctx, "select", "Broken", false, nil); err == nil {
		t.Fatal("invalid node was applied")
	}
	data, err := os.ReadFile(a.path)
	if err != nil {
		t.Fatal(err)
	}
	var saved boothAcceleratorConfig
	if err := json.Unmarshal(data, &saved); err != nil || saved.Node != "Tokyo" || !saved.Enabled {
		t.Fatalf("failed switch changed persisted config: %s", data)
	}
	if a.status().Node != "Tokyo" || engine.node != "tokyo.example.com" {
		t.Fatal("failed switch changed the active node")
	}
	if err := a.update(ctx, "remove", "", false, nil); err != nil || engine.node != nil || network.forRequest(booth) != network {
		t.Fatal("removing the config did not restore the external proxy")
	}
	if _, savedExternal := network.transport(); savedExternal != external {
		t.Fatal("external proxy settings changed")
	}
	if _, err := os.Stat(a.path); !os.IsNotExist(err) {
		t.Fatal("imported node credentials remain on disk")
	}
}
