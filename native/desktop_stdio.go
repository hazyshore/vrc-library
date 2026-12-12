package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
)

type desktopStart struct {
	Admin    string
	Password string
}

type desktopStartup struct {
	URL   string `json:"url,omitempty"`
	Error string `json:"error,omitempty"`
}

func readDesktopStart(in *bufio.Reader) (desktopStart, error) {
	var req desktopStart
	line, err := in.ReadSlice('\n')
	if err != nil {
		return req, err
	}
	return req, json.Unmarshal(line, &req)
}

func listenDesktopLoopback(address string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host != "127.0.0.1" {
		return nil, errors.New("桌面本地库必须监听 127.0.0.1")
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return nil, errors.New("桌面本地库的端口无效")
	}
	listener, err := net.Listen("tcp4", address)
	if err != nil && port != "0" {
		return net.Listen("tcp4", "127.0.0.1:0")
	}
	return listener, err
}

func (lib *library) bootstrapDesktopStdio(req desktopStart) error {
	if !lib.accounts.empty() {
		return nil
	}
	name := strings.TrimSpace(req.Admin)
	if err := validName(name); err != nil {
		return err
	}
	if err := validPassword(req.Password); err != nil {
		return err
	}
	return lib.saveBootstrapAdmin(name, req.Password)
}

func sendDesktopStartup(out io.Writer, result desktopStartup) error {
	return json.NewEncoder(out).Encode(result)
}
