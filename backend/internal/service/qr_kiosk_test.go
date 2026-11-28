package service

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/pkg/utils"
)

const (
	kioskMayID = "11111111-1111-1111-1111-111111111111"
	kioskMaID  = "22222222-2222-2222-2222-222222222222"
	kioskNhom  = "33333333-3333-3333-3333-333333333333"
)

// Máy MAY05, IP 192.168.1.205, có nhóm, đang bật: đủ điều kiện machineForLogin.
func expectMayKiosk(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE machine_code = \$1`).WithArgs("MAY05", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code", "ip_address", "group_id", "is_active"}).
			AddRow(kioskMayID, "MAY05", "192.168.1.205", kioskNhom, true))
}

func kioskSvc(t *testing.T) (*QRPayService, sqlmock.Sqlmock) {
	db, mock := newMockDB(t)
	s := NewQRPayService(db, nil, &AuditService{db: db}, nil, nil).
		WithKiosk(nil, nil, &AuthService{db: db})
	return s, mock
}

func TestChuoiBiMat(t *testing.T) {
	a, ha, err := taoChuoiBiMat()
	require.NoError(t, err)
	b, hb, err := taoChuoiBiMat()
	require.NoError(t, err)
	assert.NotEqual(t, a, b)
	assert.Len(t, ha, 64)
	assert.Equal(t, ha, bamChuoiBiMat(a))
	assert.NotEqual(t, ha, hb)
	assert.GreaterOrEqual(t, len(a), 43, "32 byte ngẫu nhiên")
}

// Màn hình khoá không đăng nhập: mã máy không phải bí mật, nên yêu cầu phải tới từ IP
// của chính máy đó.
func TestQRPay_MayKiosk_SaiIP(t *testing.T) {
	s, mock := kioskSvc(t)
	expectMayKiosk(mock)
	_, err := s.mayKiosk("MAY05", "192.168.1.99")
	assert.ErrorIs(t, err, ErrKioskMayLa)

	expectMayKiosk(mock)
	m, err := s.mayKiosk("MAY05", "192.168.1.205")
	require.NoError(t, err)
	assert.Equal(t, kioskMayID, m.ID)

	// Máy chưa từng báo IP qua nhịp tim: không có gì để so, nên từ chối.
	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE machine_code = \$1`).WithArgs("MAY05", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code", "ip_address", "group_id", "is_active"}).
			AddRow(kioskMayID, "MAY05", "", kioskNhom, true))
	_, err = s.mayKiosk("MAY05", "192.168.1.205")
	assert.ErrorIs(t, err, ErrKioskMayLa)
	require.NoError(t, mock.ExpectationsWereMet())
}

// Hỏi trạng thái hay huỷ một mã phải đúng máy đã xin và đúng chuỗi bí mật; sai gì cũng
// báo như không có mã.
func TestQRPay_MaKiosk_DungMayDungChuoi(t *testing.T) {
	token, hash, err := taoChuoiBiMat()
	require.NoError(t, err)
	maQR := func(mock sqlmock.Sqlmock, mayID, claim string) {
		mock.ExpectQuery(`SELECT \* FROM "qr_requests" WHERE id = \$1`).WithArgs(kioskMaID, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "machine_id", "claim_hash", "status"}).
				AddRow(kioskMaID, mayID, claim, model.QRRequestPending))
	}
	cases := []struct {
		ten          string
		mayID, claim string
		token        string
		ok           bool
	}{
		{"dung", kioskMayID, hash, token, true},
		{"sai chuoi", kioskMayID, hash, token + "x", false},
		{"may khac", "44444444-4444-4444-4444-444444444444", hash, token, false},
		{"ma khong xin tu man hinh khoa", kioskMayID, "", token, false},
	}
	for _, c := range cases {
		t.Run(c.ten, func(t *testing.T) {
			s, mock := kioskSvc(t)
			expectMayKiosk(mock)
			maQR(mock, c.mayID, c.claim)
			r, err := s.maKiosk(kioskMaID, "MAY05", c.token, "192.168.1.205")
			if c.ok {
				require.NoError(t, err)
				assert.Equal(t, kioskMaID, r.ID)
			} else {
				assert.ErrorIs(t, err, ErrKioskKhongThay)
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

// Gõ tài khoản mà thiếu mật khẩu thì không kiểm gì thêm, không tạo mã.
func TestQRPay_KioskCreate_ThieuMatKhau(t *testing.T) {
	s, mock := kioskSvc(t)
	s.lastSync = time.Now()
	expectMayKiosk(mock)
	caiDat := sqlmock.NewRows([]string{"group_name", "key", "value"}).
		AddRow("qr_payment", "enabled", "true").AddRow("qr_payment", "bank", "mb").AddRow("qr_payment", "account_no", "0123456789")
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs(QRPaymentGroup).WillReturnRows(caiDat)
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs(QRPaymentGroup).
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}).AddRow("qr_payment", "enabled", "true"))
	mock.ExpectQuery(`SELECT MAX\(received_at\) FROM "bank_notifications"`).WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(time.Now()))

	_, err := s.KioskCreate(KioskQRRequest{MachineCode: "MAY05", Kind: kioskKindTopup, Amount: 20000, Username: "hieu4"}, "192.168.1.205")
	assert.ErrorContains(t, err, "nhập đủ tài khoản và mật khẩu")
	require.NoError(t, mock.ExpectationsWereMet())
}

