// vnet-migrate chạy riêng phần internal/migrate. Bộ cài và docker-compose còn gọi nó; vnet-server tự làm việc
// này lúc khởi động.
package main

import (
	"log"

	"github.com/vnet/core/internal/config"
	"github.com/vnet/core/internal/database"
	"github.com/vnet/core/internal/migrate"
)

func main() {
	cfg := config.Load()
	if err := migrate.Run(database.Init(&cfg.Database)); err != nil {
		log.Fatalf("FAIL %v", err)
	}
	log.Println("OK   cấu trúc database đã mới nhất")
}
