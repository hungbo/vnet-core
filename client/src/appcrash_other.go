//go:build !windows

package main

import (
	"context"
	"errors"
)

// Nhật ký sập và mã thoát tiến trình chỉ có nghĩa trên máy trạm Windows.
func osQueryCrashEvents(context.Context) ([]byte, error) {
	return nil, errors.New("chỉ có trên Windows")
}

func osOpenProcWaiter(uint32) (procWaiter, error) { return nil, errors.New("chỉ có trên Windows") }
