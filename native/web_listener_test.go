package main

import (
	"net"
	"testing"
)

func TestWebListenerIPv6(t *testing.T) {
	previous := deployment
	t.Cleanup(func() { deployment = previous })

	// 双栈不可用时，开启 IPv6 也应保留 Go 默认的 IPv4 回退行为。
	defaultListener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defaultIP := defaultListener.Addr().(*net.TCPAddr).IP
	defaultListener.Close()

	for _, tc := range []struct {
		name, build, pkgvar, setting string
		want                         net.IP
	}{
		{"upgrade", "fnos", "", "", net.IPv4zero},
		{"off", "fnos", "", "off", net.IPv4zero},
		{"unknown", "fnos", "", "yes", net.IPv4zero},
		{"test-default", fnosTestDeployment, "", "", net.IPv4zero},
		{"unmarked-package", "", "/var/apps/vrc-library/var", "", net.IPv4zero},
		{"on", "fnos", "", "on", defaultIP},
		{"test-on", fnosTestDeployment, "", "on", defaultIP},
		{"docker", "docker", "", "off", defaultIP},
		{"standalone", "", "", "off", defaultIP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deployment = tc.build
			t.Setenv("TRIM_PKGVAR", tc.pkgvar)
			t.Setenv("wizard_listen_ipv6", tc.setting)
			ln, err := listenWeb(":0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			if ip := ln.Addr().(*net.TCPAddr).IP; !ip.Equal(tc.want) {
				t.Fatalf("监听地址为 %s，预期 %s", ip, tc.want)
			}
		})
	}
}
