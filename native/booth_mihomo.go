package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Docker shares the application's network namespace with its worker. The
// abstract Unix socket is private to that namespace and requires no volume.
const dockerMihomoSocket = "@vrc-library-booth-accelerator"
const dockerMihomoBinary = "/opt/vrc-booth/mihomo"

type boothProxyEngine interface {
	apply(context.Context, map[string]any) (*url.URL, error)
	stop(context.Context) error
}

type mihomoProcess struct {
	*exec.Cmd
	done chan struct{}
	url  *url.URL
	node []byte
}

func (p *mihomoProcess) stop() {
	_ = p.Process.Kill()
	<-p.done
}

type mihomoEngine struct {
	mu      sync.Mutex
	context context.Context
	binary  string
	current *mihomoProcess
}

func (e *mihomoEngine) apply(ctx context.Context, node map[string]any) (*url.URL, error) {
	raw, err := json.Marshal(node)
	if err != nil {
		return nil, errors.New("节点配置格式不受支持")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.current; p != nil && bytes.Equal(p.node, raw) {
		select {
		case <-p.done:
		default:
			return p.url, nil
		}
	}
	next, err := e.start(ctx, node, raw)
	if err != nil {
		return nil, err
	}
	if e.current != nil {
		e.current.stop()
	}
	e.current = next
	return next.url, nil
}

func (e *mihomoEngine) stop(context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.current != nil {
		e.current.stop()
		e.current = nil
	}
	return nil
}

func (e *mihomoEngine) start(ctx context.Context, node map[string]any, raw []byte) (*mihomoProcess, error) {
	if _, err := os.Stat(e.binary); err != nil {
		return nil, errors.New("找不到 Mihomo 加速组件，请检查安装")
	}
	dir, err := os.MkdirTemp("", "vrc-booth-*")
	if err != nil {
		return nil, errors.New("无法创建 Mihomo 运行目录")
	}
	keepDir := false
	defer func() {
		if !keepDir {
			_ = os.RemoveAll(dir)
		}
	}()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("无法分配 Mihomo 回环端口")
	}
	addr := listener.Addr().(*net.TCPAddr)
	defer listener.Close()
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return nil, errors.New("无法生成 Mihomo 本地凭据")
	}
	password := hex.EncodeToString(secret)
	// A fixed internal name avoids conflicts with built-in Mihomo policy names.
	node = maps.Clone(node)
	node["name"] = "VRC-BOOTH"
	config := map[string]any{
		"port":              addr.Port,
		"allow-lan":         false,
		"bind-address":      "127.0.0.1",
		"authentication":    []string{"vrc:" + password},
		"mode":              "rule",
		"log-level":         "silent",
		"find-process-mode": "off",
		"proxies":           []map[string]any{node},
		"rules":             []string{"MATCH,VRC-BOOTH"},
	}
	configPath := filepath.Join(dir, "config.yaml")
	data, err := json.Marshal(config)
	if err != nil || os.WriteFile(configPath, data, 0o600) != nil {
		return nil, errors.New("无法写入 Mihomo 运行配置")
	}
	proxyURL := &url.URL{Scheme: "http", Host: addr.String(), User: url.UserPassword("vrc", password)}
	if err := exec.CommandContext(ctx, e.binary, "-d", dir, "-f", configPath, "-t").Run(); err != nil {
		return nil, errors.New("Mihomo 无法读取此节点，请检查节点的协议和配置")
	}
	_ = listener.Close()
	cmd := exec.CommandContext(e.context, e.binary, "-d", dir, "-f", configPath)
	protectMihomoChild(cmd)
	if err := cmd.Start(); err != nil {
		return nil, errors.New("无法启动 Mihomo 加速组件")
	}
	keepDir = true
	p := &mihomoProcess{Cmd: cmd, done: make(chan struct{}), url: proxyURL, node: raw}
	go func() {
		_ = cmd.Wait()
		_ = os.RemoveAll(dir)
		close(p.done)
	}()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.done:
			return nil, errors.New("Mihomo 在代理端口就绪前退出")
		case <-ctx.Done():
			p.stop()
			return nil, errors.New("等待 Mihomo 代理启动超时")
		case <-ticker.C:
			conn, err := (&net.Dialer{Timeout: 100 * time.Millisecond}).DialContext(ctx, "tcp4", proxyURL.Host)
			if err == nil {
				_ = conn.Close()
				return p, nil
			}
		}
	}
}

type remoteMihomo struct {
	client *http.Client
}

func newRemoteMihomo(socket string) *remoteMihomo {
	return &remoteMihomo{client: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives: true,
	}}}
}

func (e *remoteMihomo) apply(ctx context.Context, node map[string]any) (*url.URL, error) {
	body, err := json.Marshal(node)
	if err != nil {
		return nil, errors.New("节点配置格式不受支持")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://mihomo/", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 Docker 的 Mihomo 服务，请检查加速容器是否运行")
	}
	defer resp.Body.Close()
	var result struct {
		Proxy string `json:"proxy"`
		Error string `json:"error"`
	}
	if json.NewDecoder(resp.Body).Decode(&result) != nil {
		return nil, errors.New("无法读取 Docker 的 Mihomo 状态")
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	u, err := url.Parse(result.Proxy)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User == nil || u.Port() == "" {
		return nil, errors.New("Docker 的 Mihomo 返回了无效的代理地址")
	}
	return u, nil
}

func (e *remoteMihomo) stop(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, "http://mihomo/", nil)
	if err != nil {
		return err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func serveMihomoWorker(binary, socket string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	engine := &mihomoEngine{context: ctx, binary: binary}
	defer engine.stop(context.Background())
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var node map[string]any
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, clashConfigLimit)).Decode(&node) != nil || len(node) == 0 {
				writeJSON(w, 400, map[string]string{"error": "节点配置格式不受支持"})
				return
			}
			call, stop := context.WithTimeout(r.Context(), 8*time.Second)
			defer stop()
			u, err := engine.apply(call, node)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]string{"proxy": u.String()})
		case http.MethodDelete:
			_ = engine.stop(r.Context())
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})}
	go func() {
		<-ctx.Done()
		_ = server.Close()
	}()
	err = server.Serve(listener)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
