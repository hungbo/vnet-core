package service

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/authz"
	"github.com/vnet/core/internal/hub"
	"github.com/vnet/core/internal/model"
)

// Theo giờ: mỗi khúc 30 phút, ít nhất một khúc, và 30 phút lẻ vài giây vẫn là một khúc.
func TestTienThueGear(t *testing.T) {
	for _, c := range []struct {
		cach string
		gia  int64
		phut int
		tien int64
	}{
		{model.GearPricePerHour, 10000, 0, 5000},
		{model.GearPricePerHour, 10000, 10, 5000},
		{model.GearPricePerHour, 10000, 30, 5000},
		{model.GearPricePerHour, 10000, 31, 10000},
		{model.GearPricePerHour, 10000, 60, 10000},
		{model.GearPricePerHour, 10000, 61, 15000},
		{model.GearPricePerHour, 10000, 150, 25000},
		{model.GearPricePerHour, 15001, 10, 7501}, // giá lẻ thì làm tròn lên, không mất nửa đồng
		{model.GearPricePerHour, 0, 500, 0},
		{model.GearPricePerUse, 10000, 0, 10000},
		{model.GearPricePerUse, 10000, 600, 10000},
	} {
		assert.Equal(t, c.tien, tienThueGear(c.cach, c.gia, c.phut), "%s %d đ, %d phút", c.cach, c.gia, c.phut)
	}

	assert.Equal(t, 30, phutGear(testNow, testNow.Add(30*time.Minute+59*time.Second)))
	assert.Equal(t, 0, phutGear(testNow, testNow.Add(-time.Minute)), "đồng hồ lệch không ra số phút âm")
}

// Đổi số tiền máy tính ra, dù giảm hay tăng, đều cần quyền; gửi lại đúng số đó thì không.
func TestTienSauGiam(t *testing.T) {
	thu, giam, err := tienSauGiam(500000, nil, false)
	require.NoError(t, err)
	assert.Equal(t, []int64{500000, 0}, []int64{thu, giam})

	_, _, err = tienSauGiam(500000, int64Ptr(500000), false)
	assert.NoError(t, err)
	_, _, err = tienSauGiam(500000, int64Ptr(0), false)
	assert.ErrorIs(t, err, ErrGearCanQuyenGiam)
	_, _, err = tienSauGiam(0, int64Ptr(20000), false)
	assert.ErrorIs(t, err, ErrGearCanQuyenGiam)

	thu, giam, err = tienSauGiam(500000, int64Ptr(200000), true)
	require.NoError(t, err)
	assert.Equal(t, []int64{200000, 300000}, []int64{thu, giam})
	thu, giam, err = tienSauGiam(0, int64Ptr(20000), true)
	require.NoError(t, err)
	assert.Equal(t, []int64{20000, 0}, []int64{thu, giam}, "thu thêm không phải là giảm")
	_, _, err = tienSauGiam(500000, int64Ptr(-1), true)
	assert.Error(t, err)
}

func TestChuanHoaMaGear(t *testing.T) {
	ma, err := chuanHoaMaGear("  tn-03  ")
	require.NoError(t, err)
	assert.Equal(t, "TN-03", ma)
	_, err = chuanHoaMaGear("   ")
	assert.Error(t, err)
	_, err = chuanHoaMaGear("TN-0123456789012345678901234567890")
	assert.Error(t, err)
}

func TestGearRentalRow_Tinh(t *testing.T) {
	roi := testNow.Add(20 * time.Minute)
	r := GearRentalRow{GearRental: model.GearRental{
		Status: model.GearRentalActive, PriceMode: model.GearPricePerHour, Price: 10000, StartedAt: testNow, LeftAt: &roi,
	}}
	r.tinh(testNow.Add(95 * time.Minute))
	assert.Equal(t, 95, r.Minutes)
	assert.Equal(t, int64(20000), r.FeeNow)
	assert.Equal(t, 20, r.LeftMinutes)
	assert.Equal(t, int64(5000), r.FeeLeft, "tính tới lúc khách rời máy thì chỉ một khúc")

	xong := GearRentalRow{
		GearRental:          model.GearRental{Status: model.GearRentalReturned, BilledMinutes: 40, StartedAt: testNow},
		HandoverOrderStatus: "completed", HandoverOrderAmount: 10000,
		ReturnOrderStatus: "confirmed", ReturnOrderAmount: 300000,
	}
	xong.tinh(testNow.Add(48 * time.Hour))
	assert.Equal(t, 40, xong.Minutes, "lượt đã xong thì đồng hồ đứng lại")
	assert.Equal(t, int64(300000), xong.Unpaid, "chỉ đơn chưa thu mới là còn nợ")
}

