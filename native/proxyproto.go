package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 代理协议（HAProxy PROXY protocol v1 / v2）：frpc 打开 transport.proxyProtocolVersion 后，
// 每个穿透进来的连接最前面先带一段「访客真实地址」，之后才是浏览器的数据。
// 这里读掉这一段，把连接的对方地址换成访客的真实地址（登录锁定、操作记录用）。
//   - 打开后必须带：没有这一段的连接直接断开。否则访客可以自己在数据前面伪造一段，冒充别的 IP；
//   - 读头放在单独的 goroutine 里（5 秒超时），慢连接不会卡住别人。

var proxyV2Sig = []byte("\r\n\r\n\x00\r\nQUIT\n")

type proxyListener struct {
	net.Listener
	conns chan net.Conn
	errs  chan error
	done  chan struct{}
	once  sync.Once
}

func newProxyListener(inner net.Listener) net.Listener {
	l := &proxyListener{Listener: inner, conns: make(chan net.Conn), errs: make(chan error, 1), done: make(chan struct{})}
	go l.loop()
	return l
}

func (l *proxyListener) loop() {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			l.errs <- err
			return
		}
		go func() {
			pc, err := readProxyHeader(c)
			if err != nil {
				c.Close()
				return
			}
			select {
			case l.conns <- pc:
			case <-l.done:
				pc.Close()
			}
		}()
	}
}

func (l *proxyListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case err := <-l.errs:
		return nil, err
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *proxyListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

// proxyConn：对方地址换成代理协议里的访客地址；已经读进缓冲的数据照样交给后面。
type proxyConn struct {
	net.Conn
	r      *bufio.Reader
	remote net.Addr
}

func (c *proxyConn) Read(p []byte) (int, error) { return c.r.Read(p) }
func (c *proxyConn) RemoteAddr() net.Addr {
	if c.remote != nil {
		return c.remote
	}
	return c.Conn.RemoteAddr()
}

func readProxyHeader(c net.Conn) (net.Conn, error) {
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	r := bufio.NewReaderSize(c, 512)
	head, err := r.Peek(12)
	if err != nil {
		if len(head) >= 6 && string(head[:6]) == "PROXY " { // v1 的头可能不到 12 字节就换行（PROXY UNKNOWN）
			err = nil
		} else {
			return nil, err
		}
	}
	pc := &proxyConn{Conn: c, r: r}
	switch {
	case bytes.Equal(head, proxyV2Sig):
		pc.remote, err = parseProxyV2(r)
	case bytes.HasPrefix(head, []byte("PROXY ")):
		pc.remote, err = parseProxyV1(r)
	default:
		return nil, errors.New("缺少代理协议头")
	}
	if err != nil {
		return nil, err
	}
	return pc, nil
}

func parseProxyV1(r *bufio.Reader) (net.Addr, error) {
	line, err := r.ReadSlice('\n')
	if err != nil || len(line) > 107 || !bytes.HasSuffix(line, []byte("\r\n")) {
		return nil, errors.New("代理协议 v1 头不对")
	}
	fields := strings.Fields(string(line))
	if len(fields) >= 2 && fields[1] == "UNKNOWN" {
		return nil, nil // 发送方自己也不知道：用连接本身的地址
	}
	if len(fields) != 6 || fields[1] != "TCP4" && fields[1] != "TCP6" {
		return nil, errors.New("代理协议 v1 头不对")
	}
	ip := net.ParseIP(fields[2])
	port, err := strconv.Atoi(fields[4])
	if ip == nil || err != nil || port < 0 || port > 65535 {
		return nil, errors.New("代理协议 v1 地址不对")
	}
	return &net.TCPAddr{IP: ip, Port: port}, nil
}

func parseProxyV2(r *bufio.Reader) (net.Addr, error) {
	var hdr [16]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	if hdr[12]>>4 != 2 {
		return nil, errors.New("代理协议 v2 版本不对")
	}
	cmd, family := hdr[12]&0x0f, hdr[13]
	size := int(binary.BigEndian.Uint16(hdr[14:16]))
	if size > 512 {
		return nil, errors.New("代理协议 v2 头太长")
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	if cmd == 0 { // LOCAL：发送方自己的健康检查，用连接本身的地址
		return nil, nil
	}
	switch family >> 4 {
	case 1: // IPv4
		if len(body) < 12 {
			return nil, errors.New("代理协议 v2 地址太短")
		}
		return &net.TCPAddr{IP: net.IP(append([]byte(nil), body[0:4]...)), Port: int(binary.BigEndian.Uint16(body[8:10]))}, nil
	case 2: // IPv6
		if len(body) < 36 {
			return nil, errors.New("代理协议 v2 地址太短")
		}
		return &net.TCPAddr{IP: net.IP(append([]byte(nil), body[0:16]...)), Port: int(binary.BigEndian.Uint16(body[32:34]))}, nil
	}
	return nil, nil // UNSPEC 等：用连接本身的地址
}
