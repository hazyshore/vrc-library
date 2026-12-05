package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Only the desktop launcher enables this additional listener. Its state is
// guarded by httpsManager.mu so it shares the existing network config file.
type desktopHTTPListener struct {
	port     int
	listener net.Listener
	server   *http.Server
	err      string
}

func (m *httpsManager) setDesktopHTTPLocked(enabled bool) error {
	h := m.desktopHTTP
	if h == nil {
		return errors.New("HTTP 共享仅适用于桌面本地素材库")
	}
	var ln net.Listener
	if enabled && h.listener == nil {
		if m.conf.Enabled && m.conf.Port == h.port {
			h.err = fmt.Sprintf("HTTPS 已配置使用 %d，请先更改 HTTPS 端口", h.port)
			return errors.New(h.err)
		}
		var err error
		ln, err = net.Listen("tcp", fmt.Sprintf(":%d", h.port))
		if err != nil {
			h.err = fmt.Sprintf("无法开启 HTTP %d，请检查端口是否被占用：%v", h.port, err)
			return errors.New(h.err)
		}
	}
	if m.conf.DesktopHTTP != enabled {
		previous := m.conf.DesktopHTTP
		m.conf.DesktopHTTP = enabled
		if err := m.saveLocked(); err != nil {
			m.conf.DesktopHTTP = previous
			if ln != nil {
				_ = ln.Close()
			}
			return fmt.Errorf("保存 HTTP 共享设置失败：%w", err)
		}
	}
	h.err = ""
	if ln != nil {
		srv := &http.Server{Handler: m.handler, ReadHeaderTimeout: 10 * time.Second}
		h.listener, h.server = ln, srv
		go func() {
			err := srv.Serve(ln)
			m.mu.Lock()
			defer m.mu.Unlock()
			if h.server == srv {
				h.listener, h.server = nil, nil
				if err != nil {
					h.err = "HTTP 共享已停止：" + err.Error()
				}
			}
		}()
	} else if !enabled && h.listener != nil {
		// Stop accepting immediately. A disable request arriving on this very
		// listener should still receive its response.
		srv := h.server
		srv.SetKeepAlivesEnabled(false)
		_ = h.listener.Close()
		h.listener, h.server = nil, nil
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(ctx); err != nil {
				_ = srv.Close()
			}
		}()
	}
	return nil
}