func expectGearDangThue(mock sqlmock.Sqlmock, rows *sqlmock.Rows) {
	mock.ExpectQuery(`SELECT "item_code","type_name" FROM "gear_rentals" WHERE member_id = \$1 AND status = \$2 ORDER BY item_code`).
		WithArgs("mem-g", model.GearRentalActive).
		WillReturnRows(rows)
}

// Máy tắt thì dịch vụ nền rớt kết nối, rồi tác vụ nền đóng phiên: quầy chỉ nghe một lần.
func TestBaoGearChuaTra_MoiPhienMotLan(t *testing.T) {
	db, mock := newMockDB(t)
	h := hub.New(nil)
	may := &model.Machine{ID: "may01", MachineCode: "MAY01"}
	cols := []string{"item_code", "type_name"}

	// Không giữ gì thì im lặng và không đánh dấu phiên.
	expectGearDangThue(mock, sqlmock.NewRows(cols))
	baoGearChuaTra(db, h, "phien-gear", "mem-g", may, "offline")

	expectGearDangThue(mock, sqlmock.NewRows(cols).AddRow("TN-03", "Tai nghe"))
	mock.ExpectQuery(`SELECT "full_name","username" FROM "members" WHERE id = \$1`).
		WithArgs("mem-g", 1).
		WillReturnRows(sqlmock.NewRows([]string{"full_name", "username"}).AddRow("Nguyễn A", "nguyena"))
	baoGearChuaTra(db, h, "phien-gear", "mem-g", may, "offline")

	expectGearDangThue(mock, sqlmock.NewRows(cols).AddRow("TN-03", "Tai nghe"))
	baoGearChuaTra(db, h, "phien-gear", "mem-g", may, "ended") // đã báo: không đọc tên khách nữa
	assert.NoError(t, mock.ExpectationsWereMet())

	// Khách vãng lai không thuê được gear: không truy vấn gì.
	baoGearChuaTra(db, h, "phien-vang-lai", "", may, "ended")
	ghiGearRoiMay(db, "", testNow)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Báo động đơn nợ và báo động gear của cùng một phiên không chặn lẫn nhau.
func TestDanhDauBao_GearKhongChanDonNo(t *testing.T) {
	assert.True(t, danhDauBaoDonMo("gear:phien-ca-hai", testNow))
	assert.True(t, danhDauBaoDonMo("phien-ca-hai", testNow))
}

// Huỷ đơn tiền gear là miễn tiền, nên đòi gear.waive chứ không phải orders.cancel.
func TestOrderService_QuyenDoiTrangThai_DonGear(t *testing.T) {
	for _, c := range []struct {
		n    int
		code string
	}{{1, "gear.waive"}, {0, "orders.cancel"}} {
		db, mock := newMockDB(t)
		svc := NewOrderService(db, nil, NewAuditService(db), nil)
		mock.ExpectQuery(`SELECT "id","order_type" FROM "orders"`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "order_type"}).AddRow("o1", model.OrderTypeProduct))
		mock.ExpectQuery(`SELECT count\(\*\) FROM "gear_rentals" WHERE handover_order_id = \$1 OR return_order_id = \$2`).
			WithArgs("o1", "o1").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(c.n))

		code, err := svc.QuyenDoiTrangThai("o1", "cancelled")
		require.NoError(t, err)
		assert.Equal(t, c.code, code)
		assert.NoError(t, mock.ExpectationsWereMet())
	}
}

