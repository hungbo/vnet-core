//go:build !windows

package main

import "errors"

// Đổi đường mạng chỉ có trên máy trạm Windows.
func osCoDoiGateway() bool { return false }

func osDoiGateway(string) error { return errors.New("đổi đường mạng chỉ có trên Windows") }

func osGatewayHienTai() string { return "" }
