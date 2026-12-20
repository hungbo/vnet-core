// Package migrate sửa những thứ trong database mà AutoMigrate không làm được (đổi kiểu cột, chỉ mục một
// phần, dồn lại số liệu cũ) và đưa mã quyền mới vào hệ thống đang chạy.
//
// vnet-server gọi Run mỗi lần khởi động, ngay sau AutoMigrate và trước khi mở cổng: quán cập nhật bằng cách
// thay một mình vnet-server.exe, nên bước nào chỉ nằm ở vnet-migrate là quán không bao giờ có. cmd/migrate
// vẫn còn, gọi đúng hàm này, cho bộ cài và docker-compose.
package migrate

import (
	"fmt"
	"log"

	"github.com/vnet/core/internal/authz"
	"github.com/vnet/core/internal/model"
	"gorm.io/gorm"
)

type migration struct {
	name string
	sql  string
}

var migrations = []migration{
	{name: "create_unaccent_extension", sql: "CREATE EXTENSION IF NOT EXISTS unaccent"},
	{name: "drop_products_category_id_not_null", sql: "ALTER TABLE products ALTER COLUMN category_id DROP NOT NULL"},
	{name: "drop_product_options_price_adjust", sql: "ALTER TABLE product_options DROP COLUMN IF EXISTS price_adjust"},
	{name: "drop_stock_transactions_warehouse_id", sql: "ALTER TABLE stock_transactions DROP COLUMN IF EXISTS warehouse_id"},
	{name: "drop_inventory_counts_warehouse_id", sql: "ALTER TABLE inventory_counts DROP COLUMN IF EXISTS warehouse_id"},

	// Time-of-day columns were created as timestamptz because gorm:"type:time"
	// names GORM's abstract time type, which the Postgres driver renders as a
	// timestamp. That made every value like "22:00:00" unstorable, so curfew
	// schedules, combos and time-of-day pricing could not be created at all.
	//
	// timestamptz -> time has no implicit cast, hence the explicit USING.
	{name: "combos_slot_start_to_time", sql: "ALTER TABLE combos ALTER COLUMN slot_start TYPE time USING slot_start::time"},
	{name: "combos_slot_end_to_time", sql: "ALTER TABLE combos ALTER COLUMN slot_end TYPE time USING slot_end::time"},
	{name: "curfew_start_to_time", sql: "ALTER TABLE curfew_policies ALTER COLUMN curfew_start TYPE time USING curfew_start::time"},
	{name: "curfew_end_to_time", sql: "ALTER TABLE curfew_policies ALTER COLUMN curfew_end TYPE time USING curfew_end::time"},
	{name: "time_pricing_start_to_time", sql: "ALTER TABLE time_based_pricings ALTER COLUMN start_time TYPE time USING start_time::time"},
	{name: "time_pricing_end_to_time", sql: "ALTER TABLE time_based_pricings ALTER COLUMN end_time TYPE time USING end_time::time"},
	{name: "website_schedule_start_to_time", sql: "ALTER TABLE website_blocking_schedules ALTER COLUMN start_time TYPE time USING start_time::time"},
	{name: "website_schedule_end_to_time", sql: "ALTER TABLE website_blocking_schedules ALTER COLUMN end_time TYPE time USING end_time::time"},

	// Một hội viên chỉ điểm danh một lần mỗi ngày. Ràng buộc phải ở tầng
	// database: kiểm bằng câu lệnh SELECT rồi INSERT sẽ thua khi hai request
	// gửi cùng lúc.
	{name: "attendance_one_per_day", sql: "CREATE UNIQUE INDEX IF NOT EXISTS idx_attendance_member_day ON member_attendances (member_id, checkin_date)"},

	// Bỏ trạng thái máy "maintenance". Nó chưa bao giờ được code đặt hay đọc —
	// chỉ là một lựa chọn trên giao diện — nhưng quán nào đã lỡ đặt tay qua API
	// thì cột đang giữ một giá trị mà từ nay API từ chối, và máy đó không khớp
	// nhãn nào trên trang quản trị. Đưa về offline: heartbeat kế tiếp sẽ tự
	// chuyển sang available.
	{name: "drop_machine_status_maintenance", sql: "UPDATE machines SET status = 'offline' WHERE status = 'maintenance'"},

	// Bỏ khoá máy trạm (agent token). Cơ chế này là tuỳ chọn, thực tế không máy
	// nào bật, và đã được gỡ khỏi toàn bộ mã. Xoá hai cột cho sạch — GORM
	// AutoMigrate không tự xoá cột nên phải làm tay.
	{name: "drop_machine_agent_token", sql: "ALTER TABLE machines DROP COLUMN IF EXISTS agent_token, DROP COLUMN IF EXISTS agent_token_issued_at"},

	// Một đơn hàng chỉ được đánh giá một lần. Chỉ mục PHẦN: đánh giá không gắn
	// đơn (nhận xét chung về dịch vụ) thì gửi bao nhiêu lần cũng được.
	{name: "feedback_one_per_order", sql: "CREATE UNIQUE INDEX IF NOT EXISTS idx_feedback_order ON service_feedbacks (order_id) WHERE order_id IS NOT NULL"},

	// Tính lại total_spent theo đúng nghĩa "tiền khách đã tiêu tại quán": tiền
	// giờ chơi + đơn hàng đã hoàn tất + gói cước đã mua.
	//
	// Từ nay ba chỗ đó đều tự cộng, nhưng dữ liệu CŨ chỉ có tiền gói cước — cột
	// này quyết định hạng hội viên, nên không tính lại thì khách cũ vĩnh viễn
	// đứng ở hạng thấp hơn khách mới tiêu cùng số tiền. Chạy một lần, cộng từ
	// chính sổ giao dịch và bảng đơn hàng nên kết quả kiểm chứng được.
	// Thu hồi client.admin khỏi vai trò staff. Quyền này gác toàn bộ back-office
	// (quản lý người dùng, sao lưu, nhật ký, gửi thông báo); cấp cho nhân viên
	// quầy nghĩa là họ tạo được tài khoản owner cho chính mình.
	{name: "revoke_client_admin_from_staff", sql: `
		DELETE FROM role_permissions rp
		USING roles r, permissions p
		WHERE rp.role_id = r.id AND rp.permission_id = p.id
		  AND r.name = 'staff' AND p.code = 'client.admin'`},

	{name: "backfill_member_total_spent", sql: `
		UPDATE members m SET total_spent =
			COALESCE((SELECT SUM(ABS(tx.amount)) FROM member_transactions tx
				WHERE tx.member_id = m.id
				  AND tx.transaction_type IN ('session_fee', 'combo_purchase')), 0)
			+ COALESCE((SELECT SUM(o.final_amount) FROM orders o
				WHERE o.member_id = m.id
				  AND o.status = 'completed'
				  AND o.order_type <> 'topup'
				  AND o.deleted_at IS NULL), 0)`},

	// Xoá mềm + unique index = tên bị cháy vĩnh viễn: xoá sản phẩm "Mì tôm" rồi
	// tạo lại đúng tên đó bị chặn bởi một dòng mà người dùng không còn nhìn thấy
	// ở đâu cả. Chuyển sang unique MỘT PHẦN, chỉ ràng buộc trên bản ghi còn sống.
	//
	// Giữ nguyên TÊN index để AutoMigrate không dựng lại bản đầy đủ: GORM chỉ
	// kiểm tra index có tồn tại theo tên hay không, không so định nghĩa.
	//
	// CỐ Ý không đổi: orders.order_code — mã đơn sinh tuần tự và tra cứu
	// Unscoped, trùng mã giữa đơn sống và đơn đã xoá là hỏng sổ sách.
	{name: "partial_unique_categories_name", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_categories_name;
			CREATE UNIQUE INDEX idx_categories_name ON categories (name) WHERE deleted_at IS NULL;
		END $$`},
	{name: "partial_unique_combos_name", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_combos_name;
			CREATE UNIQUE INDEX idx_combos_name ON combos (name) WHERE deleted_at IS NULL;
		END $$`},
	{name: "partial_unique_machine_groups_name", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_machine_groups_name;
			CREATE UNIQUE INDEX idx_machine_groups_name ON machine_groups (name) WHERE deleted_at IS NULL;
		END $$`},
	{name: "partial_unique_machines_code", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_machines_machine_code;
			CREATE UNIQUE INDEX idx_machines_machine_code ON machines (machine_code) WHERE deleted_at IS NULL;
		END $$`},
	{name: "partial_unique_products_name", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_products_name;
			CREATE UNIQUE INDEX idx_products_name ON products (name) WHERE deleted_at IS NULL;
		END $$`},
	{name: "partial_unique_members_username", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_members_username;
			CREATE UNIQUE INDEX idx_members_username ON members (username) WHERE deleted_at IS NULL;
		END $$`},
	{name: "partial_unique_users_username", sql: `
		DO $$ BEGIN
			DROP INDEX IF EXISTS idx_users_username;
			CREATE UNIQUE INDEX idx_users_username ON users (username) WHERE deleted_at IS NULL;
		END $$`},
	// Mã máy là tên máy Windows, tên máy có thể dài. varchar(20) cắt ngang
	// bằng lỗi thô ngay ở nhịp tim đầu.
	// Hai bước riêng: driver chạy mỗi câu như một prepared statement, không
	// nhận hai lệnh trong một chuỗi.
	{name: "machine_code_256", sql: `ALTER TABLE machines ALTER COLUMN machine_code TYPE varchar(256)`},
	{name: "session_machine_code_256", sql: `ALTER TABLE machine_sessions ALTER COLUMN machine_code TYPE varchar(256)`},
	// Tài khoản combo trước đây lưu role mặc định "member", không phân biệt được
	// với hội viên thường. Nhận ra chúng bằng việc tài khoản được tạo cùng lúc
	// với lượt mua gói (cùng một giao dịch, cách nhau vài mili giây); hội viên
	// thường mua combo bằng tài khoản có sẵn thì tạo từ trước rất lâu.
	{name: "backfill_combo_member_role", sql: `
		UPDATE members m SET role = 'combo'
		WHERE (m.role IS NULL OR m.role IN ('', 'member'))
		  AND EXISTS (
			SELECT 1 FROM combo_purchases p
			WHERE p.member_id = m.id
			  AND p.created_at BETWEEN m.created_at AND m.created_at + interval '1 minute'
		  )`},

	// Chức năng thẻ nạp và thẻ quà tặng đã gỡ. dongBoQuyen chỉ THÊM mã quyền,
	// nên bảy mã cũ còn nằm trong bảng và hiện ở màn hình Phân quyền mà không
	// mở được gì. Bảng thẻ (topup_cards, gift_cards, gift_card_transactions)
	// cố ý KHÔNG xoá: đó là dữ liệu của quán, để chủ quán tự quyết.
	{name: "remove_card_permissions", sql: `
		DO $$ BEGIN
			IF to_regclass('permissions') IS NOT NULL THEN
				DELETE FROM role_permissions WHERE permission_id IN (
					SELECT id FROM permissions WHERE code LIKE 'topup\_cards.%' OR code LIKE 'gift\_cards.%');
				DELETE FROM permissions WHERE code LIKE 'topup\_cards.%' OR code LIKE 'gift\_cards.%';
			END IF;
		END $$`},

	// Quán chỉ có MỘT két tiền nên cả quán chỉ được một ca mở cùng lúc. Kiểm tra
	// ở service không đủ: hai lần bấm "Mở ca" đồng thời đều qua bước kiểm tra và
	// đã tạo ra hai ca mở, cùng tính một khoản tiền mặt hai lần. Chỉ mục duy nhất
	// trên hằng số (true), lọc status = 'open', cho phép tối đa một dòng như vậy.
	{name: "unique_single_open_shift", sql: `CREATE UNIQUE INDEX IF NOT EXISTS uniq_shift_open ON shifts ((true)) WHERE status = 'open'`},

	// upload.file chuyển từ nhóm back-office `system` sang nhóm `files`.
	// dongBoQuyen chỉ THÊM mã còn thiếu nên dòng cũ vẫn mang module `system`:
	// màn hình Phân quyền xếp nó cạnh quản lý tài khoản. Hệ thống mới không cần
	// bước này (dongBoQuyen tạo mã với module đúng), nên bảng chưa có thì bỏ qua.
	{name: "move_upload_file_to_files_module", sql: `
		DO $$ BEGIN
			IF to_regclass('permissions') IS NOT NULL THEN
				UPDATE permissions SET module = 'files' WHERE code = 'upload.file';
			END IF;
		END $$`},
}

