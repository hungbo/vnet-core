package service

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/model"
)

// Tiền phải thu của phiên có thể tụt giữa chừng: nhân viên gỡ nhầm nhóm máy rồi
// gán lại, gõ nhầm giá rồi sửa, khách lên hạng có giảm giá. chargeSessionTo
// không hoàn tiền, nên trước đây nó hạ số "đã thu" xuống target thấp hơn mà ví
// vẫn giữ nguyên số đã trừ; target lên lại thì phần đó bị trừ lần hai. Ví dụ
// thật: phiên 30.000đ, ví còn 10.000đ, gỡ nhóm 30 giây là ví thành −20.000đ.
func TestChargeSessionTo_TargetTutRoiLenLaiKhongTruHaiLan(t *testing.T) {
	db, mock := newMockDB(t)
	memberID := "mem-1"
	session := &model.MachineSession{ID: "s1", MemberID: &memberID, ChargedAmount: 30000,
		ChargeSources: []model.ChargeRun{{Bonus: false, Amount: 30000}}}

	luot := func(target int64) *chargeResult {
		t.Helper()
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT \* FROM "members" WHERE id = \$1 .* FOR UPDATE`).
			WithArgs(memberID, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "balance", "bonus_balance", "total_spent"}).
				AddRow(memberID, 10000, 0, 30000))
		mock.ExpectExec(`UPDATE "members" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery(`SELECT \* FROM "member_transactions" WHERE reference_id = \$1 AND transaction_type = \$2`).
			WithArgs("s1", "session_fee", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "amount", "created_at"}).AddRow("tx1", -30000, time.Now()))
		mock.ExpectCommit()

		tx := db.Begin()
		res, err := chargeSessionTo(tx, session, target, "MAY07", 0)
		require.NoError(t, err)
		require.NoError(t, tx.Commit().Error)
		return res
	}

	// Lượt khi máy mất nhóm: giá 0, tiền phải thu 0.
	r1 := luot(0)
	assert.Equal(t, int64(0), r1.Charged)
	assert.Equal(t, int64(30000), session.ChargedAmount, "số đã thu không được tụt theo target")

	// Nhóm được gán lại: tiền phải thu về 30.000đ, đã thu đủ rồi.
	r2 := luot(30000)
	assert.Equal(t, int64(0), r2.Charged, "không được trừ lại 30.000đ đã trừ")
	assert.Equal(t, int64(10000), r2.BalanceAfter)
	assert.Equal(t, int64(30000), session.ChargedAmount)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Không có trần số lượng thì giá × số lượng tràn int64: hội viên gọi thẳng API
// là tạo được đơn có tổng âm. Chặn trước khi chạm database.
func TestOrderService_Create_SoLuongQuaTranThiTuChoi(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewOrderService(db, nil, NewAuditService(db), nil)
	for _, sl := range []int{soLuongMonToiDa + 1, 1 << 40} {
		_, err := svc.Create(CreateOrderRequest{Items: []OrderItemRequest{{ProductID: "p1", Quantity: sl}}}, "mem-1")
		require.Error(t, err, "số lượng %d", sl)
		assert.Contains(t, err.Error(), "tối đa")
	}
	assert.NoError(t, mock.ExpectationsWereMet())
}
