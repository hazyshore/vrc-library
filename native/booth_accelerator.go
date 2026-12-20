package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

const (
	clashConfigLimit = 2 << 20
	clashNodeLimit   = 1000
)

type clashNode struct {
	Name    string         `json:"name"`
	Options map[string]any `json:"options"`
}

type boothAcceleratorConfig struct {
	Enabled      bool               `json:"enabled"`
	Node         string             `json:"node"`
	Nodes        []clashNode        `json:"nodes"`
	Subscription *clashSubscription `json:"subscription,omitempty"`
}

func (c boothAcceleratorConfig) selected() map[string]any {
	for _, node := range c.Nodes {
		if node.Name == c.Node {
			return node.Options
		}
	}
	return nil
}

type boothAcceleratorStatus struct {
	Enabled      bool              `json:"enabled"`
	Ready        bool              `json:"ready"`
	Node         string            `json:"node"`
	Nodes        []string          `json:"nodes"`
	Error        string            `json:"error,omitempty"`
	Subscription *subscriptionInfo `json:"subscription,omitempty"`
	Revision     uint64            `json:"revision"`
}

// Copy only supported static node fields. The imported document never configures
// the kernel's listeners, providers, system networking, rules, or controllers.
var clashNodeOptions = strings.Fields(`
	type server port username password uuid cipher alterId security tls sni
	servername skip-cert-verify fingerprint client-fingerprint alpn udp
	network packet-encoding flow congestion-controller udp-relay-mode
	reduce-rtt request-timeout heartbeat-interval obfs obfs-password
	up down
`)

var clashTransportOptions = map[string][]string{
	"ws-opts":      {"path", "headers", "max-early-data", "early-data-header-name", "v2ray-http-upgrade", "v2ray-http-upgrade-fast-open"},
	"grpc-opts":    {"grpc-service-name"},
	"reality-opts": {"public-key", "short-id"},
	"http-opts":    {"method", "path", "headers"},
	"h2-opts":      {"host", "path"},
}

func parseClashNodes(r io.Reader) ([]clashNode, error) {
	var source struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	decoder := yaml.NewDecoder(r)
	if err := decoder.Decode(&source); err != nil {
		return nil, errors.New("无法读取 Clash YAML，请确认文件格式和大小")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("请选择只包含一份配置的 Clash YAML")
	}
	if len(source.Proxies) > clashNodeLimit {
		return nil, fmt.Errorf("每份 Clash 配置最多导入 %d 个节点", clashNodeLimit)
	}
	names := map[string]bool{}
	var nodes []clashNode
	for _, raw := range source.Proxies {
		name, _ := raw["name"].(string)
		kind, _ := raw["type"].(string)
		switch kind {
		case "ss", "socks5", "http", "vmess", "vless", "trojan", "hysteria2", "tuic", "anytls":
		default:
			continue
		}
		server, _ := raw["server"].(string)
		port, _ := raw["port"].(int)
		if name == "" || len(name) > 512 || strings.ContainsFunc(name, unicode.IsControl) ||
			server == "" || strings.ContainsAny(server, "/@\\") || strings.ContainsFunc(server, unicode.IsSpace) ||
			port < 1 || port > 65535 {
			continue
		}
		if names[name] {
			return nil, errors.New("Clash 配置中有同名节点，请给每个节点使用不同名称")
		}
		options := map[string]any{}
		copyClashOptions(options, raw, clashNodeOptions)
		if plugin, ok := raw["plugin"].(string); kind == "ss" && ok {
			switch plugin {
			case "obfs", "v2ray-plugin", "shadow-tls":
				options["plugin"] = plugin
				if values, ok := raw["plugin-opts"].(map[string]any); ok {
					pluginOptions := map[string]any{}
					copyClashOptions(pluginOptions, values, []string{"mode", "host", "path", "headers", "tls", "skip-cert-verify", "mux", "password", "version", "fingerprint", "client-fingerprint"})
					options["plugin-opts"] = pluginOptions
				}
			default:
				continue
			}
		}
		for key, fields := range clashTransportOptions {
			if values, ok := raw[key].(map[string]any); ok {
				transport := map[string]any{}
				copyClashOptions(transport, values, fields)
				options[key] = transport
			}
		}
		names[name] = true
		nodes = append(nodes, clashNode{Name: name, Options: options})
	}
	if len(nodes) == 0 {
		return nil, errors.New("配置里没有可用节点，请导出含 proxies 节点列表的 Clash YAML")
	}
	return nodes, nil
}

