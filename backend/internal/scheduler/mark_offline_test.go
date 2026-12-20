package scheduler

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()

	mockDB, mock, err := sqlmock.New()
	require.NoError(t, err)

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: mockDB}), &gorm.Config{})
	require.NoError(t, err)

	return db, mock
}

// Máy đang có khách ngồi chơi thì không được đặt về "offline".
//
// Tác vụ này chỉ nhìn nhịp tim. Máy trạm treo hoặc rớt mạng giữa phiên là
// chuyện thường, và khi đó nó ghi đè status "in_use" thành "offline": quầy thấy
// máy trống trong khi khách vẫn đang chơi, và chốt chặn mở phiên trùng máy —
// vốn đọc chính cột status ấy — không còn nổ nữa. Thực tế đã dựng lại được cảnh
// hai phiên cùng chạy trên một máy vì đúng chuỗi này.
func TestMarkStaleMachinesOffline_BoQuaMayDangCoPhien(t *testing.T) {
	db, mock := newMockDB(t)

	mock.ExpectQuery(`SELECT \* FROM "machines" WHERE .*id NOT IN \(SELECT machine_id FROM machine_sessions WHERE is_active = true\)`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code"}))

	require.NoError(t, markStaleMachinesOffline(db, nil))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestIsSilent(t *testing.T) {
	now := time.Now()
	ago := func(s float64) time.Time { return now.Add(-time.Duration(s * float64(time.Second))) }
	for _, c := range []struct {
		name      string
		heartbeat time.Time
		signal    time.Time
		want      bool
	}{
		{"nhịp tim sắp tới lượt, ping vẫn đều", ago(14), ago(2), false},
		{"im chưa quá 10 giây", ago(14), ago(9.5), false},
		{"im quá 10 giây", ago(14), ago(10.5), true},
		{"WebSocket đứt nhưng nhịp tim vừa tới", ago(1), ago(30), false},
		{"máy chưa từng trả lời ping, lỡ một nhịp tim", ago(20), time.Time{}, false},
		{"máy chưa từng trả lời ping, lỡ ba nhịp tim", ago(46), time.Time{}, true},
	} {
		assert.Equal(t, c.want, isSilent(now, c.heartbeat, c.signal), c.name)
	}
}

// Máy cũ (chưa trả lời ping) im 20 giây thì chưa đổi gì; máy im 50 giây thì về ngoại tuyến.
func TestMarkStaleMachinesOffline_MayChiCoNhipTim(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectQuery(`SELECT \* FROM "machines"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "machine_code", "ip_address", "last_heartbeat"}).
			AddRow("m1", "MAY01", "10.0.0.1", time.Now().Add(-20*time.Second)).
			AddRow("m2", "MAY02", "10.0.0.2", time.Now().Add(-50*time.Second)))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "machines" SET "status"=\$1,"updated_at"=\$2 WHERE id IN \(\$3\)`).
		WithArgs("offline", sqlmock.AnyArg(), "m2").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	require.NoError(t, markStaleMachinesOffline(db, nil))
	assert.NoError(t, mock.ExpectationsWereMet())
}