// Cấp cho vai trò đúng một lần theo mốc. Mã đã có sẵn (một bước khác thêm trước) mà chưa có mốc thì
// vẫn cấp; đã có mốc thì không cấp lại, kẻo quyền quản trị viên đã bỏ tick tự quay về.
func TestThemQuyenGear(t *testing.T) {
	chayToiMoc := func(mocMoi int64) sqlmock.Sqlmock {
		db, mock := newMockDB(t)
		mock.ExpectBegin()
		for _, ma := range maQuyenGear {
			mock.ExpectExec(`INSERT INTO permissions`).WithArgs(ma, sqlmock.AnyArg(), "gear").
				WillReturnResult(sqlmock.NewResult(0, 0)) // mã đã có sẵn
		}
		mock.ExpectExec(`CREATE TABLE IF NOT EXISTS schema_migrations`).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectExec(`INSERT INTO schema_migrations`).WithArgs(mocQuyenGear).
			WillReturnResult(sqlmock.NewResult(0, mocMoi))
		if mocMoi == 1 {
			mock.ExpectExec(`INSERT INTO role_permissions`).
				WithArgs("manager", "gear.view", "gear.rent", "gear.manage", "gear.waive").
				WillReturnResult(sqlmock.NewResult(0, 4))
			mock.ExpectExec(`INSERT INTO role_permissions`).WithArgs("staff", "gear.view", "gear.rent").
				WillReturnResult(sqlmock.NewResult(0, 2))
			mock.ExpectExec(`INSERT INTO role_permissions`).
				WithArgs(authz.Wildcard, "gear.view", "gear.rent", "gear.manage", "gear.waive").
				WillReturnResult(sqlmock.NewResult(0, 4))
		}
		mock.ExpectCommit()
		require.NoError(t, ThemQuyenGear(db))
		return mock
	}
	assert.NoError(t, chayToiMoc(1).ExpectationsWereMet())
	assert.NoError(t, chayToiMoc(0).ExpectationsWereMet())
}

// Nhân viên quầy giao và nhận được gear nhưng không đổi giá, không miễn tiền.
func TestQuyenGearMacDinh(t *testing.T) {
	for _, ma := range maQuyenGear {
		assert.True(t, authz.Has(ma), ma)
		assert.Contains(t, authz.ManagerCodes(), ma)
	}
	assert.Contains(t, authz.StaffCodes(), "gear.rent")
	assert.NotContains(t, authz.StaffCodes(), "gear.manage")
	assert.NotContains(t, authz.StaffCodes(), "gear.waive")
}

// Bật bán sản phẩm ẩn của gear là nó hiện trong thực đơn máy trạm.
func TestProductService_Update_KhongBatBanSanPhamGear(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewProductService(db, NewAuditService(db))
	mock.ExpectQuery(`SELECT \* FROM "products" WHERE id = \$1`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "is_active"}).AddRow("p1", "Thuê Tai nghe", false))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "gear_types" WHERE product_id = \$1`).
		WithArgs("p1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	bat := true
	_, err := svc.Update("p1", &UpdateProductRequest{IsActive: &bat})
	assert.EqualError(t, err, "sản phẩm này thuộc trang Thuê gear, không bật bán được")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Dữ liệu sai bị chặn trước khi chạm database: mock không khai câu SQL nào.
func TestGearService_DuLieuSai(t *testing.T) {
	db, mock := newMockDB(t)
	audit := NewAuditService(db)
	svc := NewGearService(db, audit, NewOrderService(db, nil, audit, nil))
	dung := GearTypeRequest{Name: "Tai nghe", Category: "headset", PriceMode: model.GearPricePerUse, Price: 10000}

	for ten, sua := range map[string]func(*GearTypeRequest){
		"thiếu tên": func(r *GearTypeRequest) { r.Name = "  " },
		"nhóm lạ":   func(r *GearTypeRequest) { r.Category = "ghế" },
		"kiểu giá":  func(r *GearTypeRequest) { r.PriceMode = "per_day" },
		"giá âm":    func(r *GearTypeRequest) { r.Price = -1 },
		"đền âm":    func(r *GearTypeRequest) { r.ReplacementValue = -1 },
	} {
		r := dung
		sua(&r)
		_, err := svc.CreateType(r, testUserID)
		assert.Error(t, err, ten)
	}
	_, err := svc.Handover(HandoverGearRequest{ItemID: testUUID, MemberID: "abc"}, testUserID)
	assert.Error(t, err)
	_, err = svc.Return(testUUID, ReturnGearRequest{Condition: model.GearRetired}, testUserID, true)
	assert.Error(t, err)
	_, err = svc.Cancel(testUUID, CancelGearRequest{Reason: " "}, testUserID, true)
	assert.Error(t, err)
	_, err = svc.GetRental("khong-phai-uuid")
	assert.ErrorIs(t, err, ErrGearKhongThay)
	assert.Error(t, GearRentalFilter{MemberID: "x' OR 1=1"}.Validate())
	assert.NoError(t, mock.ExpectationsWereMet())
}