func copyClashOptions(dst, src map[string]any, keys []string) {
	for _, key := range keys {
		if value, ok := src[key]; ok {
			dst[key] = value
		}
	}
}

type boothAccelerator struct {
	mu           sync.Mutex
	path         string
	engine       boothProxyEngine
	route        *proxyFallback
	network      *proxyFallback
	config       boothAcceleratorConfig
	lastURL      string
	lastErr      string
	revision     uint64
	refreshing   bool
	refreshError string
	retryAt      time.Time
}

// Toggling the accelerator leaves the existing external-proxy settings intact.
func openBoothAccelerator(ctx context.Context, path, binary, socket string, network *proxyFallback) *boothAccelerator {
	if binary == "" && socket == "" {
		return nil
	}
	var engine boothProxyEngine = &mihomoEngine{context: ctx, binary: binary}
	if socket != "" {
		engine = newRemoteMihomo(socket)
	}
	a := &boothAccelerator{path: path, engine: engine, route: &proxyFallback{direct: network.direct}, network: network}
	network.managed = a.route
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &a.config); err != nil {
			a.config = boothAcceleratorConfig{}
			a.lastErr = "无法读取已保存的加速设置，请重新导入配置"
		}
	}
	network.managedOn.Store(a.config.Enabled)
	go a.maintain(ctx)
	go a.scheduleSubscription(ctx)
	return a
}

func (a *boothAccelerator) maintain(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		if a.config.Enabled {
			if err := a.apply(ctx, a.config); err != nil {
				if a.lastURL != "" {
					a.route.set(nil)
					a.lastURL = ""
				}
				a.lastErr = err.Error()
			}
		}
		a.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (a *boothAccelerator) apply(ctx context.Context, config boothAcceleratorConfig) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var u *url.URL
	if config.Enabled {
		node := config.selected()
		if node == nil {
			return errors.New("请先导入 Clash 配置并选择节点")
		}
		var err error
		u, err = a.engine.apply(ctx, node)
		if err != nil {
			return err
		}
	}
	value := ""
	if u != nil {
		value = u.String()
	}
	hadProxy := a.lastURL != ""
	if value != a.lastURL {
		a.route.set(u)
		a.lastURL = value
	}
	if !config.Enabled && (hadProxy || a.config.Enabled) {
		_ = a.engine.stop(ctx)
	}
	a.lastErr = ""
	return nil
}

func (a *boothAccelerator) status() boothAcceleratorStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := boothAcceleratorStatus{Enabled: a.config.Enabled, Ready: a.lastURL != "" && a.lastErr == "", Node: a.config.Node, Error: a.lastErr, Nodes: []string{}}
	out.Revision = a.revision
	if sub := a.config.Subscription; sub != nil {
		info := sub.Info
		info.Error = a.refreshError
		out.Subscription = &info
	}
	for _, node := range a.config.Nodes {
		out.Nodes = append(out.Nodes, node.Name)
	}
	return out
}

// Limit simultaneous temporary Mihomo processes across all admin sessions.
var boothProbeSlots = make(chan struct{}, 3)

