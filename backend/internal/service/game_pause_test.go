package service

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/config"
	"github.com/vnet/core/internal/gameupdate"
	"github.com/vnet/core/internal/model"
)

const pauseGameID = "22222222-2222-2222-2222-222222222222"

// expectPauseGame: PauseDownload đọc game theo id.
func expectPauseGame(mock sqlmock.Sqlmock, name, origin, status string) {
	mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).WithArgs(pauseGameID, 1).WillReturnRows(
		sqlmock.NewRows([]string{"id", "name", "origin", "status"}).AddRow(pauseGameID, name, origin, status))
}

const pauseQueuedSQL = `UPDATE "games" SET "status"=\$1,"updated_at"=\$2 WHERE id = \$3 AND status IN \(\$4,\$5\)`

// Game đã dừng nằm yên tới khi quán bấm Tiếp tục tải: không tự cập nhật trong khung giờ, không tự thử lại.
func TestNextInstall_BoQuaGameDaDung(t *testing.T) {
	for _, row := range [][]driver.Value{
		gameRow("g1", "lol", true, 0, "old", "new", model.GameStatusPaused),   // chờ bản mới, tự cập nhật bật, trong khung giờ
		gameRow("g1", "lol", true, 0, "", "new", model.GameStatusPaused),      // tải bản đầu dở
		gameRow("g1", "lol", true, 0, "same", "same", model.GameStatusPaused), // dừng lúc kiểm lại bản đang có
	} {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: "/games"})
		assert.Nil(t, pickInstall(t, svc, mock, "", time.Now(), row))
	}
	// Game khác vẫn được tải: game đã dừng không chặn hàng đợi.
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: "/games"})
	g := pickInstall(t, svc, mock, "", time.Now(),
		gameRow("g1", "dung", true, 9, "old", "new", model.GameStatusPaused),
		gameRow("g2", "tiep", true, 1, "old", "new", model.GameStatusReady))
	require.NotNil(t, g)
	assert.Equal(t, "tiep", g.Name)
}

func TestPauseDownload_GameDangChoTai(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	expectPauseGame(mock, "Dota 2", model.GameOriginHub, model.GameStatusQueued)
	expectGameUpdate(mock, pauseQueuedSQL, model.GameStatusPaused, anyTime{}, pauseGameID,
		model.GameStatusQueued, model.GameStatusDownloading)
	require.NoError(t, svc.PauseDownload(pauseGameID))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPauseDownload_TuChoi(t *testing.T) {
	t.Run("game không đang tải hay chờ tải", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
		expectPauseGame(mock, "Dota 2", model.GameOriginHub, model.GameStatusReady)
		mock.ExpectBegin()
		mock.ExpectExec(pauseQueuedSQL).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()
		assert.ErrorIs(t, svc.PauseDownload(pauseGameID), ErrGameNotDownloading)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("game cục bộ", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
		expectPauseGame(mock, "Dota 2", model.GameOriginLocal, model.GameStatusReady)
		assert.ErrorIs(t, svc.PauseDownload(pauseGameID), ErrGameIsLocal)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("master", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
		assert.ErrorIs(t, svc.PauseDownload(pauseGameID), ErrGameCafeOnly)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// Bấm Dừng tải lúc game đang tải: lượt tải bị hủy, game thành "paused" chứ không phải lỗi (không hẹn tự thử lại) hay
// "not_installed" (tự cập nhật sẽ tải lại trong khung giờ).
func TestPauseDownload_HuyLuotDangTai(t *testing.T) {
	asked := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		<-r.Context().Done() // master chậm: lượt tải còn đang chạy lúc quán bấm Dừng
	}))
	t.Cleanup(srv.Close)
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: t.TempDir(), UpstreamURL: srv.URL})
	svc.http = http.DefaultClient

	g := model.Game{ID: pauseGameID, Name: "Dota 2", Status: model.GameStatusQueued, RemoteInfohash: "abc", AutoUpdate: true}
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.installOne(context.Background(), g)
	}()
	<-asked

	expectPauseGame(mock, "Dota 2", model.GameOriginHub, model.GameStatusDownloading)
	expectGameUpdate(mock, `UPDATE "games" SET "progress"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`,
		0, model.GameStatusPaused, anyTime{}, pauseGameID)
	require.NoError(t, svc.PauseDownload(pauseGameID))
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("lượt tải không dừng")
	}
	assert.NoError(t, mock.ExpectationsWereMet())
	svc.mu.Lock()
	assert.Nil(t, svc.current)
	assert.Nil(t, svc.retry["Dota 2"], "dừng không phải lỗi: không hẹn thử lại")
	svc.mu.Unlock()
}

