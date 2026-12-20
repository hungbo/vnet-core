package service

import (
	"database/sql/driver"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/model"
)

func loMau(now time.Time, items ...WebVisitInput) *WebHistoryReport {
	return &WebHistoryReport{BatchID: "lo-1", SentAt: now, Items: items}
}

// Route không cần đăng nhập: chỉ IP của kết nối phân biệt máy thật với người khác trong mạng quán.
func TestWebHistory_Record_ChiNhanTuDungIPMay(t *testing.T) {
	for ten, c := range map[string]struct{ ipMay, ipGui string }{
		"IP khác":                 {"10.0.0.5", "10.0.0.9"},
		"máy chưa từng báo IP":    {"", "10.0.0.9"},
		"không đọc được IP nguồn": {"", ""},
	} {
		t.Run(ten, func(t *testing.T) {
			db, mock := newMockDB(t)
			mock.ExpectQuery(`FROM "machines" WHERE machine_code = \$1`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "ip_address"}).AddRow("m1", c.ipMay))
			_, err := NewWebHistoryService(db, NewAuditService(db)).
				Record("MAY01", c.ipGui, loMau(time.Now(), WebVisitInput{Domain: "a.vn", At: time.Now(), Visits: 1}))
			assert.ErrorIs(t, err, ErrWebHistoryMayLa)
			assert.NoError(t, mock.ExpectationsWereMet()) // không ghi, không đọc gì thêm
		})
	}
}

