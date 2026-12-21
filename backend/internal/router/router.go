package router

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"github.com/vnet/core/internal/config"
	"github.com/vnet/core/internal/handler"
	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/middleware"
	"github.com/vnet/core/internal/service"
	"github.com/vnet/core/pkg/jwt"
	"github.com/vnet/core/pkg/response"
	"gorm.io/gorm"
)

// RegisterAdminUI serves the embedded admin build. The SPA uses HTML5 history
// routing, so any unmatched path that is not an API call falls back to
// index.html and lets the client router resolve it.
func RegisterAdminUI(r *gin.Engine, assets fs.FS) {
	if assets == nil {
		return
	}

	fileServer := http.FileServer(http.FS(assets))

	r.NoRoute(func(c *gin.Context) {
		p := c.Request.URL.Path

		// API, uploads and docs must keep returning their own errors instead of
		// being swallowed by the SPA fallback.
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/uploads/") || strings.HasPrefix(p, "/swagger/") || strings.HasPrefix(p, "/seed/") {
			response.NotFound(c, "endpoint not found")
			return
		}

		if f, err := assets.Open(strings.TrimPrefix(p, "/")); err == nil {
			f.Close()
			fileServer.ServeHTTP(c.Writer, c.Request)
			return
		}

		// Tệp build của bản cũ, trang còn mở từ trước khi cập nhật vẫn hỏi tới. Trả
		// index.html kèm 200 thì trình duyệt nhận HTML thay cho JS.
		if strings.HasPrefix(p, "/assets/") {
			response.NotFound(c, "file not found")
			return
		}

		index, err := assets.Open("index.html")
		if err != nil {
			response.NotFound(c, "admin UI not available")
			return
		}
		defer index.Close()

		data, err := io.ReadAll(index)
		if err != nil {
			response.InternalError(c, "failed to read admin UI", err)
			return
		}
		// index.html trỏ tới tệp build theo mã băm: dùng lại bản cũ là hỏi tệp không còn.
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
}

func Register(r *gin.Engine, db *gorm.DB, jwtManager *jwt.Manager, wsHub *hub.Hub, cfg *config.Config) *handler.Handlers {
	h := handler.NewHandlers(db, jwtManager, wsHub, cfg)

	uploadsDir := cfg.Server.UploadDir
	if _, err := os.Stat(uploadsDir); os.IsNotExist(err) {
		os.MkdirAll(uploadsDir, 0755)
	}
	r.Static("/uploads", uploadsDir)

	// Webseed cho các quán tải game (BEP19), chỉ bật ở master.
	if cfg.Game.Role == config.GameRoleMaster {
		r.GET("/seed/:token/*filepath", h.Game.Seed(cfg.Game.Root))
		r.HEAD("/seed/:token/*filepath", h.Game.Seed(cfg.Game.Root))
	}

	// The API explorer documents every endpoint; it stays off in production.
	if cfg.Server.Mode != config.ModeRelease {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	api := r.Group("/api")
	// Phản hồi API không bao giờ được tầng trung gian dùng lại: thiếu header này
	// thì danh sách vừa đổi vẫn có thể trả về bản cũ.
	api.Use(middleware.NoCache())
	// Mọi yêu cầu ghi thành công báo trang quản trị "<chủ đề>:changed" để trang
	// đang mở tự tải lại (admin: hooks/common/realtime.ts).
	api.Use(middleware.DataChanged(func(topic string, ev middleware.ChangeEvent) {
		wsHub.Changed(topic, ev)
	}))
	{
		api.GET("/health", func(c *gin.Context) {
			// Server sống mà database chết vẫn là hỏng. Trước đây luôn trả "ok",
			// nên bộ cài và Docker healthcheck báo khoẻ trong khi mọi API đều 500.
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			sqlDB, err := db.DB()
			if err == nil {
				err = sqlDB.PingContext(ctx)
			}
			if err != nil {
				_ = c.Error(err)
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"code":    http.StatusServiceUnavailable,
					"message": "database unavailable",
					"data":    gin.H{"status": "db_down"},
				})
				return
			}
			// version và schema: lượt tự cập nhật phải biết ai đang trả lời. Chỉ hỏi "có sống không" thì bản cũ còn
			// chạy cũng qua.
			schema := "ok"
			if service.SchemaError != "" {
				schema = "error"
			}
			c.JSON(200, gin.H{
				"code":    0,
				"message": "success",
				"data":    gin.H{"status": "ok", "version": service.CoreVersion, "schema": schema},
			})
		})

		route := api.Group("/route")
		{
			route.GET("/getConstantRoutes", h.Route.GetConstantRoutes)
		}

		auth := api.Group("/auth")
		{
			auth.POST("/login", h.Auth.Login)
			auth.POST("/login/totp", h.Auth.LoginTOTP)
			auth.POST("/refresh", h.Auth.Refresh)
			auth.POST("/member-login", h.Auth.MemberLogin)
			// Một ô đăng nhập duy nhất cho máy trạm: tên tài khoản quyết định
			// nhân viên hay hội viên. Hai route trên vẫn giữ cho trang quản trị
			// và cho những máy trạm bản cũ chưa cập nhật.
			auth.POST("/client-login", h.Auth.ClientLogin)
		}

		// Ba route máy trạm gọi mà không có tài khoản người dùng. Tất cả đều
		// nhận diện bằng mã máy trong URL (khoá máy trạm đã bỏ).
		api.POST("/machines/by-code/:code/heartbeat", h.Machine.HeartbeatByCode)
		api.GET("/machines/by-code/:code/blocklist", h.WebsiteBlock.EffectiveForMachine)
		api.POST("/machines/by-code/:code/blocklist/violations", h.WebsiteBlock.ReportViolation)
		api.POST("/machines/by-code/:code/web-history", h.WebHistory.ReportFromMachine)
		api.GET("/machines/by-code/:code/app-update", h.AppUpdate.Latest)
		// Nạp tiền, mua combo bằng QR ở màn hình khoá (chưa đăng nhập): nhận diện bằng
		// mã máy + IP máy, mã QR thì thêm chuỗi bí mật chỉ máy xin giữ (qr_kiosk.go).
		api.GET("/kiosk/qr-options", h.QRPay.KioskOptions)
		api.POST("/kiosk/qr", h.QRPay.KioskCreate)
		api.GET("/kiosk/qr/:id", h.QRPay.KioskStatus)
		api.POST("/kiosk/qr/:id/cancel", h.QRPay.KioskCancel)

		// Catalog game cho các quán: khoá dùng chung GAME_CATALOG_KEY, kiểm trong handler.
		if cfg.Game.Role == config.GameRoleMaster {
			api.GET("/game-catalog", h.Game.Catalog)
			api.GET("/game-catalog/:name/torrent", h.Game.Torrent)
		}
		// Máy trạm báo kết quả lệnh giám sát về: ảnh chụp và danh sách tiến
		// trình. Đường lên bằng HTTP chứ không WebSocket vì readPump của hub
		// giới hạn 4 KB, còn ảnh cỡ vài trăm KB.
		api.POST("/machines/by-code/:code/screenshot", h.Machine.ReportScreenshot)
		api.POST("/machines/by-code/:code/processes", h.Machine.ReportProcesses)
		// Lỗi của máy trạm (crash lần chạy trước, lỗi giao diện, không mở được game):
		// nhật ký trên ổ C: mất mỗi lần boot lại, nên phải gửi về đây mới còn.
		api.POST("/machines/by-code/:code/errors", h.ErrorReport.ReportFromMachine)

		// WebSocket nằm NGOÀI nhóm protected: nó nhận thêm một cách vào thứ hai —
		// khoá riêng của máy trạm — để tiến trình nền giữ được kết nối kể cả khi
		// không có ai đăng nhập trên máy đó.
		api.GET("/ws/client",
			middleware.AuthOrAgent(jwtManager),
			wsHub.HandleWS)

		protected := api.Group("")
		protected.Use(middleware.AuthRequired(jwtManager))
		// Quyền đọc lại từ database ở mỗi yêu cầu, không tin danh sách chép vào
		// token lúc đăng nhập: sửa vai trò là có hiệu lực ngay.
		protected.Use(middleware.LivePermissions(service.NewAuthService(db, jwtManager, nil).CurrentPermissions))
		// Mọi thao tác thay đổi dữ liệu của nhân viên vào nhật ký hoạt động, kèm
		// người làm và IP — ghi ở MỘT chỗ thay vì trông vào từng service.
		staffAudit := service.NewAuditService(db)
		protected.Use(middleware.StaffActionLog(func(a middleware.StaffAction) {
			ghiThaoTacNhanVien(staffAudit, wsHub, a)
		}))
		{
			protected.POST("/upload", middleware.StaffOnly(), middleware.PermissionRequired("upload.file"), h.Upload.Upload)
			protected.GET("/upload/limits", middleware.StaffOnly(), middleware.PermissionRequired("upload.file"), h.Upload.Limits)
			protectedRoute := protected.Group("/route")
			{
				protectedRoute.GET("/getUserRoutes", middleware.StaffOnly(), h.Route.GetUserRoutes)
			}
			protectedAuth := protected.Group("/auth")
			{
				protectedAuth.GET("/me", h.Auth.Me)
				protectedAuth.PUT("/change-password", h.Auth.ChangePassword)
				protectedAuth.GET("/permissions", middleware.StaffOnly(), h.Auth.GetPermissions)
				protectedAuth.GET("/2fa", middleware.StaffOnly(), h.Auth.TwoFactorStatus)
				protectedAuth.POST("/2fa/setup", middleware.StaffOnly(), h.Auth.TwoFactorSetup)
				protectedAuth.POST("/2fa/enable", middleware.StaffOnly(), h.Auth.TwoFactorEnable)
				protectedAuth.POST("/2fa/disable", middleware.StaffOnly(), h.Auth.TwoFactorDisable)
			}

			members := protected.Group("/members")
			{
				members.GET("", middleware.StaffOnly(), middleware.PermissionRequired("members.view"), h.Member.List)
				members.POST("/refresh-tiers", middleware.StaffOnly(), middleware.PermissionRequired("members.refresh_tiers"), h.Member.RefreshTiers)
				members.POST("", middleware.StaffOnly(), middleware.PermissionRequired("members.create"), h.Member.Create)
				members.PUT("/:id", middleware.StaffOnly(), middleware.PermissionRequired("members.update"), h.Member.Update)
				members.DELETE("/:id", middleware.StaffOnly(), middleware.PermissionRequired("members.delete"), h.Member.Delete)
				members.POST("/:id/reset-password", middleware.StaffOnly(), middleware.PermissionRequired("members.reset_password"), h.Member.ResetPassword)
				members.POST("/:id/unlock-login", middleware.StaffOnly(), middleware.PermissionRequired("members.update"), h.Auth.UnlockMember)
				members.POST("/:id/topup", middleware.StaffOnly(), middleware.PermissionRequired("members.topup"), h.Member.Topup)
				members.POST("/:id/refund", middleware.StaffOnly(), middleware.PermissionRequired("members.refund"), h.Member.Refund)

				// The desktop client reads the signed-in member's own profile,
				// balance history and sessions through these.
				members.GET("/:id", middleware.SelfOrStaff("id"), h.Member.GetByID)
				members.GET("/:id/transactions", middleware.SelfOrStaff("id"), h.Member.GetTransactions)
				members.GET("/:id/sessions", middleware.SelfOrStaff("id"), h.Member.GetSessions)
				members.GET("/:id/combos", middleware.SelfOrStaff("id"), h.Member.GetCombos)
				members.GET("/:id/orders", middleware.SelfOrStaff("id"), h.Order.ListByMember)
			}

			memberGroups := protected.Group("/member-groups", middleware.StaffOnly())
			{
				memberGroups.GET("", middleware.PermissionRequired("member_groups.view"), h.Member.ListGroups)
				memberGroups.POST("", middleware.PermissionRequired("member_groups.create"), h.Member.CreateGroup)
				memberGroups.PUT("/:id", middleware.PermissionRequired("member_groups.update"), h.Member.UpdateGroup)
				memberGroups.DELETE("/:id", middleware.PermissionRequired("member_groups.delete"), h.Member.DeleteGroup)
			}

			machines := protected.Group("/machines")
			{
				machines.GET("/by-code/:code", h.Machine.GetByCode)

				machines.GET("", middleware.StaffOnly(), middleware.PermissionRequired("machines.view"), h.Machine.List)
				machines.GET("/open-orders", middleware.StaffOnly(), middleware.PermissionRequired("machines.view"), h.Machine.OpenOrders)
				machines.GET("/:id", middleware.StaffOnly(), middleware.PermissionRequired("machines.view"), h.Machine.GetByID)
				machines.POST("", middleware.StaffOnly(), middleware.PermissionRequired("machines.create"), h.Machine.Create)
				machines.POST("/batch", middleware.StaffOnly(), middleware.PermissionRequired("machines.create"), h.Machine.BatchCreate)
				machines.PUT("/:id", middleware.StaffOnly(), middleware.PermissionRequired("machines.update"), h.Machine.Update)
				machines.DELETE("/:id", middleware.StaffOnly(), middleware.PermissionRequired("machines.delete"), h.Machine.Delete)
				machines.POST("/:id/heartbeat", middleware.StaffOnly(), middleware.PermissionRequired("machines.update"), h.Machine.Heartbeat)
				machines.GET("/:id/hardware", middleware.StaffOnly(), middleware.PermissionRequired("machines.view"), h.Machine.GetHardware)
				machines.GET("/:id/open-orders", middleware.StaffOnly(), middleware.PermissionRequired("orders.view"), h.Order.ListOpenByMachine)
				machines.POST("/:id/remote/:action", middleware.StaffOnly(), middleware.PermissionRequired("machines.remote"), h.Machine.RemoteAction)
				machines.POST("/:id/wake", middleware.StaffOnly(), middleware.PermissionRequired("machines.remote"), h.Machine.Wake)
				machines.GET("/:id/remote-desktop", middleware.StaffOnly(), middleware.PermissionRequired("machines.remote_desktop"), h.Machine.RemoteDesktop)
				machines.GET("/:id/remote-desktop/ws", middleware.StaffOnly(), middleware.PermissionRequired("machines.remote_desktop"), h.Machine.RemoteDesktopWS)
			}

			// Boot / bảo mật và nhật ký thay đổi phần cứng của máy trạm.
			machineHardware := protected.Group("/machine-hardware", middleware.StaffOnly())
			{
				machineHardware.GET("/overview", middleware.PermissionRequired("machines.view"), h.Machine.HardwareOverview)
				machineHardware.GET("/activity", middleware.PermissionRequired("machines.view"), h.Machine.MachineActivity)
				machineHardware.GET("/changes", middleware.PermissionRequired("machines.view"), h.Machine.ListHardwareChanges)
				machineHardware.POST("/changes/ack", middleware.PermissionRequired("machines.update"), h.Machine.AckHardwareChanges)
			}

			// Windows key theo máy. Key chỉ ra khỏi API qua /reveal, có quyền riêng và có nhật ký.
			windowsKeys := protected.Group("/windows-keys", middleware.StaffOnly())
			{
				windowsKeys.GET("", middleware.PermissionRequired("windows_keys.view"), h.WindowsKey.List)
				windowsKeys.GET("/summary", middleware.PermissionRequired("windows_keys.view"), h.WindowsKey.Summary)
				windowsKeys.POST("/import", middleware.PermissionRequired("windows_keys.manage"), h.WindowsKey.Import)
				windowsKeys.PUT("/:machine_id", middleware.PermissionRequired("windows_keys.manage"), h.WindowsKey.Set)
				windowsKeys.DELETE("/:machine_id", middleware.PermissionRequired("windows_keys.manage"), h.WindowsKey.Delete)
				windowsKeys.GET("/:machine_id/reveal", middleware.PermissionRequired("windows_keys.reveal"), h.WindowsKey.Reveal)
			}

			machineGroups := protected.Group("/machine-groups", middleware.StaffOnly())
			{
				machineGroups.GET("", middleware.PermissionRequired("machine_groups.view"), h.Machine.ListGroups)
				machineGroups.POST("", middleware.PermissionRequired("machine_groups.create"), h.Machine.CreateGroup)
				machineGroups.PUT("/:id", middleware.PermissionRequired("machine_groups.update"), h.Machine.UpdateGroup)
				machineGroups.DELETE("/:id", middleware.PermissionRequired("machine_groups.delete"), h.Machine.DeleteGroup)
			}

			machineAssets := protected.Group("/machine-assets", middleware.StaffOnly())
			{
				machineAssets.GET("", middleware.PermissionRequired("machine_assets.view"), h.Machine.ListAssets)
				machineAssets.POST("", middleware.PermissionRequired("machine_assets.create"), h.Machine.CreateAsset)
				machineAssets.PUT("/:id", middleware.PermissionRequired("machine_assets.update"), h.Machine.UpdateAsset)
				machineAssets.DELETE("/:id", middleware.PermissionRequired("machine_assets.delete"), h.Machine.DeleteAsset)
			}

			// Cho thuê gear. Thu tiền đi qua /orders/:id/pay như mọi đơn khác (orders.pay).
			gear := protected.Group("/gear", middleware.StaffOnly())
			{
				gear.GET("/types", middleware.PermissionRequired("gear.view"), h.Gear.ListTypes)
				gear.POST("/types", middleware.PermissionRequired("gear.manage"), h.Gear.CreateType)
				gear.PUT("/types/:id", middleware.PermissionRequired("gear.manage"), h.Gear.UpdateType)
				gear.DELETE("/types/:id", middleware.PermissionRequired("gear.manage"), h.Gear.DeleteType)
				gear.GET("/items", middleware.PermissionRequired("gear.view"), h.Gear.ListItems)
				gear.POST("/items", middleware.PermissionRequired("gear.manage"), h.Gear.CreateItems)
				gear.PUT("/items/:id", middleware.PermissionRequired("gear.manage"), h.Gear.UpdateItem)
				gear.DELETE("/items/:id", middleware.PermissionRequired("gear.manage"), h.Gear.DeleteItem)
				gear.GET("/rentals", middleware.PermissionRequired("gear.view"), h.Gear.ListRentals)
				gear.GET("/rentals/:id", middleware.PermissionRequired("gear.view"), h.Gear.GetRental)
				gear.POST("/rentals", middleware.PermissionRequired("gear.rent"), h.Gear.Handover)
				gear.POST("/rentals/:id/return", middleware.PermissionRequired("gear.rent"), h.Gear.Return)
				gear.POST("/rentals/:id/cancel", middleware.PermissionRequired("gear.rent"), h.Gear.Cancel)
			}

			sessions := protected.Group("/sessions")
			{
				sessions.GET("/me", h.Session.GetMySession)
				// Hội viên tự trả máy khi bấm Đăng xuất trên máy trạm. Không có
				// đường này thì đăng xuất chỉ xoá token cục bộ và phiên vẫn trừ tiền.
				sessions.POST("/me/end", h.Session.EndMySession)

				sessions.GET("", middleware.StaffOnly(), middleware.PermissionRequired("sessions.view"), h.Session.List)
				sessions.GET("/active", middleware.StaffOnly(), middleware.PermissionRequired("sessions.view"), h.Session.ListActive)
				sessions.POST("/start", middleware.StaffOnly(), middleware.PermissionRequired("sessions.start"), h.Session.Start)
				sessions.POST("/:id/end", middleware.StaffOnly(), middleware.PermissionRequired("sessions.end"), h.Session.End)
				sessions.GET("/:id", middleware.StaffOnly(), middleware.PermissionRequired("sessions.view"), h.Session.Get)
				sessions.DELETE("/:id", middleware.StaffOnly(), middleware.PermissionRequired("sessions.delete"), h.Session.Delete)
				sessions.POST("/:id/switch-machine", middleware.StaffOnly(), middleware.PermissionRequired("sessions.switch"), h.Session.SwitchMachine)
				sessions.GET("/calculate-cost", middleware.StaffOnly(), middleware.PermissionRequired("sessions.view"), h.Session.CalculateCost)
			}

			combos := protected.Group("/combos", middleware.StaffOnly())
			{
				combos.GET("", middleware.PermissionRequired("combos.view"), h.Combo.List)
				combos.GET("/:id", middleware.PermissionRequired("combos.view"), h.Combo.GetByID)
				combos.POST("", middleware.PermissionRequired("combos.create"), h.Combo.Create)
				combos.PUT("/:id", middleware.PermissionRequired("combos.update"), h.Combo.Update)
				combos.DELETE("/:id", middleware.PermissionRequired("combos.delete"), h.Combo.Delete)
				combos.POST("/:id/purchase", middleware.PermissionRequired("combos.sell"), h.Combo.Purchase)
				combos.POST("/:id/activate", middleware.PermissionRequired("combos.sell"), h.Combo.Activate)
				combos.POST("/:id/print", middleware.PermissionRequired("combos.sell"), h.Receipt.PrintComboReceipt)
			}

			bookings := protected.Group("/bookings", middleware.StaffOnly())
			{
				bookings.GET("", middleware.PermissionRequired("bookings.view"), h.Booking.List)
				bookings.GET("/:id", middleware.PermissionRequired("bookings.view"), h.Booking.GetByID)
				bookings.POST("", middleware.PermissionRequired("bookings.create"), h.Booking.Create)
				bookings.PUT("/:id", middleware.PermissionRequired("bookings.update"), h.Booking.Update)
				bookings.DELETE("/:id", middleware.PermissionRequired("bookings.delete"), h.Booking.Delete)
				bookings.POST("/:id/check-in", middleware.PermissionRequired("bookings.checkin"), h.Booking.CheckIn)
				bookings.POST("/:id/cancel", middleware.PermissionRequired("bookings.update"), h.Booking.Cancel)
				bookings.POST("/:id/no-show", middleware.PermissionRequired("bookings.update"), h.Booking.NoShow)
			}

			promotions := protected.Group("/promotions", middleware.StaffOnly())
			{
				promotions.GET("", middleware.PermissionRequired("promotions.view"), h.Promotion.List)
				promotions.GET("/:id", middleware.PermissionRequired("promotions.view"), h.Promotion.GetByID)
				promotions.POST("", middleware.PermissionRequired("promotions.create"), h.Promotion.Create)
				promotions.PUT("/:id", middleware.PermissionRequired("promotions.update"), h.Promotion.Update)
				promotions.DELETE("/:id", middleware.PermissionRequired("promotions.delete"), h.Promotion.Delete)
			}

			luckySpin := protected.Group("/lucky-spin", middleware.StaffOnly())
			{
				luckySpin.GET("/rewards", middleware.PermissionRequired("lucky_spin.view"), h.Promotion.GetLuckySpinRewards)
				luckySpin.POST("/rewards", middleware.PermissionRequired("lucky_spin.create"), h.Promotion.CreateLuckySpinReward)
				luckySpin.PUT("/rewards/:id", middleware.PermissionRequired("lucky_spin.update"), h.Promotion.UpdateLuckySpinReward)
				luckySpin.DELETE("/rewards/:id", middleware.PermissionRequired("lucky_spin.delete"), h.Promotion.DeleteLuckySpinReward)
				luckySpin.POST("/spin", middleware.PermissionRequired("lucky_spin.spin"), h.Promotion.Spin)
				luckySpin.POST("/simulate", middleware.PermissionRequired("lucky_spin.view"), h.Promotion.SimulateSpin)
			}

			curfew := protected.Group("/curfew", middleware.StaffOnly())
			{
				curfew.GET("", middleware.PermissionRequired("curfew.view"), h.Curfew.List)
				curfew.GET("/:id", middleware.PermissionRequired("curfew.view"), h.Curfew.GetByID)
				curfew.POST("", middleware.PermissionRequired("curfew.create"), h.Curfew.Create)
				curfew.PUT("/:id", middleware.PermissionRequired("curfew.update"), h.Curfew.Update)
				curfew.DELETE("/:id", middleware.PermissionRequired("curfew.delete"), h.Curfew.Delete)
				curfew.POST("/override", middleware.PermissionRequired("curfew.override"), h.Curfew.Override)
			}

			categories := protected.Group("/categories")
			{
				categories.GET("", h.Category.List)
				categories.GET("/:id", h.Category.GetByID)

				categories.POST("", middleware.StaffOnly(), middleware.PermissionRequired("categories.create"), h.Category.Create)
				categories.PUT("/:id", middleware.StaffOnly(), middleware.PermissionRequired("categories.update"), h.Category.Update)
				categories.DELETE("/:id", middleware.StaffOnly(), middleware.PermissionRequired("categories.delete"), h.Category.Delete)
			}

			products := protected.Group("/products")
			{
				products.GET("", h.Product.List)
				products.GET("/:id", h.Product.GetByID)

				products.POST("", middleware.StaffOnly(), middleware.PermissionRequired("products.create"), h.Product.Create)
				products.PUT("/:id", middleware.StaffOnly(), middleware.PermissionRequired("products.update"), h.Product.Update)
				products.DELETE("/:id", middleware.StaffOnly(), middleware.PermissionRequired("products.delete"), h.Product.Delete)
				products.GET("/:id/ingredients", middleware.StaffOnly(), middleware.PermissionRequired("products.view"), h.Inventory.ListProductIngredients)
				products.POST("/:id/ingredients", middleware.StaffOnly(), middleware.PermissionRequired("products.ingredients"), h.Inventory.CreateProductIngredient)
				products.PUT("/:id/ingredients/:ingredientId", middleware.StaffOnly(), middleware.PermissionRequired("products.ingredients"), h.Inventory.UpdateProductIngredient)
				products.DELETE("/:id/ingredients/:ingredientId", middleware.StaffOnly(), middleware.PermissionRequired("products.ingredients"), h.Inventory.DeleteProductIngredient)
			}

			orders := protected.Group("/orders")
			{
				orders.POST("", h.Order.Create)
				orders.POST("/topup-request", h.Order.CreateTopup)

				orders.GET("", middleware.StaffOnly(), middleware.PermissionRequired("orders.view"), h.Order.List)
				orders.GET("/:id", middleware.StaffOnly(), middleware.PermissionRequired("orders.view"), h.Order.GetByID)
				orders.PUT("/:id", middleware.StaffOnly(), middleware.PermissionRequired("orders.update"), h.Order.Update)
				orders.DELETE("/batch-delete", middleware.StaffOnly(), middleware.PermissionRequired("orders.delete"), h.Order.BatchDelete)
				orders.DELETE("/:id", middleware.StaffOnly(), middleware.PermissionRequired("orders.delete"), h.Order.Delete)
				// Một API, ba việc: xác nhận (orders.confirm), huỷ (orders.cancel), hoàn
				// thành đơn món = thu tiền (orders.pay). Handler kiểm đúng mã theo đơn.
				orders.POST("/:id/status", middleware.StaffOnly(), middleware.AnyPermissionRequired("orders.confirm", "orders.cancel", "orders.pay"), h.Order.UpdateStatus)
				orders.POST("/:id/split", middleware.StaffOnly(), middleware.PermissionRequired("orders.split"), h.Order.Split)
				orders.POST("/:id/items/:itemId/status", middleware.StaffOnly(), middleware.PermissionRequired("orders.confirm"), h.Order.UpdateItemStatus)
				orders.POST("/:id/pay", middleware.StaffOnly(), middleware.PermissionRequired("orders.pay"), h.Order.Pay)
				// In hoá đơn và phiếu chế biến. StaffOnly: hội viên không được
				// bắt máy in ở quầy nhả giấy.
				orders.POST("/:id/print", middleware.StaffOnly(), middleware.PermissionRequired("orders.print"), h.Receipt.PrintReceipt)
				orders.POST("/:id/print-stations", middleware.StaffOnly(), middleware.PermissionRequired("orders.print"), h.Receipt.PrintStations)
				orders.GET("/:id/receipt-preview", middleware.StaffOnly(), middleware.PermissionRequired("orders.print"), h.Receipt.PreviewReceipt)
			}

			// Điểm danh: hội viên tự làm được từ máy trạm; handler ép member_id
			// về chính người gọi nên không điểm danh hộ người khác được.
			games := protected.Group("/games", middleware.StaffOnly())
			{
				games.GET("/info", middleware.PermissionRequired("games.view"), h.Game.Info)
				games.GET("", middleware.PermissionRequired("games.view"), h.Game.List)
				games.POST("", middleware.PermissionRequired("games.create"), h.Game.Create)
				games.POST("/local", middleware.PermissionRequired("games.create"), h.Game.CreateLocal)
				games.GET("/local/browse", middleware.PermissionRequired("games.create"), h.Game.LocalBrowse)
				games.GET("/local/launchers", middleware.PermissionRequired("games.create"), h.Game.LocalLaunchers)
				games.GET("/drives", middleware.PermissionRequired("games.view"), h.Game.Drives)
				games.PUT("/:id", middleware.PermissionRequired("games.update"), h.Game.Update)
				games.PUT("/:id/custom", middleware.PermissionRequired("games.update"), h.Game.UpdateCustom)
				games.DELETE("/:id", middleware.PermissionRequired("games.delete"), h.Game.Delete)
				games.PUT("/hub", middleware.PermissionRequired("games.hub"), h.Game.SetHub)
				games.DELETE("/hub", middleware.PermissionRequired("games.hub"), h.Game.ClearHub)
				games.POST("/:id/publish", middleware.PermissionRequired("games.update"), h.Game.Publish)
				games.POST("/:id/sync", middleware.PermissionRequired("games.update"), h.Game.Sync)
				games.POST("/:id/pause", middleware.PermissionRequired("games.update"), h.Game.Pause)
				games.POST("/:id/reset-launches", middleware.PermissionRequired("games.update"), h.Game.ResetLaunches)
				games.POST("/reset-launches", middleware.PermissionRequired("games.update"), h.Game.ResetLaunches)
				// Danh mục Hub ở quán: xem cả danh mục, chọn game, tải hàng loạt, hàng đợi và trần băng thông.
				games.GET("/hub-catalog", middleware.PermissionRequired("games.view"), h.Game.HubCatalog)
				games.PUT("/hub-selection", middleware.PermissionRequired("games.update"), h.Game.SelectHubGames)
				games.POST("/hub-download", middleware.PermissionRequired("games.update"), h.Game.DownloadHubGame)
				games.POST("/bulk-sync", middleware.PermissionRequired("games.update"), h.Game.BulkSync)
				games.GET("/queue", middleware.PermissionRequired("games.view"), h.Game.Queue)
				games.GET("/limits", middleware.PermissionRequired("games.view"), h.Game.GetLimits)
				games.PUT("/limits", middleware.PermissionRequired("games.update"), h.Game.SetLimits)
			}
			// Menu game của máy trạm: chỉ cần đăng nhập, hội viên cũng gọi được
			// (giống /products). Nằm ngoài nhóm /games vì nhóm đó là StaffOnly.
			protected.GET("/game-menu", h.Game.Menu)
			protected.GET("/game-menu/version", h.Game.MenuVersion)
			protected.POST("/game-menu/launch", h.Game.Launch)

			appUpdates := protected.Group("/app-updates", middleware.StaffOnly())
			{
				appUpdates.GET("", middleware.PermissionRequired("app_updates.view"), h.AppUpdate.List)
				appUpdates.POST("", middleware.PermissionRequired("app_updates.create"), h.AppUpdate.Create)
				appUpdates.PUT("/:id/active", middleware.PermissionRequired("app_updates.update"), h.AppUpdate.SetActive)
				appUpdates.DELETE("/:id", middleware.PermissionRequired("app_updates.delete"), h.AppUpdate.Delete)
			}

			websiteRules := protected.Group("/website-rules", middleware.StaffOnly())
			{
				websiteRules.GET("", middleware.PermissionRequired("website_rules.view"), h.WebsiteBlock.ListRules)
				websiteRules.GET("/:id", middleware.PermissionRequired("website_rules.view"), h.WebsiteBlock.GetRule)
				websiteRules.POST("", middleware.PermissionRequired("website_rules.create"), h.WebsiteBlock.CreateRule)
				websiteRules.PUT("/:id", middleware.PermissionRequired("website_rules.update"), h.WebsiteBlock.UpdateRule)
				websiteRules.DELETE("/:id", middleware.PermissionRequired("website_rules.delete"), h.WebsiteBlock.DeleteRule)
				websiteRules.PUT("/:id/schedules", middleware.PermissionRequired("website_rules.update"), h.WebsiteBlock.SetSchedules)
				websiteRules.PUT("/:id/groups", middleware.PermissionRequired("website_rules.update"), h.WebsiteBlock.SetGroups)
			}
			protected.GET("/website-violations", middleware.StaffOnly(), middleware.PermissionRequired("website_rules.view"), h.WebsiteBlock.ListViolations)
			protected.GET("/web-history", middleware.StaffOnly(), middleware.PermissionRequired("web_history.view"), h.WebHistory.List)
			protected.GET("/web-history/top", middleware.StaffOnly(), middleware.PermissionRequired("web_history.view"), h.WebHistory.Top)

			// Đánh giá: hội viên tự gửi được từ máy trạm; xem tổng hợp là việc
			// của nhân viên.
			// Bảng giá: máy tính tiền đã đọc hai bảng này từ lâu nhưng chưa có
			// đường ghi nào, nên chỉ chèn tay vào database mới có giá.
			machinePrices := protected.Group("/machine-prices", middleware.StaffOnly())
			{
				machinePrices.GET("", middleware.PermissionRequired("pricing.view"), h.Pricing.ListMachinePrices)
				machinePrices.POST("", middleware.PermissionRequired("pricing.create"), h.Pricing.CreateMachinePrice)
				machinePrices.PUT("/:id", middleware.PermissionRequired("pricing.update"), h.Pricing.UpdateMachinePrice)
				machinePrices.DELETE("/:id", middleware.PermissionRequired("pricing.delete"), h.Pricing.DeleteMachinePrice)
			}

			timePricing := protected.Group("/time-pricing", middleware.StaffOnly())
			{
				timePricing.GET("", middleware.PermissionRequired("pricing.view"), h.Pricing.ListTimePricing)
				timePricing.POST("", middleware.PermissionRequired("pricing.create"), h.Pricing.CreateTimePricing)
				timePricing.PUT("/:id", middleware.PermissionRequired("pricing.update"), h.Pricing.UpdateTimePricing)
				timePricing.DELETE("/:id", middleware.PermissionRequired("pricing.delete"), h.Pricing.DeleteTimePricing)
			}

			feedback := protected.Group("/feedback")
			{
				feedback.POST("", h.Feedback.Create)
				feedback.GET("", middleware.StaffOnly(), middleware.PermissionRequired("feedback.view"), h.Feedback.List)
				feedback.GET("/summary", middleware.StaffOnly(), middleware.PermissionRequired("feedback.view"), h.Feedback.Summary)
			}

			attendance := protected.Group("/attendance")
			{
				attendance.POST("/checkin", h.Attendance.Checkin)
				attendance.GET("/status", h.Attendance.Status)
				attendance.GET("", middleware.StaffOnly(), middleware.PermissionRequired("attendance.view"), h.Attendance.List)
			}

			counts := protected.Group("/inventory-counts", middleware.StaffOnly())
			{
				counts.GET("", middleware.PermissionRequired("inventory_counts.view"), h.InventoryCount.List)
				counts.GET("/:id", middleware.PermissionRequired("inventory_counts.view"), h.InventoryCount.GetByID)
				counts.POST("", middleware.PermissionRequired("inventory_counts.open"), h.InventoryCount.Open)
				counts.POST("/:id/lines", middleware.PermissionRequired("inventory_counts.count"), h.InventoryCount.SetLine)
				counts.DELETE("/:id/lines/:product_id", middleware.PermissionRequired("inventory_counts.count"), h.InventoryCount.RemoveLine)
				counts.POST("/:id/commit", middleware.PermissionRequired("inventory_counts.commit"), h.InventoryCount.Commit)
				counts.POST("/:id/cancel", middleware.PermissionRequired("inventory_counts.cancel"), h.InventoryCount.Cancel)
			}

			printers := protected.Group("/printers", middleware.StaffOnly())
			{
				printers.GET("", middleware.PermissionRequired("printers.view"), h.Printer.List)
				printers.GET("/:id", middleware.PermissionRequired("printers.view"), h.Printer.GetByID)
				printers.POST("", middleware.PermissionRequired("printers.create"), h.Printer.Create)
				printers.PUT("/:id", middleware.PermissionRequired("printers.update"), h.Printer.Update)
				printers.DELETE("/:id", middleware.PermissionRequired("printers.delete"), h.Printer.Delete)
				printers.POST("/:id/test", middleware.PermissionRequired("printers.test"), h.Printer.TestPrint)
				printers.GET("/:id/products", middleware.PermissionRequired("printers.view"), h.Printer.ListProducts)
				printers.PUT("/:id/products", middleware.PermissionRequired("printers.update"), h.Printer.SetProducts)
			}

			units := protected.Group("/units", middleware.StaffOnly())
			{
				units.GET("", middleware.PermissionRequired("units.view"), h.Inventory.ListUnits)
			}

			stockTransactions := protected.Group("/stock-transactions", middleware.StaffOnly())
			{
				stockTransactions.GET("", middleware.PermissionRequired("stock.view"), h.Inventory.ListStockTransactions)
				stockTransactions.POST("", middleware.PermissionRequired("stock.create"), h.Inventory.CreateStockTransaction)
			}

			suppliers := protected.Group("/suppliers", middleware.StaffOnly())
			{
				suppliers.GET("", middleware.PermissionRequired("suppliers.view"), h.Inventory.ListSuppliers)
				suppliers.POST("", middleware.PermissionRequired("suppliers.create"), h.Inventory.CreateSupplier)
				suppliers.PUT("/:id", middleware.PermissionRequired("suppliers.update"), h.Inventory.UpdateSupplier)
				suppliers.DELETE("/:id", middleware.PermissionRequired("suppliers.delete"), h.Inventory.DeleteSupplier)
			}

			shifts := protected.Group("/shifts", middleware.StaffOnly())
			{
				shifts.GET("", middleware.PermissionRequired("shifts.view"), h.Shift.List)
				shifts.GET("/:id", middleware.PermissionRequired("shifts.view"), h.Shift.GetByID)
				shifts.POST("/open", middleware.PermissionRequired("shifts.open"), h.Shift.OpenShift)
				shifts.POST("/:id/close", middleware.PermissionRequired("shifts.close"), h.Shift.CloseShift)
				shifts.POST("/:id/handover", middleware.PermissionRequired("shifts.handover"), h.Shift.Handover)
			}

			protected.GET("/transactions", middleware.StaffOnly(), middleware.PermissionRequired("transactions.view"), h.Report.ListTransactions)

			// Nạp tiền bằng QR, tự xác nhận nhờ giao dịch ThueAPI báo qua Hub (qr_pay.go, bank_sync.go).
			qr := protected.Group("/qr")
			{
				qr.GET("/status", h.QRPay.Status)
				qr.POST("/topup-request", h.QRPay.CreateForSelf)
				qr.POST("/topups", middleware.StaffOnly(), middleware.PermissionRequired("members.topup"), h.QRPay.CreateForMember)
				qr.GET("/requests", middleware.StaffOnly(), middleware.PermissionRequired("transactions.view"), h.QRPay.ListRequests)
				qr.GET("/requests/:id", h.QRPay.GetRequest)
				qr.POST("/requests/:id/cancel", h.QRPay.CancelRequest)
				qr.POST("/orders/:id/pay", h.QRPay.PayOrder)
				// Hội viên đang chơi tự mua combo bằng QR; trả xong là dùng ngay.
				qr.GET("/combos", h.QRPay.MemberCombos)
				qr.POST("/combos/:id", h.QRPay.BuyCombo)
			}
			bankIn := protected.Group("/bank-notifications", middleware.StaffOnly())
			{
				bankIn.GET("", middleware.PermissionRequired("transactions.view"), h.QRPay.List)
				bankIn.POST("/:id/confirm", middleware.PermissionRequired("members.topup"), h.QRPay.Confirm)
				bankIn.POST("/:id/assign", middleware.PermissionRequired("members.topup"), h.QRPay.Assign)
				bankIn.POST("/:id/ignore", middleware.PermissionRequired("members.topup"), h.QRPay.Ignore)
				bankIn.DELETE("/:id", middleware.PermissionRequired("transactions.delete"), h.QRPay.DeleteNotification)
			}

			reports := protected.Group("/reports", middleware.StaffOnly(), middleware.PermissionRequired("reports.view"))
			{
				reports.GET("/daily-revenue", h.Report.DailyRevenue)
				reports.GET("", h.Report.Overview)
				reports.GET("/employees", h.Report.Employees)
			}

			// Mọi màn hình nhận tiền đều cần danh sách này, nên chỉ cần đăng nhập.
			protected.GET("/payment-methods", h.Settings.PaymentMethods)

			settings := protected.Group("/settings")
			{
				settings.GET("/:group", h.Settings.GetByGroup)

				settings.GET("", middleware.StaffOnly(), middleware.PermissionRequired("settings.view"), h.Settings.List)
				settings.PUT("/:group", middleware.StaffOnly(), middleware.PermissionRequired("settings.edit"), h.Settings.Update)
			}

			// Nhân viên nào cũng gửi được lỗi JS của trang mình đang dùng; chỉ người có
			// errors.view mới đọc được nhật ký lỗi.
			protected.POST("/error-reports", middleware.StaffOnly(), h.ErrorReport.Report)
			errorReports := protected.Group("/error-reports", middleware.StaffOnly())
			{
				errorReports.GET("", middleware.PermissionRequired("errors.view"), h.ErrorReport.List)
				errorReports.PUT("/:id/resolve", middleware.PermissionRequired("errors.resolve"), h.ErrorReport.Resolve)
			}

			auditLogs := protected.Group("/audit-logs", middleware.StaffOnly(), middleware.PermissionRequired("client.admin"))
			{
				auditLogs.GET("", middleware.PermissionRequired("audit.view"), h.Audit.List)
				auditLogs.GET("/:id", middleware.PermissionRequired("audit.view"), h.Audit.GetByID)
			}

			backups := protected.Group("/backups", middleware.StaffOnly(), middleware.PermissionRequired("client.admin"))
			{
				backups.GET("", middleware.PermissionRequired("backups.view"), h.Backup.List)
				backups.POST("", middleware.PermissionRequired("backups.create"), h.Backup.Create)
				backups.POST("/:id/restore", middleware.PermissionRequired("backups.restore"), h.Backup.Restore)
				backups.DELETE("/:id", middleware.PermissionRequired("backups.delete"), h.Backup.Delete)
			}

			serverUpdate := protected.Group("/server-update", middleware.StaffOnly(), middleware.PermissionRequired("client.admin"))
			{
				serverUpdate.GET("", middleware.PermissionRequired("server_update.view"), h.ServerUpdate.Status)
				serverUpdate.POST("/check", middleware.PermissionRequired("server_update.view"), h.ServerUpdate.Check)
				serverUpdate.POST("/install", middleware.PermissionRequired("server_update.install"), h.ServerUpdate.Install)
			}

			chat := protected.Group("/chat")
			{
				chat.GET("/rooms", h.Chat.ListRooms)
				chat.POST("/rooms", h.Chat.CreateRoom)
				chat.DELETE("/rooms", middleware.StaffOnly(), middleware.PermissionRequired("chat.moderate"), h.Chat.DeleteAllRooms)
				chat.GET("/rooms/:id/messages", h.Chat.GetMessages)
				chat.DELETE("/rooms/:id", middleware.StaffOnly(), middleware.PermissionRequired("chat.moderate"), h.Chat.DeleteRoom)
				chat.PUT("/rooms/:id/read", h.Chat.MarkRoomMessagesRead)
				chat.POST("/messages", h.Chat.SendMessage)
				chat.PUT("/messages/:id/deliver", h.Chat.MarkMessageDelivered)
				chat.PUT("/messages/:id/read", h.Chat.MarkMessageRead)
				// chat.POST("/topup-request", h.Chat.RequestTopup)
			}

			notifications := protected.Group("/notifications")
			{
				notifications.GET("", h.Notification.List)
				notifications.GET("/unread-count", h.Notification.UnreadCount)
				notifications.PUT("/:id/read", h.Notification.MarkRead)
				notifications.PUT("/read-all", h.Notification.MarkAllRead)
			}

			adminNotifications := protected.Group("/admin/notifications", middleware.StaffOnly(), middleware.PermissionRequired("client.admin"))
			{
				adminNotifications.GET("", middleware.PermissionRequired("notifications.view"), h.NotificationAdmin.List)
				adminNotifications.GET("/:id", middleware.PermissionRequired("notifications.view"), h.NotificationAdmin.GetByID)
				adminNotifications.POST("", middleware.PermissionRequired("notifications.create"), h.NotificationAdmin.Create)
				adminNotifications.PUT("/:id", middleware.PermissionRequired("notifications.update"), h.NotificationAdmin.Update)
				adminNotifications.DELETE("/:id", middleware.PermissionRequired("notifications.delete"), h.NotificationAdmin.Delete)
				adminNotifications.POST("/:id/dispatch", middleware.PermissionRequired("notifications.dispatch"), h.NotificationAdmin.Dispatch)
			}

			systemManage := protected.Group("/systemManage", middleware.StaffOnly(), middleware.PermissionRequired("client.admin"))
			{
				systemManage.GET("/getUserList", middleware.PermissionRequired("system.users.view"), h.SystemManage.GetUserList)
				systemManage.POST("/addUser", middleware.PermissionRequired("system.users.create"), h.SystemManage.AddUser)
				systemManage.POST("/updateUser", middleware.PermissionRequired("system.users.update"), h.SystemManage.UpdateUser)
				systemManage.POST("/unlockUser", middleware.PermissionRequired("system.users.update"), h.Auth.UnlockUser)
				systemManage.POST("/resetUserTwoFactor", middleware.PermissionRequired("system.users.update"), h.Auth.ResetUserTwoFactor)
				systemManage.DELETE("/deleteUser", middleware.PermissionRequired("system.users.delete"), h.SystemManage.DeleteUser)
				systemManage.DELETE("/batchDeleteUser", middleware.PermissionRequired("system.users.delete"), h.SystemManage.BatchDeleteUser)

				systemManage.GET("/getRoleList", middleware.PermissionRequired("system.roles.view"), h.SystemManage.GetRoleList)
				systemManage.GET("/getAllRoles", middleware.PermissionRequired("system.roles.view"), h.SystemManage.GetAllRoles)
				systemManage.POST("/addRole", middleware.PermissionRequired("system.roles.create"), h.SystemManage.AddRole)
				systemManage.POST("/updateRole", middleware.PermissionRequired("system.roles.update"), h.SystemManage.UpdateRole)
				systemManage.DELETE("/deleteRole", middleware.PermissionRequired("system.roles.delete"), h.SystemManage.DeleteRole)
				systemManage.DELETE("/batchDeleteRole", middleware.PermissionRequired("system.roles.delete"), h.SystemManage.BatchDeleteRole)
				systemManage.GET("/getAllPermissions", middleware.PermissionRequired("system.roles.view"), h.SystemManage.GetAllPermissions)
				systemManage.GET("/getRolePermissions", middleware.PermissionRequired("system.roles.view"), h.SystemManage.GetRolePermissions)
				systemManage.POST("/updateRolePermissions", middleware.PermissionRequired("system.roles.permissions"), h.SystemManage.UpdateRolePermissions)

				systemManage.GET("/getMenuList/v2", middleware.PermissionRequired("system.menus.view"), h.SystemManage.GetMenuList)
				systemManage.GET("/getAllPages", middleware.PermissionRequired("system.menus.view"), h.SystemManage.GetAllPages)
				systemManage.GET("/getMenuTree", middleware.PermissionRequired("system.menus.view"), h.SystemManage.GetMenuTree)
			}
		}
	}
	return h
}

