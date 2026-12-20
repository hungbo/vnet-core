//go:build !windows

package main

const osIsWindows = false

func osChanTenCon(biChan, mo []string) error { return nil }

func osTatDNSAnToan(tat bool) {}
