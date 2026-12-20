package service

import (
	"github.com/vnet/core/internal/authz"
	"github.com/vnet/core/internal/model"
	"gorm.io/gorm"
)

// maQuyenGear là các mã quyền của trang Thuê gear.
var maQuyenGear = []string{"gear.view", "gear.rent", "gear.manage", "gear.waive"}

// mocQuyenGear: đã cấp quyền gear cho quản lý và nhân viên hay chưa. Ghi trong schema_migrations, cùng
// bảng và cùng kiểu tên với các mốc cấp quyền của cmd/migrate.
const mocQuyenGear = "grant_gear_v1"

// ThemQuyenGear đưa quyền của trang Thuê gear vào hệ thống đã chạy, mỗi lần máy chủ khởi động.
//
// Quán cập nhật bằng cách thay vnet-server.exe, không chạy cmd/migrate, nên mã mới phải tự có ở
// đây: thiếu nó thì trang Phân quyền không có ô để tick và chỉ chủ quán mở được trang.
//
// Cấp cho vai trò ĐÚNG MỘT LẦN theo mốc, không theo việc mã có vừa được thêm hay không: một bước
// khác thêm mã trước (cmd/migrate, hay bước nâng database lúc khởi động) thì quản lý và nhân viên
// vẫn được cấp, còn quyền mà quản trị viên đã bỏ tick thì không tự quay lại.
func ThemQuyenGear(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, p := range authz.Catalog {
			if !contains(maQuyenGear, p.Code) {
				continue
			}
			if err := tx.Exec(`INSERT INTO permissions (code, name, module) VALUES (?, ?, ?)
				ON CONFLICT (code) DO NOTHING`, p.Code, p.Name, p.Module).Error; err != nil {
				return err
			}
		}
		// Cùng câu tạo bảng với cmd/migrate: lần khởi động đầu tiên chạy trước nó.
		if err := tx.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
			name VARCHAR(255) PRIMARY KEY,
			applied_at TIMESTAMPTZ DEFAULT NOW()
		)`).Error; err != nil {
			return err
		}
		moc := tx.Exec(`INSERT INTO schema_migrations (name) VALUES (?) ON CONFLICT DO NOTHING`, mocQuyenGear)
		if moc.Error != nil || moc.RowsAffected == 0 {
			return moc.Error
		}
		for _, v := range []struct {
			ten string
			ma  []string
		}{{"manager", authz.ManagerCodes()}, {"staff", authz.StaffCodes()}} {
			var ma []string
			for _, m := range maQuyenGear {
				if contains(v.ma, m) {
					ma = append(ma, m)
				}
			}
			if err := tx.Exec(`INSERT INTO role_permissions (role_id, permission_id)
				SELECT r.id, p.id FROM roles r, permissions p WHERE r.name = ? AND p.code IN ?
				ON CONFLICT DO NOTHING`, v.ten, ma).Error; err != nil {
				return err
			}
		}
		// Vai trò giữ "*" đã qua mọi cửa; cấp thêm để trang Phân quyền hiện đúng là có.
		return tx.Exec(`INSERT INTO role_permissions (role_id, permission_id)
			SELECT rp.role_id, moi.id FROM role_permissions rp
			JOIN permissions q ON q.id = rp.permission_id AND q.code = ?
			JOIN permissions moi ON moi.code IN ?
			ON CONFLICT DO NOTHING`, authz.Wildcard, maQuyenGear).Error
	})
}

// donCuaGear: đơn này là tiền thuê hay tiền đền của một lượt thuê gear.
func donCuaGear(db *gorm.DB, orderID string) (bool, error) {
	var n int64
	err := db.Model(&model.GearRental{}).
		Where("handover_order_id = ? OR return_order_id = ?", orderID, orderID).Count(&n).Error
	return n > 0, err
}