// Run chạy được bao nhiêu lần cũng được: bước đã làm thì có tên trong schema_migrations và bị bỏ qua.
// Bước đầu tiên hỏng là dừng, bước đó chạy lại ở lần khởi động sau.
func Run(db *gorm.DB) error {
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		name VARCHAR(255) PRIMARY KEY,
		applied_at TIMESTAMPTZ DEFAULT NOW()
	)`).Error; err != nil {
		return fmt.Errorf("tạo bảng schema_migrations: %w", err)
	}

	daLam, err := buocDaLam(db)
	if err != nil {
		return err
	}
	for _, m := range migrations {
		if daLam[m.name] {
			continue
		}
		if err := db.Exec(m.sql).Error; err != nil {
			return fmt.Errorf("%s: %w", m.name, err)
		}
		if err := ghiDaLam(db, m.name); err != nil {
			return err
		}
		log.Printf("[migrate] OK   %s", m.name)
	}

	if err := dongBoQuyen(db); err != nil {
		return err
	}
	return capQuyenMotLan(db, daLam, grants)
}

func buocDaLam(db *gorm.DB) (map[string]bool, error) {
	var names []string
	if err := db.Table("schema_migrations").Pluck("name", &names).Error; err != nil {
		return nil, fmt.Errorf("đọc schema_migrations: %w", err)
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out, nil
}

func ghiDaLam(db *gorm.DB, name string) error {
	// ON CONFLICT: bộ cài gọi vnet-migrate trong lúc vnet-server cũng có thể đang khởi động lại.
	if err := db.Exec("INSERT INTO schema_migrations (name) VALUES (?) ON CONFLICT DO NOTHING", name).Error; err != nil {
		return fmt.Errorf("ghi %s vào schema_migrations: %w", name, err)
	}
	return nil
}

// dongBoQuyen đưa danh mục quyền mới vào hệ thống đã chạy. Chỉ THÊM, không bao giờ gỡ quyền ai đó đã tự cấp
// trên giao diện.
func dongBoQuyen(db *gorm.DB) error {
	// 1. Bổ sung mã quyền còn thiếu.
	var coSan []string
	if err := db.Model(&model.Permission{}).Pluck("code", &coSan).Error; err != nil {
		return fmt.Errorf("đọc danh mục quyền: %w", err)
	}
	da := make(map[string]bool, len(coSan))
	for _, c := range coSan {
		da[c] = true
	}
	them := 0
	for _, c := range authz.Catalog {
		if da[c.Code] {
			continue
		}
		if err := db.Exec(`INSERT INTO permissions (code, name, module) VALUES (?, ?, ?)
			ON CONFLICT (code) DO NOTHING`, c.Code, c.Name, c.Module).Error; err != nil {
			return fmt.Errorf("thêm quyền %s: %w", c.Code, err)
		}
		them++
	}
	if them > 0 {
		log.Printf("[migrate] OK   danh mục quyền: thêm %d mã mới", them)
	}

	// 2. Vai trò đang giữ "*" (chủ quán) được cấp toàn bộ mã: nó vốn đã qua mọi cửa nhờ siêu quyền, nhưng để
	// màn hình Phân quyền hiện đúng thực tế chứ không phải 11/140 ô được tick.
	if err := db.Exec(`INSERT INTO role_permissions (role_id, permission_id)
		SELECT rp.role_id, tat_ca.id
		FROM role_permissions rp
		JOIN permissions p ON p.id = rp.permission_id AND p.code = ?
		CROSS JOIN permissions tat_ca
		ON CONFLICT DO NOTHING`, authz.Wildcard).Error; err != nil {
		return fmt.Errorf("cấp toàn bộ quyền cho vai trò chủ: %w", err)
	}
	return nil
}
