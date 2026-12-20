package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/vnet/core/internal/config"
	"github.com/vnet/core/internal/serverupdate"
)

// runUpdater chạy ở <thư mục cài>\update\vnet-updater.exe, một bản sao của vnet-server.exe. Không mở database, không
// mở cổng: chỉ dừng dịch vụ, đổi tệp, bật lại và chờ bản mới khoẻ.
func runUpdater() {
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	root := filepath.Dir(filepath.Dir(exe))

	// Nhật ký riêng: server.log do dịch vụ giữ. Mỗi lượt cập nhật vài chục dòng nên không cần xoay vòng.
	dir := filepath.Join(root, "logs")
	if err := os.MkdirAll(dir, 0o755); err == nil {
		if f, err := os.OpenFile(filepath.Join(dir, "update.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			log.SetOutput(f)
			defer func() { _ = f.Close() }()
		}
	}

	loadServiceConfig(root)
	if err := serverupdate.NewUpdater(root, config.Load().Server.Port).Run(); err != nil {
		log.Printf("lượt cập nhật không thành: %v", err)
	}
}
