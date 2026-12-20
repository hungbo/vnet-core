package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKiemTraCaiDatThongBao(t *testing.T) {
	// JSON đọc vào map thì số là float64; công tắc của trang quản trị là chuỗi "true"/"false".
	ok := map[string]interface{}{
		"repeat_count": float64(10), "repeat_seconds": "5",
		"topup_enabled": "false", "order_enabled": true,
	}
	require.NoError(t, kiemTraCaiDatThongBao(ok))
	assert.Equal(t, int64(10), ok["repeat_count"])
	assert.Equal(t, int64(5), ok["repeat_seconds"])

	for _, in := range []map[string]interface{}{
		{},
		{"repeat_count": float64(1), "repeat_seconds": float64(3)},
		{"repeat_count": float64(100), "repeat_seconds": float64(300)},
	} {
		assert.NoError(t, kiemTraCaiDatThongBao(in), "%v", in)
	}

	for _, in := range []map[string]interface{}{
		{"repeat_count": float64(0)},
		{"repeat_count": float64(-1)},
		{"repeat_count": float64(101)},
		{"repeat_count": 2.5},
		{"repeat_count": ""},
		{"repeat_count": nil},
		{"repeat_seconds": float64(0)},
		{"repeat_seconds": float64(-5)},
		{"repeat_seconds": float64(2)},
		{"repeat_seconds": float64(301)},
		{"repeat_seconds": "5s"},
		{"topup_enabled": "bật"},
		{"order_enabled": nil},
		{"chat_enabled": float64(1)},
	} {
		assert.Error(t, kiemTraCaiDatThongBao(in), "%v", in)
	}
}

// Giá trị sai thì không ghi gì xuống database: mock không khai câu SQL nào, có câu nào chạy là hỏng.
func TestSettingsService_Update_ThongBaoSaiThiKhongGhi(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewSettingsService(db, NewAuditService(db))

	_, err := svc.Update(AlertGroup, map[string]interface{}{"repeat_count": float64(10), "repeat_seconds": float64(0)})
	assert.EqualError(t, err, "khoảng cách giữa hai lần báo phải là số nguyên từ 3 đến 300 giây")
	assert.NoError(t, mock.ExpectationsWereMet())
}
