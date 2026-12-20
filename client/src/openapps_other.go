//go:build !windows

package main

// Liệt kê ứng dụng đang hiện cửa sổ chỉ có trên máy trạm Windows.
func osListOpenApps() []openApp { return nil }

func osCungPhienKhach(uint32) bool { return false }