func TestWebHistory_Record_TatGhiThiKhongLuu(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectQuery(`FROM "machines"`).WillReturnRows(sqlmock.NewRows([]string{"id", "ip_address"}).AddRow("m1", "10.0.0.5"))
	mock.ExpectQuery(`FROM "system_settings" WHERE group_name = \$1`).WithArgs(ClientGroup).
		WillReturnRows(sqlmock.NewRows([]string{"key", "value"}).AddRow(WebHistoryEnabledKey, `"false"`))
	n, err := NewWebHistoryService(db, NewAuditService(db)).
		Record("MAY01", "10.0.0.5", loMau(time.Now(), WebVisitInput{Domain: "a.vn", At: time.Now(), Visits: 1}))
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Khách đang ngồi gửi lượt lùi ngày từ chính máy mình: không được gắn vào hội viên đã ngồi máy đó trước đây.
func TestWebHistory_Record_KhongGanLuotLuiNgayChoKhachCu(t *testing.T) {
	now := time.Now()
	may := func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(`FROM "machines"`).WillReturnRows(sqlmock.NewRows([]string{"id", "ip_address"}).AddRow("m1", "10.0.0.5"))
		mock.ExpectQuery(`FROM "system_settings"`).WillReturnRows(sqlmock.NewRows([]string{"key", "value"}))
	}

	// Quá một ngày: bỏ hẳn, không tra phiên, không ghi.
	db, mock := newMockDB(t)
	may(mock)
	n, err := NewWebHistoryService(db, NewAuditService(db)).
		Record("MAY01", "10.0.0.5", loMau(now, WebVisitInput{Domain: "a.vn", At: now.Add(-72 * time.Hour), Visits: 1}))
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.NoError(t, mock.ExpectationsWereMet())

	// Trong ngày: chỉ hỏi phiên đang chạy hoặc kết thúc không quá 10 phút tính từ LÚC NHẬN, không phải từ giờ của lượt.
	db, mock = newMockDB(t)
	may(mock)
	mock.ExpectQuery(`FROM "machine_sessions" WHERE machine_id = \$1 AND started_at <= \$2 AND \(ended_at IS NULL OR ended_at >= \$3\)`).
		WithArgs("m1", anyTime{}, ganGio{now.Add(-webHistoryEndedSession)}).WillReturnError(assert.AnError)
	_, err = NewWebHistoryService(db, NewAuditService(db)).
		Record("MAY01", "10.0.0.5", loMau(now, WebVisitInput{Domain: "a.vn", At: now.Add(-5 * time.Hour), Visits: 1}))
	assert.ErrorIs(t, err, assert.AnError)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// ganGio khớp một mốc giờ lệch không quá vài giây.
type ganGio struct{ t time.Time }

func (g ganGio) Match(v driver.Value) bool {
	t, ok := v.(time.Time)
	return ok && t.Sub(g.t).Abs() < 5*time.Second
}

// Gửi lại cùng một lô (máy trạm không nhận được câu trả lời) không được đếm hai lần, và phải trả lời thành công để máy
// trạm thôi gửi.
func TestWebHistory_Record_GuiLaiCungLoKhongDemHaiLan(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectQuery(`FROM "machines"`).WillReturnRows(sqlmock.NewRows([]string{"id", "ip_address"}).AddRow("m1", "10.0.0.5"))
	mock.ExpectQuery(`FROM "system_settings"`).WillReturnRows(sqlmock.NewRows([]string{"key", "value"}))
	mock.ExpectQuery(`FROM "machine_sessions"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "idempotency_keys" .* ON CONFLICT DO NOTHING`).WillReturnRows(sqlmock.NewRows([]string{"created_at"}))
	mock.ExpectRollback()
	n, err := NewWebHistoryService(db, NewAuditService(db)).
		Record("MAY01", "10.0.0.5", loMau(time.Now(), WebVisitInput{Domain: "a.vn", At: time.Now(), Visits: 1}))
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Database lỗi thì KHÔNG được coi là "đã nhận rồi": máy trạm sẽ bỏ lô đi và mất lịch sử.
func TestWebHistory_Record_LoiDatabaseThiBaoLoi(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectQuery(`FROM "machines"`).WillReturnRows(sqlmock.NewRows([]string{"id", "ip_address"}).AddRow("m1", "10.0.0.5"))
	mock.ExpectQuery(`FROM "system_settings"`).WillReturnRows(sqlmock.NewRows([]string{"key", "value"}))
	mock.ExpectQuery(`FROM "machine_sessions"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "idempotency_keys"`).WillReturnError(assert.AnError)
	mock.ExpectRollback()
	_, err := NewWebHistoryService(db, NewAuditService(db)).
		Record("MAY01", "10.0.0.5", loMau(time.Now(), WebVisitInput{Domain: "a.vn", At: time.Now(), Visits: 1}))
	assert.ErrorIs(t, err, assert.AnError)
}

// Lô gửi bù phải gắn với người ngồi máy LÚC ĐÓ, kể cả khi trong lô có cả khách đã về lẫn khách đang ngồi.
func TestGopLuotVaoWeb_GanDungPhienTheoGioCuaLuot(t *testing.T) {
	gio := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	an, binh := "hv-an", "hv-binh"
	het := gio.Add(20 * time.Minute)
	sessions := []model.MachineSession{
		{ID: "p2", MemberID: &binh, StartedAt: gio.Add(30 * time.Minute)},
		{ID: "p1", MemberID: &an, StartedAt: gio, EndedAt: &het},
	}
	luot := func(phut int, d string) WebVisitInput {
		return WebVisitInput{Domain: d, At: gio.Add(time.Duration(phut) * time.Minute), Visits: 1}
	}
	rows := gopLuotVaoWeb("m1", []WebVisitInput{
		luot(16, "bao.vn"), luot(18, "bao.vn"), luot(25, "bao.vn"), luot(40, "bao.vn"), luot(70, "bao.vn"),
	}, sessions)

	require.Len(t, rows, 4)
	assert.Equal(t, "p1", rows[0].SessionID)
	assert.Equal(t, &an, rows[0].MemberID)
	assert.Equal(t, 2, rows[0].Visits) // hai lượt cùng giờ, cùng phiên gộp làm một
	assert.Equal(t, gio.Add(18*time.Minute), rows[0].LastAt)
	assert.Equal(t, "", rows[1].SessionID) // giữa hai phiên: không có hội viên
	assert.Nil(t, rows[1].MemberID)
	assert.Equal(t, &binh, rows[2].MemberID)
	assert.Equal(t, "p2", rows[3].SessionID) // sang giờ sau là dòng khác
	assert.Equal(t, gio.Add(time.Hour), rows[3].HourStart)

	// Khách đã về lúc phút 20: lượt "lúc phút 5" tới bây giờ chỉ có thể là người khác khai. Khách đang ngồi thì nhận mọi lúc.
	rows = gopLuotVaoWeb("m1", []WebVisitInput{luot(5, "vu-khong.vn"), luot(31, "a.vn")}, sessions)
	assert.Nil(t, rows[0].MemberID)
	assert.Equal(t, "", rows[0].SessionID)
	assert.Equal(t, &binh, rows[1].MemberID)
}

func TestChuanHoaTenMienVao(t *testing.T) {
	for vao, ra := range map[string]string{
		"WWW.Facebook.com":              "facebook.com",
		"https://bao.vn/tin?q=bi-mat#x": "bao.vn",
		"m.facebook.com":                "m.facebook.com",
		"xn--bo-mi-9ta.vn":              "xn--bo-mi-9ta.vn",
		"localhost":                     "",
		"192.168.1.10":                  "",
		"a b.com":                       "",
		"<script>.com":                  "",
		"":                              "",
		"-a.com":                        "",
		"a..com":                        "",
	} {
		d, ok := chuanHoaTenMienVao(vao)
		assert.Equal(t, ra, d, vao)
		assert.Equal(t, ra != "", ok, vao)
	}
}

func TestTenMienGoc(t *testing.T) {
	assert.Equal(t, "facebook.com", tenMienGoc("m.facebook.com"))
	assert.Equal(t, "bao.com.vn", tenMienGoc("tin.bao.com.vn"))
	assert.Equal(t, "com.vn", tenMienGoc("com.vn")) // không tách được thì trả chính nó
}

func TestTinhTrangThaiChan(t *testing.T) {
	luat := func(p, loai string, coGio bool, nhom ...string) luatChan {
		return luatChan{WebsiteBlockingRule: model.WebsiteBlockingRule{Pattern: p, RuleType: loai}, nhom: nhom, coGio: coGio}
	}
	ds := []luatChan{
		luat("facebook.com", RuleTypeBlock, false),
		luat("work.facebook.com", RuleTypeAllow, false),
		luat("tiktok.com", RuleTypeBlock, false, "Thường"),
		luat("tiktok.com", RuleTypeBlock, false, "VIP"),
		luat("bao.vn", RuleTypeBlock, true),
		luat("zalo.me", RuleTypeBlock, true, "VIP"),
		luat("zalo.me", RuleTypeBlock, false),
	}
	assert.Equal(t, &WebBlockState{Scope: "all", Groups: []string{}}, tinhTrangThaiChan("m.facebook.com", ds), "tên con cũng bị chặn")
	assert.Nil(t, tinhTrangThaiChan("work.facebook.com", ds), "luật Cho phép cụ thể hơn thì mở lại")
	assert.Nil(t, tinhTrangThaiChan("notfacebook.com", ds), "trùng đuôi chữ không phải tên con")
	assert.Equal(t, &WebBlockState{Scope: "groups", Groups: []string{"Thường", "VIP"}}, tinhTrangThaiChan("tiktok.com", ds))
	assert.Equal(t, &WebBlockState{Scope: "all", Groups: []string{}, Scheduled: true}, tinhTrangThaiChan("bao.vn", ds))
	assert.Equal(t, &WebBlockState{Scope: "all", Groups: []string{}}, tinhTrangThaiChan("zalo.me", ds), "luật mọi máy thắng luật theo nhóm")
}

func TestWebHistoryDays(t *testing.T) {
	assert.Equal(t, 30, webHistoryDays(map[string]string{}), "chưa đặt gì: ghi, giữ 30 ngày")
	assert.Equal(t, 0, webHistoryDays(map[string]string{WebHistoryEnabledKey: "false", WebHistoryDaysKey: "7"}))
	assert.Equal(t, 7, webHistoryDaysKept(map[string]string{WebHistoryEnabledKey: "false", WebHistoryDaysKey: "7"}), "tắt ghi thì dòng cũ vẫn hết hạn")
	assert.Equal(t, 1, webHistoryDaysKept(map[string]string{WebHistoryDaysKey: "0"}))
	assert.Equal(t, 365, webHistoryDaysKept(map[string]string{WebHistoryDaysKey: "9999"}))

	for v, loi := range map[interface{}]bool{float64(30): false, "30": false, float64(0): true, float64(366): true, "abc": true, "": true} {
		err := kiemTraCaiDatLichSuWeb(map[string]interface{}{WebHistoryDaysKey: v})
		assert.Equal(t, loi, err != nil, "%v", v)
	}
	assert.NoError(t, kiemTraCaiDatLichSuWeb(map[string]interface{}{"blocked_apps": ""}))
}

// Máy trạm bản cũ còn gửi địa chỉ đầy đủ: không được lưu lại.
func TestWebsiteBlock_ReportViolation_KhongLuuDiaChi(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectQuery(`FROM "machines"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("m1"))
	mock.ExpectQuery(`FROM "website_blocking_rules" WHERE \(\(\$1 = pattern OR \$2 LIKE '%\.' \|\| pattern\) AND rule_type = \$3\)`).
		WithArgs("m.facebook.com", "m.facebook.com", RuleTypeBlock, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("luat-1"))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "website_blocking_violations"`).
		WithArgs("m1", "luat-1", "m.facebook.com", "", "", anyTime{}).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("v1"))
	mock.ExpectCommit()
	require.NoError(t, NewWebsiteBlockService(db, NewAuditService(db)).
		ReportViolation("MAY01", &ReportViolationRequest{Domain: "m.facebook.com"}))
	assert.NoError(t, mock.ExpectationsWereMet())
}
