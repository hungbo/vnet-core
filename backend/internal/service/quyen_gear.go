package service

import (
	"github.com/vnet/core/internal/authz"
	"github.com/vnet/core/internal/model"
	"gorm.io/gorm"
)

// maQuyenGear là các mã quyền của trang Thuê gear.
var maQuyenGear = []string{"gear.view", "gear.rent", "gear.manage", "gear.waive"}

// ThemQuyenGear đưa quyền của trang Thuê gear vào hệ thống đã chạy, mỗi lần máy chủ khởi động.
//
// Quán cập nhật bằng cách thay vnet-server.exe, không chạy cmd/migrate, nên mã mới phải tự có ở
// đây: thiếu nó thì trang Phân quyền không có ô để tick và chỉ chủ quán mở được trang.
//
// Chỉ cấp cho vai trò đúng lần mã vừa được thêm. Lần sau mã đã có sẵn thì không đụng gì, nên quyền
// mà quản trị viên bỏ tick không tự quay lại. Bộ cài và docker-compose đều bật máy chủ trước rồi mới
// chạy cmd/migrate, nên hàm này luôn tới trước bước bổ sung danh mục của nó.
func ThemQuyenGear(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, p := range authz.Catalog {
			if !contains(maQuyenGear, p.Code) {
				continue
			}
			them := tx.Exec(`INSERT INTO permissions (code, name, module) VALUES (?, ?, ?)
				ON CONFLICT (code) DO NOTHING`, p.Code, p.Name, p.Module)
			if them.Error != nil {
				return them.Error
			}
			if them.RowsAffected == 0 {
				continue
			}
			// Vai trò giữ "*" đã qua mọi cửa; cấp thêm để trang Phân quyền hiện đúng là có.
			vaiTro := []string{}
			if contains(authz.ManagerCodes(), p.Code) {
				vaiTro = append(vaiTro, "manager")
			}
			if contains(authz.StaffCodes(), p.Code) {
				vaiTro = append(vaiTro, "staff")
			}
			if err := tx.Exec(`INSERT INTO role_permissions (role_id, permission_id)
				SELECT r.id, moi.id FROM roles r, permissions moi
				WHERE moi.code = ? AND (r.name IN ? OR EXISTS (
					SELECT 1 FROM role_permissions rp JOIN permissions q ON q.id = rp.permission_id
					WHERE rp.role_id = r.id AND q.code = ?))
				ON CONFLICT DO NOTHING`, p.Code, vaiTro, authz.Wildcard).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// donCuaGear: đơn này là tiền thuê hay tiền đền của một lượt thuê gear.
func donCuaGear(db *gorm.DB, orderID string) (bool, error) {
	var n int64
	err := db.Model(&model.GearRental{}).
		Where("handover_order_id = ? OR return_order_id = ?", orderID, orderID).Count(&n).Error
	return n > 0, err
}
