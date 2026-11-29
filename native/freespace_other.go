//go:build !linux

package main

// freeBytes：只在飞牛（Linux）上检查剩余空间；本机预览不检查。
func freeBytes(string) (uint64, bool) { return 0, false }