var laUUIDRoute = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ghiThaoTacNhanVien biến một thao tác HTTP thành một dòng audit_logs mà trang
// "Nhật ký hoạt động" đọc được: action "request", đối tượng là nhóm tài nguyên
// của route (/api/products/:id → products), mô tả "PUT /api/products/:id → 200".
func ghiThaoTacNhanVien(audit *service.AuditService, wsHub *hub.Hub, a middleware.StaffAction) {
	meta := map[string]any{
		"method":      a.Method,
		"route":       a.Route,
		"path":        a.Path,
		"status":      a.Status,
		"duration_ms": a.Duration.Milliseconds(),
		"request_id":  a.RequestID,
		"ip":          a.IP,
	}
	if a.Body != nil {
		meta["body"] = a.Body
	}
	req := &service.LogAuditRequest{
		Action:      "request",
		EntityType:  nhomTaiNguyen(a.Route),
		IPAddress:   a.IP,
		Description: fmt.Sprintf("%s %s → %d", a.Method, a.Route, a.Status),
		Metadata:    meta,
	}
	// Cột entity_id là uuid: một :id không phải uuid làm hỏng cả dòng nhật ký.
	if laUUIDRoute.MatchString(a.EntityID) {
		req.EntityID = a.EntityID
	}
	if a.UserID != "" {
		uid := a.UserID
		req.UserID = &uid
	}
	if audit.Log(req) == nil {
		// Trang Nhật ký thao tác: dòng này có cả khi thao tác bị từ chối hay lỗi,
		// và cho route DataChanged bỏ qua — những lúc không có "<chủ đề>:changed".
		wsHub.Changed("audit-logs", nil)
	}
}

// nhomTaiNguyen: "/api/products/:id/ingredients" → "products".
func nhomTaiNguyen(route string) string {
	parts := strings.Split(strings.TrimPrefix(route, "/api/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return "api"
	}
	return parts[0]
}