// Gói chỉ hiện (và chỉ bán) khi dùng được ngay trên máy này.
func TestQRPay_GoiMuaDuoc(t *testing.T) {
	db, _ := newMockDB(t)
	s := NewQRPayService(db, nil, &AuditService{db: db}, nil, nil)
	may := &model.Machine{ID: kioskMayID, MachineCode: "MAY05"}

	assert.NoError(t, s.goiMuaDuoc(&model.Combo{Name: "3 giờ", Type: "prepaid", TotalMinutes: 180, Price: 20000}, may))
	assert.ErrorContains(t, s.goiMuaDuoc(&model.Combo{Name: "Rẻ", Type: "prepaid", TotalMinutes: 60, Price: 500}, may), "không trả bằng QR")

	// Khung giờ đã qua lúc này: giờ hiện tại + 2 tới + 3 tiếng.
	now := utils.VietnamTime()
	bd := now.Add(2 * time.Hour).Format("15:04:05")
	kt := now.Add(3 * time.Hour).Format("15:04:05")
	assert.ErrorContains(t, s.goiMuaDuoc(&model.Combo{Name: "Đêm", Type: "fixed_slot", SlotStart: &bd, SlotEnd: &kt, Price: 30000}, may), "chỉ dùng trong khung")
}

// Khách mới nạp tiền ở màn hình khoá: tài khoản khachN tạo lúc tiền về, gắn vào đơn
// nạp và mã, dùng mật khẩu đã băm lúc tạo mã.
func TestQRPay_TaoKhachNap(t *testing.T) {
	db, mock := newMockDB(t)
	s := NewQRPayService(db, nil, &AuditService{db: db}, nil, nil)
	order := "55555555-5555-5555-5555-555555555555"
	r := &model.QRRequest{ID: kioskMaID, OrderID: &order, NewAccount: true, NewPasswordHash: "$2a$bam", Code: "VNABCDEF"}

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT count\(\*\) FROM "members" WHERE username LIKE \$1`).WithArgs("khach%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(4))
	// khach5 đã có người dùng (tài khoản đặt tay), khach6 còn trống.
	mock.ExpectQuery(`SELECT count\(\*\) FROM "members" WHERE username = \$1`).WithArgs("khach5").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "members" WHERE username = \$1`).WithArgs("khach6").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`INSERT INTO "members"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("66666666-6666-6666-6666-666666666666"))
	mock.ExpectExec(`UPDATE "orders" SET "member_id"=\$1 WHERE id = \$2`).
		WithArgs("66666666-6666-6666-6666-666666666666", order).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "qr_requests" SET "member_id"=\$1,"updated_at"=\$2 WHERE id = \$3`).
		WithArgs("66666666-6666-6666-6666-666666666666", anyTime{}, kioskMaID).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "audit_logs"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a"))
	mock.ExpectCommit()

	require.NoError(t, s.taoKhachNap(r))
	require.NotNil(t, r.MemberID)
	assert.Equal(t, "66666666-6666-6666-6666-666666666666", *r.MemberID)
	require.NoError(t, mock.ExpectationsWereMet())
}

// Mệnh giá nạp đọc được cả hai dạng quán đã lưu.
func TestQRPay_MenhGiaNap(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want []int64
	}{
		{`{"values": [10000, 20000]}`, []int64{10000, 20000}},
		{`[5000, 50000]`, []int64{5000, 50000}},
		{``, []int64{}},
	} {
		db, mock := newMockDB(t)
		s := NewQRPayService(db, nil, &AuditService{db: db}, nil, nil)
		rows := sqlmock.NewRows([]string{"group_name", "key", "value"})
		if tc.raw != "" {
			rows.AddRow("topup", "presets", tc.raw)
		}
		mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("topup").WillReturnRows(rows)
		assert.Equal(t, tc.want, s.menhGiaNap(), tc.raw)
	}
}

// Gói vừa mua không dùng được lúc này (ngoài khung giờ): phiên tính giờ đang chạy giữ
// nguyên, không chốt, không mở phiên nào (sqlmock báo lỗi nếu có UPDATE thừa).
func TestSessionService_ChuyenSangGoi_GoiChuaDungDuocThiGiuPhien(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewSessionService(db, nil, &AuditService{db: db})
	const member, purchase, combo = "m1", "p1", "c1"
	now := utils.VietnamTime()
	bd := now.Add(2 * time.Hour).Format("15:04:05")
	kt := now.Add(3 * time.Hour).Format("15:04:05")

	mock.ExpectQuery(`SELECT \* FROM "machine_sessions" WHERE member_id = \$1 AND machine_id = \$2 AND is_active = \$3`).
		WithArgs(member, kioskMayID, true, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "member_id", "machine_id", "is_active"}).AddRow("s1", member, kioskMayID, true))
	mock.ExpectQuery(`SELECT \* FROM "combo_purchases" WHERE id = \$1`).WithArgs(purchase, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "combo_id", "member_id"}).AddRow(purchase, combo, member))
	mock.ExpectQuery(`SELECT \* FROM "combos" WHERE id = \$1`).WithArgs(combo, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "type", "slot_start", "slot_end"}).AddRow(combo, "Đêm", "fixed_slot", bd, kt))
	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE id = \$1`).WithArgs(kioskMayID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code"}).AddRow(kioskMayID, "MAY05"))

	assert.ErrorContains(t, svc.ChuyenSangGoi(member, kioskMayID, purchase), "chỉ dùng trong khung")
	require.NoError(t, mock.ExpectationsWereMet())
}
