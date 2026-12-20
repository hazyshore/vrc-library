//go:build !windows

package main

func platformStoreKey(data []byte, _ bool) ([]byte, error) { return data, nil }