// Luồng tải vừa chọn game thì quán bấm Dừng (PauseDownload chưa thấy lượt tải nào, ghi "paused" vào DB): install không được
// đè "paused" bằng "downloading" mà phải thôi, và installOne không ghi gì thêm.
func TestInstall_KhongDeGameVuaDung(t *testing.T) {
	raw := publishedTorrent(t, filepath.Join(t.TempDir(), "Dota 2"))
	mi, _, err := gameupdate.LoadTorrent(raw)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(raw) }))
	t.Cleanup(srv.Close)
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: t.TempDir(), UpstreamURL: srv.URL})
	svc.http = http.DefaultClient

	g := model.Game{ID: pauseGameID, Name: "Dota 2", Status: model.GameStatusQueued, RemoteInfohash: mi.HashInfoBytes().HexString()}
	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "games" SET "error"=\$1,"progress"=\$2,"size_bytes"=\$3,"status"=\$4,"updated_at"=\$5 WHERE id = \$6 AND status <> \$7`).
		WithArgs("", 0, sqlmock.AnyArg(), model.GameStatusDownloading, anyTime{}, pauseGameID, model.GameStatusPaused).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	svc.installOne(context.Background(), g)
	assert.NoError(t, mock.ExpectationsWereMet(), "không ghi lỗi hay trạng thái nào khác")
	assert.Nil(t, svc.retry["Dota 2"])
}

// Hàng đợi ở hộp "Tải game" cho thấy game đã dừng và phần trăm lúc dừng.
func TestGameQueue_GameDaDung(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	cols := []string{"id", "name", "display_name", "priority", "status", "auto_update", "infohash", "remote_infohash", "progress", "install_root"}
	mock.ExpectQuery(`SELECT \* FROM "games" WHERE enabled = \$1 AND origin = \$2 AND remote_infohash <> ''`).
		WillReturnRows(sqlmock.NewRows(cols).
			AddRow("1", "dung", "Đã dừng", 0, model.GameStatusPaused, true, "", "b", 37, `E:\Games`).
			AddRow("2", "dung-kiem-lai", "Dừng lúc kiểm lại", 0, model.GameStatusPaused, true, "b", "b", 80, `E:\Games`))
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}))
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}))
	q, err := svc.Queue(time.Now())
	require.NoError(t, err)
	assert.Nil(t, q.Current)
	require.Len(t, q.Waiting, 2)
	for _, w := range q.Waiting {
		assert.Equal(t, QueuePaused, w.State, w.Name)
	}
	assert.Equal(t, 37, q.Waiting[0].Progress)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Lỗi mà không tự thử lại thì chỉ đúng nút trang Game đang hiện: game đã có thư mục lưu thì "Tiếp tục tải".
func TestFailInstall_GoiYTiepTucTai(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	expectGameUpdate(mock, `UPDATE "games" SET`, chuaChuoi{"Bấm Tiếp tục tải", true}, model.GameStatusError, anyTime{}, "g1")
	svc.failInstall(model.Game{ID: "g1", Name: "a", Infohash: "old", RemoteInfohash: "new", InstallRoot: `E:\Games`},
		errors.New("lỗi bất kỳ"), time.Now())
	assert.NoError(t, mock.ExpectationsWereMet())
}
