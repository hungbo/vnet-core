package service

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/hub"
)

// Dispatch used to write only notification_recipients, a table nothing reads,
// so the member-facing inbox stayed empty no matter what admins sent.
func TestNotificationAdminService_Dispatch_FillsMemberInbox(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewNotificationAdminService(db, hub.New(nil), NewAuditService(db))

	mock.ExpectQuery(`SELECT \* FROM "notifications" WHERE id = \$1 ORDER BY "notifications"\."id" LIMIT \$2`).
		WithArgs("n1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "content"}).
			AddRow("n1", "Khuyến mãi", "Giảm 20% hôm nay"))

	mock.ExpectQuery(`SELECT "id" FROM "members"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("mem-1").AddRow("mem-2"))

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "notification_recipients"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("r1").AddRow("r2"))
	mock.ExpectQuery(`INSERT INTO "member_notifications"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("i1").AddRow("i2"))
	mock.ExpectCommit()

	count, err := svc.Dispatch("n1")

	require.NoError(t, err)
	assert.Equal(t, 2, count)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestNotificationAdminService_Dispatch_NoMembersIsNoop(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewNotificationAdminService(db, hub.New(nil), NewAuditService(db))

	mock.ExpectQuery(`SELECT \* FROM "notifications"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "content"}).AddRow("n1", "T", "B"))
	mock.ExpectQuery(`SELECT "id" FROM "members"`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	count, err := svc.Dispatch("n1")

	require.NoError(t, err)
	assert.Equal(t, 0, count)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Bấm Gửi lần hai trên cùng một thông báo từng nhân đôi hộp thư của mọi hội
// viên. Người đã có dòng trong sổ người nhận phải bị loại ngay từ câu truy vấn.
func TestNotificationAdminService_Dispatch_SkipsAlreadySent(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewNotificationAdminService(db, hub.New(nil), NewAuditService(db))

	mock.ExpectQuery(`SELECT \* FROM "notifications"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "content"}).AddRow("n1", "T", "B"))
	mock.ExpectQuery(`SELECT "id" FROM "members" WHERE \(NOT EXISTS \(SELECT 1 FROM notification_recipients nr WHERE nr\.notification_id = \$1 AND nr\.recipient_id = members\.id\)\)`).
		WithArgs("n1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	count, err := svc.Dispatch("n1")

	require.NoError(t, err)
	assert.Equal(t, 0, count)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Sửa nội dung một thông báo đã gửi rồi bấm Gửi lại từng chỉ tới hội viên mới đăng ký:
// Dispatch bỏ qua ai đã có trong sổ người nhận. Đổi tiêu đề hay nội dung phải xoá sổ đó.
func TestNotificationAdminService_Update_DoiNoiDungThiXoaSoNguoiNhan(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewNotificationAdminService(db, hub.New(nil), NewAuditService(db))

	mock.ExpectQuery(`SELECT \* FROM "notifications" WHERE id = \$1`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "type", "title", "content"}).AddRow("n1", "info", "test", "cũ"))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "notifications" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM "notification_recipients" WHERE notification_id = \$1`).
		WithArgs("n1").
		WillReturnResult(sqlmock.NewResult(0, 3769))
	mock.ExpectCommit()

	moi := "Khuyến mãi Noel"
	_, err := svc.Update("n1", &UpdateNotificationRequest{Title: &moi})

	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Chỉ đổi loại (hoặc lưu lại y nguyên) thì người đã nhận vẫn đúng là đã nhận: giữ sổ.
func TestNotificationAdminService_Update_KhongDoiNoiDungThiGiuSo(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewNotificationAdminService(db, hub.New(nil), NewAuditService(db))

	mock.ExpectQuery(`SELECT \* FROM "notifications" WHERE id = \$1`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "type", "title", "content"}).AddRow("n1", "info", "test", "cũ"))
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "notifications" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	loai, tieuDe, noiDung := "promo", "test", "cũ"
	_, err := svc.Update("n1", &UpdateNotificationRequest{Type: &loai, Title: &tieuDe, Content: &noiDung})

	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}
