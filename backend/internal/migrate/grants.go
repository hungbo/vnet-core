package migrate

import (
	"fmt"
	"log"

	"github.com/vnet/core/internal/authz"
	"gorm.io/gorm"
)

// grant cấp thêm quyền cho vai trò có sẵn ở quán đang chạy, ĐÚNG MỘT LẦN (tên ghi vào schema_migrations).
// Chỉ thêm. Quản trị viên bỏ tick sau đó thì lần khởi động sau không cấp lại.
type grant struct {
	name  string
	roles map[string][]string // tên vai trò → mã quyền trong authz.Catalog
}

// grants: thêm mã quyền mới vào authz.Catalog mà muốn quản lý hay nhân viên ở quán đang chạy có ngay thì thêm
// một dòng ở ĐÂY. Không cần thì thôi: mã mới tự vào danh mục, chủ quán tự có, vai trò khác chờ được cấp tay.
//
// Cài mới không cần dòng này: cmd/seed cấp theo authz.ManagerCodes và authz.StaffCodes.
var grants = []grant{
	// upload.file từng thuộc nhóm back-office nên cả hai vai trò đều thiếu, và thêm ảnh sản phẩm, ảnh giấy tờ
	// hội viên, ảnh tài sản máy đều bị 403. Hệ thống đã chạy qua mốc v2 từ lâu nên không nhận được qua dòng dưới.
	{name: "grant_upload_file_v1", roles: map[string][]string{
		"manager": {"upload.file"},
		"staff":   {"upload.file"},
	}},
	{name: "grant_default_permissions_v2", roles: map[string][]string{
		"manager": authz.ManagerCodes(),
		"staff":   authz.StaffCodes(),
	}},
	// Tên này phải giữ nguyên: bản gear phát hành riêng đã ghi đúng mốc này thì không cấp lại quyền đã bị bỏ tick.
	{name: "grant_gear_v1", roles: map[string][]string{
		"manager": {"gear.view", "gear.rent", "gear.manage", "gear.waive"},
		"staff":   {"gear.view", "gear.rent"},
	}},
	{name: "grant_web_history_v1", roles: map[string][]string{"manager": {"web_history.view"}}},
}

func capQuyenMotLan(db *gorm.DB, daLam map[string]bool, list []grant) error {
	for _, g := range list {
		if daLam[g.name] {
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			for role, codes := range g.roles {
				if err := tx.Exec(`INSERT INTO role_permissions (role_id, permission_id)
					SELECT r.id, p.id FROM roles r, permissions p
					WHERE r.name = ? AND p.code IN ?
					ON CONFLICT DO NOTHING`, role, codes).Error; err != nil {
					return err
				}
			}
			return ghiDaLam(tx, g.name)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", g.name, err)
		}
		log.Printf("[migrate] OK   %s", g.name)
	}
	return nil
}
