package service

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Khoá menu "<thư mục>/<i>" (mục riêng như Excel của LibreOffice) vẫn tính cho
// game theo tên thư mục, và giữ nguyên khoá để sau đếm được từng mục.
func TestGameService_RecordLaunch(t *testing.T) {
	db, mock := newMockDB(t)
	svc := &GameService{db: db}

	mock.ExpectQuery(`SELECT "id" FROM "games" WHERE name = \$1 ORDER BY "games"\."id" LIMIT \$2`).
		WithArgs("LibreOffice", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("g1"))
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "game_launches" \("game_id","menu_key","member_id","machine_code"\)`).
		WithArgs("g1", "LibreOffice/1", "m1", "MAY06").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("l1"))
	mock.ExpectCommit()

	err := svc.RecordLaunch(&GameLaunchRequest{Key: "LibreOffice/1", MachineCode: "MAY06"}, "m1")

	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGameService_RecordLaunch_GameKhongCon(t *testing.T) {
	db, mock := newMockDB(t)
	svc := &GameService{db: db}

	mock.ExpectQuery(`SELECT "id" FROM "games" WHERE name = \$1`).
		WithArgs("DaXoa", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	err := svc.RecordLaunch(&GameLaunchRequest{Key: "DaXoa"}, "")

	assert.ErrorIs(t, err, ErrGameNotFound)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Trang Game nhận số lượt chơi của từng game; game chưa ai chơi là 0.
func TestGameService_List_DemLuotChoi(t *testing.T) {
	db, mock := newMockDB(t)
	svc := &GameService{db: db}

	mock.ExpectQuery(`SELECT \* FROM "games" ORDER BY priority DESC, display_name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "status"}).
			AddRow("g1", "LOL", "ready").
			AddRow("g2", "CS2", "ready"))
	mock.ExpectQuery(`SELECT game_id, COUNT\(\*\) as n FROM "game_launches" GROUP BY "game_id"`).
		WillReturnRows(sqlmock.NewRows([]string{"game_id", "n"}).AddRow("g1", int64(42)))

	games, err := svc.List()

	require.NoError(t, err)
	require.Len(t, games, 2)
	assert.Equal(t, int64(42), games[0].LaunchCount)
	assert.Equal(t, int64(0), games[1].LaunchCount)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Reset lượt chơi của một game: xoá các lượt của riêng game đó, và bỏ xếp hạng Hot đang giữ để menu máy trạm đếm lại ngay.
func TestGameService_ResetLaunches_MotGame(t *testing.T) {
	db, mock := newMockDB(t)
	svc := &GameService{db: db, stats: &menuStats{at: time.Now(), count: map[string]int64{"g1": 40}}}
	id := "6f1c2a52-8d0e-4b8e-9a51-2f4b5c6d7e8f"

	mock.ExpectQuery(`SELECT "id" FROM "games" WHERE id = \$1 ORDER BY "games"\."id" LIMIT \$2`).
		WithArgs(id, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(id))
	mock.ExpectBegin()
	mock.ExpectExec(`DELETE FROM "game_launches" WHERE game_id = \$1`).
		WithArgs(id).
		WillReturnResult(sqlmock.NewResult(0, 5))
	mock.ExpectCommit()

	n, err := svc.ResetLaunches(id)

	require.NoError(t, err)
	assert.Equal(t, int64(5), n)
	assert.Nil(t, svc.stats, "xếp hạng Hot cũ phải bỏ")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Reset tất cả: xoá mọi lượt chơi đã ghi.
func TestGameService_ResetLaunches_TatCa(t *testing.T) {
	db, mock := newMockDB(t)
	svc := &GameService{db: db, stats: &menuStats{at: time.Now(), count: map[string]int64{"g1": 40}}}

	mock.ExpectBegin()
	mock.ExpectExec(`^DELETE FROM "game_launches"$`).
		WillReturnResult(sqlmock.NewResult(0, 12))
	mock.ExpectCommit()

	n, err := svc.ResetLaunches("")

	require.NoError(t, err)
	assert.Equal(t, int64(12), n)
	assert.Nil(t, svc.stats)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Game không có (id sai dạng hay đã xoá): báo không tìm thấy, không xoá gì.
func TestGameService_ResetLaunches_GameKhongCo(t *testing.T) {
	db, mock := newMockDB(t)
	svc := &GameService{db: db}
	id := "6f1c2a52-8d0e-4b8e-9a51-2f4b5c6d7e8f"

	_, err := svc.ResetLaunches("khong-phai-uuid")
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	mock.ExpectQuery(`SELECT "id" FROM "games" WHERE id = \$1`).
		WithArgs(id, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	_, err = svc.ResetLaunches(id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	assert.NoError(t, mock.ExpectationsWereMet())
}
