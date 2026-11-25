package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/model"
)

// Một phép kiểm cho mọi cửa mở phiên bằng gói. Trước đây chỉ đường khách tự
// đăng nhập kiểm khung giờ: quầy bấm Kích hoạt gói đêm 22:00–06:00 lúc 20:00 là
// mở phiên 0đ dài 10 giờ, và mở máy kèm gói không kiểm gói của ai, hết hạn chưa.
func TestKiemTraGoiDungDuoc(t *testing.T) {
	// 24/11/2026 là thứ Ba.
	luc := func(ngay, gio, phut int) time.Time { return time.Date(2026, 11, ngay, gio, phut, 0, 0, time.Local) }
	gio := func(s string) *string { return &s }
	dem := &model.Combo{Name: "dem", Type: "fixed_slot", SlotStart: gio("22:00:00"), SlotEnd: gio("06:00:00")}
	sang := &model.Combo{Name: "sang", Type: "fixed_slot", SlotStart: gio("07:00:00"), SlotEnd: gio("12:00:00")}
	demThuHai := &model.Combo{Name: "dem", Type: "fixed_slot", SlotStart: gio("22:00:00"), SlotEnd: gio("06:00:00"),
		ApplyDays: model.IntArray{1}}
	phut := &model.Combo{Name: "5h", Type: "prepaid", TotalMinutes: 300}
	hetHan := luc(23, 12, 0)
	phienKhac := "s9"

	cases := []struct {
		ten    string
		combo  *model.Combo
		p      model.ComboPurchase
		member string
		now    time.Time
		loi    string
	}{
		{"gói đêm trong khung", dem, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 23, 0), ""},
		{"gói đêm sau nửa đêm", dem, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 2, 0), ""},
		{"gói đêm kích hoạt lúc 20:00", dem, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 20, 0), "chỉ dùng trong khung 22:00–06:00"},
		{"gói sáng ngay sau khi hết khung", sang, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 12, 30), "chỉ dùng trong khung 07:00–12:00"},
		{"gói của người khác", sang, model.ComboPurchase{MemberID: "b"}, "a", luc(24, 9, 0), "không phải của hội viên này"},
		{"không kiểm chủ gói khi member rỗng", sang, model.ComboPurchase{MemberID: "b"}, "", luc(24, 9, 0), ""},
		{"gói hết hạn", sang, model.ComboPurchase{MemberID: "a", ExpiresAt: &hetHan}, "a", luc(24, 9, 0), "đã hết hạn dùng"},
		{"gói đang gắn phiên khác", sang, model.ComboPurchase{MemberID: "a", CurrentSessionID: &phienKhac}, "a", luc(24, 9, 0), "đang được dùng ở một phiên khác"},
		{"gói phút còn phút", phut, model.ComboPurchase{MemberID: "a", RemainingMinutes: 10}, "a", luc(24, 9, 0), ""},
		{"gói phút hết phút", phut, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 9, 0), "đã hết phút"},
		{"gói đêm thứ Hai, 23:00 thứ Hai", demThuHai, model.ComboPurchase{MemberID: "a"}, "a", luc(23, 23, 0), ""},
		// 02:00 sáng thứ Ba vẫn là đêm thứ Hai.
		{"gói đêm thứ Hai, 02:00 sáng thứ Ba", demThuHai, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 2, 0), ""},
		{"gói đêm thứ Hai, 23:00 thứ Ba", demThuHai, model.ComboPurchase{MemberID: "a"}, "a", luc(24, 23, 0), "không dùng vào thứ Ba"},
	}
	for _, c := range cases {
		err := kiemTraGoiDungDuoc(c.combo, &c.p, c.member, c.now)
		if c.loi == "" {
			assert.NoError(t, err, c.ten)
		} else if assert.Error(t, err, c.ten) {
			assert.Contains(t, err.Error(), c.loi, c.ten)
		}
	}
}

// Kích hoạt ở quầy ngoài khung giờ của gói phải bị từ chối trước khi tạo phiên.
func TestComboService_Activate_NgoaiKhungGioThiTuChoi(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewComboService(db, NewAuditService(db))

	// Khung bắt đầu 2 giờ nữa: lúc chạy test chắc chắn đang ngoài khung.
	bd := time.Now().Add(2 * time.Hour)
	kt := bd.Add(time.Hour)
	slotStart := fmt.Sprintf("%02d:%02d:00", bd.Hour(), bd.Minute())
	slotEnd := fmt.Sprintf("%02d:%02d:00", kt.Hour(), kt.Minute())

	hang := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "combo_id", "member_id", "price", "activated", "created_at"}).
			AddRow("p1", "c1", "mem1", int64(30000), false, testNow)
	}
	mock.ExpectQuery(`SELECT \* FROM "combo_purchases" WHERE id = \$1`).WithArgs("p1", 1).WillReturnRows(hang())
	mock.ExpectQuery(`SELECT \* FROM "combos" WHERE id = \$1`).
		WithArgs("c1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "type", "slot_start", "slot_end", "created_at"}).
			AddRow("c1", "dem", "fixed_slot", slotStart, slotEnd, testNow))
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "combo_purchases" WHERE id = \$1 .* FOR UPDATE`).WithArgs("p1", 1).WillReturnRows(hang())
	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE .* FOR UPDATE`).
		WithArgs("m1", true, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code", "status"}).AddRow("m1", "MAY07", "available"))
	mock.ExpectRollback()

	_, err := svc.Activate("p1", &ActivateComboRequest{MachineID: "m1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "chỉ dùng trong khung")
	assert.NoError(t, mock.ExpectationsWereMet(), "không được tạo phiên")
}
