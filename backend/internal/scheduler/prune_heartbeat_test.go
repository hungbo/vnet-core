package scheduler

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const xoaNhipTimSQL = `DELETE FROM audit_logs WHERE id IN \(\s*SELECT id FROM audit_logs WHERE action = 'heartbeat' LIMIT \$1\)`

// Xoá từng lô 5000 dòng, dừng ở lô thiếu: chỉ đụng dòng "heartbeat".
func TestPruneHeartbeatAudit_XoaTheoLoToiLoThieu(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectExec(xoaNhipTimSQL).WithArgs(heartbeatAuditBatch).WillReturnResult(sqlmock.NewResult(0, heartbeatAuditBatch))
	mock.ExpectExec(xoaNhipTimSQL).WithArgs(heartbeatAuditBatch).WillReturnResult(sqlmock.NewResult(0, 12))

	require.NoError(t, pruneHeartbeatAudit(db))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Một lượt không xoá quá trần, để lần dọn đầu trên bảng hơn hai triệu dòng không giữ database quá lâu.
func TestPruneHeartbeatAudit_DungOTranMoiLuot(t *testing.T) {
	db, mock := newMockDB(t)
	for range heartbeatAuditMaxPerRun / heartbeatAuditBatch {
		mock.ExpectExec(xoaNhipTimSQL).WithArgs(heartbeatAuditBatch).WillReturnResult(sqlmock.NewResult(0, heartbeatAuditBatch))
	}

	require.NoError(t, pruneHeartbeatAudit(db))
	assert.NoError(t, mock.ExpectationsWereMet(), "sqlmock báo lỗi nếu còn lô thứ 101")
}

func TestPruneHeartbeatAudit_TraLoiDatabase(t *testing.T) {
	db, mock := newMockDB(t)
	mock.ExpectExec(xoaNhipTimSQL).WillReturnError(errors.New("hỏng"))

	assert.EqualError(t, pruneHeartbeatAudit(db), "hỏng")
	assert.NoError(t, mock.ExpectationsWereMet())
}
