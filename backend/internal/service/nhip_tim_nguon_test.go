package service

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/vnet/core/internal/model"
)

// Nhịp tim không cần đăng nhập, nên uptime là số người gửi tự khai. Đây là
// đường từng cho khách chơi 3 giờ chỉ trả 2 phút: gửi một uptime bịa là phiên
// bị chốt lùi về mốc đó và phần tiền sau mốc được hoàn.
func TestMocKhoiDongTinDuoc(t *testing.T) {
	now := time.Date(2026, 11, 24, 17, 0, 0, 0, time.UTC)
	cu := now.Add(-5 * time.Hour)          // máy bật lúc 12:00
	nhipCuoi := now.Add(-10 * time.Second) // vẫn đang báo đều
	at := func(d time.Duration) *time.Time { v := now.Add(d); return &v }

	cases := []struct {
		ten      string
		cu, nhip *time.Time
		uptime   int64
		nhan     bool
		moc      time.Time
	}{
		{"nhịp tim đầu tiên của máy", nil, nil, 3600, true, now.Add(-time.Hour)},
		{"máy đang chạy, uptime đúng", &cu, &nhipCuoi, 5 * 3600, true, cu},
		{"lệch vài giây do mạng", &cu, &nhipCuoi, 5*3600 - 3, true, cu.Add(3 * time.Second)},
		// Kẻ gian gửi uptime 2h58m: mốc 14:02, sau lúc vào máy, trước nhịp tim cuối.
		{"uptime bịa lùi mốc về giữa phiên", &cu, &nhipCuoi, 2*3600 + 58*60, false, time.Time{}},
		// Máy thật sự bật lại: nó đã tắt sau nhịp tim cuối, nên mốc mới sau nhịp đó.
		{"máy bật lại thật", &cu, at(-3 * time.Minute), 60, true, now.Add(-time.Minute)},
		{"máy bật lại, nhịp cuối sát giờ tắt", &cu, at(-50 * time.Second), 45, true, now.Add(-45 * time.Second)},
		{"uptime 0 hoặc âm", &cu, &nhipCuoi, 0, false, time.Time{}},
		// Trước đây số này tràn khi đổi sang time.Duration: mốc rơi vào 30 ngày SAU.
		{"uptime cực lớn", &cu, &nhipCuoi, 36028797016371968, false, time.Time{}},
		{"mốc lùi về trước (đồng hồ chỉnh) không chốt phiên nên vẫn nhận", &cu, &nhipCuoi, 6 * 3600, true, now.Add(-6 * time.Hour)},
	}
	for _, c := range cases {
		moc, nhan := mocKhoiDongTinDuoc(c.cu, c.nhip, c.uptime, now)
		assert.Equal(t, c.nhan, nhan, c.ten)
		if c.nhan {
			assert.True(t, c.moc.Equal(moc), "%s: %v", c.ten, moc)
			assert.False(t, moc.After(now), "%s: mốc khởi động không được ở tương lai", c.ten)
		}
	}
}

// Mã máy nằm trong URL nên ai cũng gửi được nhịp tim cho máy bất kỳ. IP nguồn
// của kết nối là thứ duy nhất phân biệt máy thật.
func TestMachineService_KiemNguonNhipTim(t *testing.T) {
	gan := time.Now().Add(-15 * time.Second)
	lau := time.Now().Add(-10 * time.Minute)

	t.Run("đúng IP của máy", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewMachineService(db, nil, NewAuditService(db))
		m := &model.Machine{ID: "m7", IPAddress: "192.168.1.207", LastHeartbeat: &gan}
		assert.NoError(t, svc.KiemNguonNhipTim(m, "192.168.1.207"))
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("máy chưa có IP thì nhận", func(t *testing.T) {
		db, _ := newMockDB(t)
		svc := NewMachineService(db, nil, NewAuditService(db))
		assert.NoError(t, svc.KiemNguonNhipTim(&model.Machine{ID: "m7"}, "192.168.1.207"))
	})

	t.Run("IP khác khi máy vẫn đang báo: từ chối", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewMachineService(db, nil, NewAuditService(db))
		m := &model.Machine{ID: "m7", IPAddress: "192.168.1.207", LastHeartbeat: &gan}
		assert.ErrorIs(t, svc.KiemNguonNhipTim(m, "192.168.1.230"), ErrNguonNhipTimLa)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	// Máy đã tắt mà khách chưa trả máy: giữ nó "sống" bằng nhịp tim giả là phiên
	// của khách cứ trừ tiền tới hết ví.
	t.Run("IP khác, máy đã im nhưng còn phiên: từ chối", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewMachineService(db, nil, NewAuditService(db))
		mock.ExpectQuery(`SELECT count\(\*\) FROM "machine_sessions" WHERE machine_id = \$1 AND is_active = \$2`).
			WithArgs("m7", true).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
		m := &model.Machine{ID: "m7", IPAddress: "192.168.1.207", LastHeartbeat: &lau}
		assert.ErrorIs(t, svc.KiemNguonNhipTim(m, "192.168.1.230"), ErrNguonNhipTimLa)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("IP đổi thật: máy đã im, không có phiên thì nhận", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewMachineService(db, nil, NewAuditService(db))
		mock.ExpectQuery(`SELECT count\(\*\) FROM "machine_sessions" WHERE machine_id = \$1 AND is_active = \$2`).
			WithArgs("m7", true).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
		m := &model.Machine{ID: "m7", IPAddress: "192.168.1.207", LastHeartbeat: &lau}
		assert.NoError(t, svc.KiemNguonNhipTim(m, "192.168.1.230"))
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// Khách ngồi máy trạm gửi nhịp tim với mã tuỳ ý: trước đây mỗi mã là một máy ma
// mới kèm một báo động ở quầy.
func TestMachineService_RegisterByCode_IPCuaMayKhacThiKhongThemMay(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewMachineService(db, nil, NewAuditService(db))

	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE machine_code = \$1`).
		WithArgs("GIA0001", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "machines" WHERE \(ip_address = \$1 AND last_heartbeat > \$2\)`).
		WithArgs("192.168.1.207", anyTime{}).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	m, created, err := svc.RegisterByCode("GIA0001", "192.168.1.207")
	assert.Error(t, err)
	assert.False(t, created)
	assert.Nil(t, m)
	assert.NoError(t, mock.ExpectationsWereMet(), "không được chạm tới INSERT")
}