func (a *boothAccelerator) testNode(ctx context.Context, name string, revision uint64) (int64, error) {
	select {
	case boothProbeSlots <- struct{}{}:
		defer func() { <-boothProbeSlots }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	a.mu.Lock()
	config := a.config
	current := a.revision
	a.mu.Unlock()
	config.Node = name
	node := config.selected()
	if node == nil || current != revision {
		return 0, errors.New("节点列表已更新，请重新测速")
	}
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	return a.engine.delay(ctx, node)
}

func (a *boothAccelerator) update(ctx context.Context, action, node string, enabled bool, nodes []clashNode) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	next := a.config
	switch action {
	case "import":
		return a.replaceNodesLocked(ctx, nodes, nil)
	case "auto":
		if next.Subscription == nil {
			return errors.New("请先导入订阅链接")
		}
		sub := *next.Subscription
		sub.Info.Auto = enabled
		next.Subscription = &sub
	case "select":
		next.Node = node
		if next.selected() == nil {
			return errors.New("请选择已导入的节点")
		}
	case "enable":
		next.Enabled = enabled
	case "remove":
		next = boothAcceleratorConfig{}
	default:
		return errors.New("未知的加速设置操作")
	}
	return a.commitLocked(ctx, next, action == "remove")
}

func (a *boothAccelerator) replaceNodesLocked(ctx context.Context, nodes []clashNode, sub *clashSubscription) error {
	if len(nodes) == 0 {
		return errors.New("配置里没有可用节点")
	}
	next := a.config
	next.Nodes, next.Subscription = nodes, sub
	if next.selected() == nil {
		next.Node = nodes[0].Name
	}
	return a.commitLocked(ctx, next, true)
}

func (a *boothAccelerator) commitLocked(ctx context.Context, next boothAcceleratorConfig, nodesChanged bool) error {
	if next.Enabled {
		if err := a.apply(ctx, next); err != nil {
			return err
		}
	}
	if err := saveBoothAccelerator(a.path, next); err != nil {
		if next.Enabled {
			_ = a.apply(context.WithoutCancel(ctx), a.config)
		}
		return errors.New("无法保存 BOOTH 加速设置")
	}
	a.network.managedOn.Store(next.Enabled)
	if !next.Enabled {
		_ = a.apply(context.WithoutCancel(ctx), next)
	}
	if nodesChanged {
		a.revision++
		a.refreshError = ""
		a.retryAt = time.Time{}
	}
	a.config = next
	return nil
}

func saveBoothAccelerator(path string, config boothAcceleratorConfig) error {
	if len(config.Nodes) == 0 {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".booth-accelerator-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(config)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (lib *library) handleBoothAccelerator(w http.ResponseWriter, r *http.Request) {
	a := lib.boothAccelerator
	if a == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "此部署未启用 BOOTH 加速组件"})
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, a.status())
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var err error
	if r.URL.Query().Get("action") == "import" {
		var nodes []clashNode
		nodes, err = parseClashNodes(http.MaxBytesReader(w, r.Body, clashConfigLimit))
		if err == nil {
			err = a.update(r.Context(), "import", "", false, nodes)
		}
	} else {
		var body struct {
			Action   string `json:"action"`
			Node     string `json:"node"`
			Enabled  bool   `json:"enabled"`
			URL      string `json:"url"`
			Revision uint64 `json:"revision"`
		}
		err = json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&body)
		if err != nil {
			err = errors.New("请求格式错误")
		} else {
			switch body.Action {
			case "import":
				err = errors.New("请选择 Clash YAML 文件")
			case "subscribe", "refresh":
				err = a.fetchSubscription(r.Context(), body.Action, strings.TrimSpace(body.URL))
			case "delay":
				var ms int64
				ms, err = a.testNode(r.Context(), body.Node, body.Revision)
				if err == nil {
					writeJSON(w, http.StatusOK, map[string]int64{"ms": ms})
					return
				}
			default:
				err = a.update(r.Context(), body.Action, body.Node, body.Enabled, nil)
			}
		}
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, a.status())
}
