//go:build linux

package main

import "syscall"

// freeBytes：所在存储空间还剩多少字节（普通用户可用的）。
func freeBytes(dir string) (uint64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return st.Bavail * uint64(st.Bsize), true
}
