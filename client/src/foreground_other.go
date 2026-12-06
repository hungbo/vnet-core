//go:build !windows

package main

// osForegroundApp chỉ có nghĩa trên máy trạm Windows.
func osForegroundApp() (string, bool) { return "", false }

func osForegroundProcess() (uint32, string, bool) { return 0, "", false }
