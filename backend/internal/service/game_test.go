package service

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/config"
	"github.com/vnet/core/internal/gameupdate"
	"github.com/vnet/core/internal/model"
	"gorm.io/gorm"
)

func TestWithinWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 10, 7, h, m, 0, 0, time.Local) }
	assert.True(t, withinWindow("", at(15, 0)), "rỗng là lúc nào cũng được")
	assert.True(t, withinWindow("02:00-08:00", at(2, 0)))
	assert.True(t, withinWindow("02:00-08:00", at(7, 59)))
	assert.False(t, withinWindow("02:00-08:00", at(8, 0)))
	assert.False(t, withinWindow("02:00-08:00", at(15, 0)))
	// Vắt qua nửa đêm.
	assert.True(t, withinWindow("22:00-06:00", at(23, 30)))
	assert.True(t, withinWindow("22:00-06:00", at(5, 0)))
	assert.False(t, withinWindow("22:00-06:00", at(12, 0)))
	// Gõ sai thì không được làm quán đứng im mãi.
	assert.True(t, withinWindow("2h-8h", at(15, 0)))
	assert.True(t, withinWindow("25:00-08:00", at(15, 0)))
}

func TestTenGameVaLauncher(t *testing.T) {
	for _, ok := range []string{"League of Legends", "CS2", "FC Online (VN)", "Audition_2.0", "Console", "COM10", "Aux Game"} {
		assert.True(t, tenGameDungDuoc(ok), ok)
	}
	for _, bad := range []string{
		"", "../x", "a/b", `a\b`, "C:", ".hidden", " leading", "a..b",
		"Game.", "Game ", // Windows bỏ dấu chấm/khoảng trắng cuối: "Game." và "Game" là một thư mục
		"CON", "con", "PRN", "AUX", "NUL", "COM1", "com9", "LPT1", "lpt9", "NUL.txt", "con.x.y", "AUX .txt",
	} {
		assert.False(t, tenGameDungDuoc(bad), bad)
	}
	assert.NoError(t, checkLauncher("Bin/Game.exe"))
	assert.NoError(t, checkLauncher(`Bin\Game.exe`))
	assert.NoError(t, checkLauncher("./Game.exe"))
	assert.NoError(t, checkLauncher(""))
	assert.NoError(t, checkLauncher("Riot Client/RiotClientServices.exe"))
	assert.NoError(t, checkLauncher("Console/Game.exe"), "Console không phải CON")
	assert.Error(t, checkLauncher("../evil.exe"))
	assert.Error(t, checkLauncher(`C:\Windows\cmd.exe`))
	assert.Error(t, checkLauncher("/bin/sh"))
	for _, bad := range []string{
		`\\server\share\x.exe`, `\Windows\x.exe`, "/etc/x", // UNC và gốc ổ đĩa
		"Bin./Game.exe", "Bin /Game.exe", "Bin/Game.exe.", // chấm/khoảng trắng cuối thành phần
		"CON", "Bin/NUL", "Bin/nul.exe", `Bin\COM1.exe`, "LPT3/x.exe", "aux.txt",
	} {
		assert.Error(t, checkLauncher(bad), bad)
	}
}

func TestNormalizeGameClientRoot(t *testing.T) {
	for in, want := range map[string]string{
		`D:\Games`:          `D:\Games`,
		`D:\Games\`:         `D:\Games`,
		`  e:\Game Disk\  `: `e:\Game Disk`,
		`D:/Games/`:         `D:\Games`,
		`D:\Games\Online`:   `D:\Games\Online`,
		`D:\`:               `D:`,       // ổ gốc: máy trạm ghép thêm `\` + tên game
		`D:`:                `D:`,       // chính là giá trị trang quản trị nạp lại từ ổ gốc
		`D:\\Games`:         `D:\Games`, // gõ nhầm gạch đôi: gộp lại thay vì để máy trạm từ chối
		`D://Games//Online`: `D:\Games\Online`,
	} {
		assert.Equal(t, want, normalizeGameClientRoot(in), in)
		// Trang quản trị nạp giá trị đã chuẩn hoá rồi Lưu lại: không được trượt về mặc định.
		assert.Equal(t, want, normalizeGameClientRoot(want), "chuẩn hoá hai lần: "+in)
	}
	// Rỗng, không phải đường dẫn tuyệt đối kiểu Windows, hoặc có thành phần mà máy
	// trạm sẽ từ chối (gameRootBase) thì dùng mặc định.
	for _, bad := range []string{
		"", "   ", "Games", `D:Games`, `\\server\share`, "/mnt/games", `1:\x`,
		`\\?\D:\Games`, `D:\Games\.`, `D:\Games\..`, `D:\Games\..\Windows`, `D:\Games.`, `D:\Games \x`,
		`D:\Games\a|b`, `D:\Games\a*`, `D:\Games\a:b`, "D:\\Games\x00",
	} {
		assert.Equal(t, GameClientRootDefault, normalizeGameClientRoot(bad), bad)
	}
}

func TestKiemTraCaiDatGame(t *testing.T) {
	assert.NoError(t, kiemTraCaiDatGame(map[string]interface{}{"update_window": "02:00-08:00"}), "không đụng tới client_root")
	for _, ok := range []string{"", "   ", `D:\Games`, `E:\`, `E:`, `D:\\Games`} {
		assert.NoError(t, kiemTraCaiDatGame(map[string]interface{}{GameClientRootKey: ok}), ok)
	}
	for _, bad := range []string{`Games`, `D:Games`, `\\server\share`, `D:\Games\..\x`, `D:\Games.`, `D:\Games\a|b`} {
		assert.Error(t, kiemTraCaiDatGame(map[string]interface{}{GameClientRootKey: bad}), bad)
	}
	assert.Error(t, kiemTraCaiDatGame(map[string]interface{}{GameClientRootKey: 5}))
	assert.Error(t, kiemTraCaiDatGame(map[string]interface{}{GameClientRootKey: nil}))
}

// PUT /settings/games với gốc game sai phải bị từ chối TRƯỚC khi chạm DB.
func TestSettingsUpdate_GameClientRootSai(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewSettingsService(db, NewAuditService(db))

	_, err := svc.Update(GamesGroup, map[string]interface{}{GameClientRootKey: `D:\Games\..\x`})
	require.Error(t, err)
	assert.NoError(t, mock.ExpectationsWereMet(), "không được có truy vấn nào")
}

func TestGameService_Menu(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})

	mock.ExpectQuery(`SELECT \* FROM "games" ORDER BY priority DESC, display_name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "display_name", "category", "launcher", "launch_args", "enabled", "version", "status", "progress"}).
			AddRow("lol", "League of Legends", "Online", "Riot Client/RiotClientServices.exe", "--launch-product=league_of_legends", true, 3, model.GameStatusReady, 100).
			AddRow("cs2", "CS2", "FPS", "game/bin/win64/cs2.exe", "", true, 0, model.GameStatusDownloading, 40).
			AddRow("off", "Tắt", "", "a.exe", "", false, 1, model.GameStatusReady, 100).
			AddRow("nolauncher", "Chưa có tệp chạy", "", "", "", true, 1, model.GameStatusReady, 100))
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}).
			AddRow("games", "client_root", `"E:/Game Disk/"`))

	menu, err := svc.Menu()
	require.NoError(t, err)
	assert.Equal(t, `E:\Game Disk`, menu.Root)
	require.Len(t, menu.Items, 2, "game tắt và game chưa có launcher không lên menu")
	assert.Equal(t, GameMenuItem{
		Key: "lol", Name: "lol", DisplayName: "League of Legends", Category: "Online",
		Launcher: "Riot Client/RiotClientServices.exe", LaunchArgs: "--launch-product=league_of_legends",
		Status: model.GameStatusReady, Progress: 100, Version: 3,
	}, menu.Items[0])
	assert.Equal(t, model.GameStatusDownloading, menu.Items[1].Status, "game đang tải vẫn hiện")
	assert.Equal(t, 40, menu.Items[1].Progress)
	assert.NoError(t, mock.ExpectationsWereMet())

	// Hợp đồng JSON mà máy trạm đọc.
	raw, err := json.Marshal(menu)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"root":"E:\\Game Disk"`)
	assert.Contains(t, string(raw), `"display_name":"League of Legends"`)
	assert.Contains(t, string(raw), `"launch_args":`)
}

func TestGameService_Menu_RongVaMacDinh(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{}) // GAME_ROLE trống: vẫn không báo lỗi

	mock.ExpectQuery(`SELECT \* FROM "games"`).WillReturnRows(sqlmock.NewRows([]string{"name"}))
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}))

	menu, err := svc.Menu()
	require.NoError(t, err)
	assert.Equal(t, GameClientRootDefault, menu.Root)
	assert.NotNil(t, menu.Items, "JSON phải ra [] chứ không phải null")
	raw, _ := json.Marshal(menu)
	assert.JSONEq(t, `{"root":"D:\\Games","items":[]}`, string(raw))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Quán tự điền nguồn metadata Riot: client_root của quán + game đầu tiên có bản chụp trên GAME_ROOT của chính nó.
func TestGameService_RiotMetadataSource(t *testing.T) {
	const pluckSQL = `SELECT "name","origin","install_root","custom","priority","status","infohash" FROM "games" WHERE enabled = \$1 ORDER BY priority DESC, name`
	cols := []string{"name", "origin", "install_root", "custom", "priority", "status", "infohash"}
	snapshot := func(root, game string) string { return filepath.Join(root, game, "_vnet", "ProgramData", "Riot Games") }
	cafeRoot := func(t *testing.T) string {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(snapshot(root, "Riot Games"), 0o755))
		// "Game." cũng có bản chụp nhưng Windows hiểu tên đó là "Game": tenGameDungDuoc bỏ qua.
		require.NoError(t, os.MkdirAll(snapshot(root, "Game."), 0o755))
		return root
	}
	expectNames := func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(pluckSQL).WithArgs(true).
			WillReturnRows(sqlmock.NewRows(cols).
				AddRow("Audition", "local", "", nil, 0, "ready", "").AddRow("Game.", "hub", "", nil, 0, "ready", "ab").
				AddRow("Riot Games", "hub", "", nil, 198, "ready", "ab"))
	}
	expectClientRoot := func(mock sqlmock.Sqlmock, stored string) {
		rows := sqlmock.NewRows([]string{"group_name", "key", "value"})
		if stored != "" {
			rows.AddRow(GamesGroup, GameClientRootKey, stored)
		}
		mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs(GamesGroup).WillReturnRows(rows)
	}
	run := func(t *testing.T, cfg config.GameConfig, setup func(mock sqlmock.Sqlmock)) string {
		t.Helper()
		db, mock := newMockDB(t)
		setup(mock)
		got := NewGameService(db, cfg).RiotMetadataSource()
		assert.NoError(t, mock.ExpectationsWereMet())
		return got
	}
	// runNoSettings: không có bản chụp nào thì không được đọc cài đặt games (mỗi nhịp tim, mỗi máy).
	// sqlmock không báo truy vấn ngoài dự kiến, nên đặt sẵn câu đọc cài đặt: nó phải là câu đầu tiên còn nguyên.
	runNoSettings := func(t *testing.T, root string) string {
		t.Helper()
		db, mock := newMockDB(t)
		expectNames(mock)
		expectClientRoot(mock, "")
		got := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: root}).RiotMetadataSource()
		assert.ErrorContains(t, mock.ExpectationsWereMet(), "system_settings", "không được đọc cài đặt games")
		return got
	}

	t.Run("có bản chụp", func(t *testing.T) {
		got := run(t, config.GameConfig{Role: config.GameRoleCafe, Root: cafeRoot(t)}, func(mock sqlmock.Sqlmock) {
			expectNames(mock)
			expectClientRoot(mock, `"E:\\Game Disk\\"`)
		})
		assert.Equal(t, `E:\Game Disk\Riot Games\_vnet\ProgramData\Riot Games`, got)
	})
	t.Run("client_root trống: gốc mặc định", func(t *testing.T) {
		got := run(t, config.GameConfig{Role: config.GameRoleCafe, Root: cafeRoot(t)}, func(mock sqlmock.Sqlmock) {
			expectNames(mock)
			expectClientRoot(mock, "")
		})
		assert.Equal(t, `D:\Games\Riot Games\_vnet\ProgramData\Riot Games`, got)
	})
	t.Run("chưa có bản chụp: rỗng, không đọc cài đặt", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "Riot Games", "_vnet"), 0o755))
		assert.Empty(t, runNoSettings(t, root))
	})
	t.Run("bản chụp là tệp: rỗng", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Dir(snapshot(root, "Riot Games")), 0o755))
		require.NoError(t, os.WriteFile(snapshot(root, "Riot Games"), nil, 0o644))
		assert.Empty(t, runNoSettings(t, root))
	})
	t.Run("bản chụp là liên kết: rỗng, như máy trạm từ chối", func(t *testing.T) {
		root, target := t.TempDir(), t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Dir(snapshot(root, "Riot Games")), 0o755))
		if err := os.Symlink(target, snapshot(root, "Riot Games")); err != nil {
			t.Skipf("không tạo được liên kết: %v", err)
		}
		assert.Empty(t, runNoSettings(t, root))
	})
	t.Run("master: không chạm DB", func(t *testing.T) {
		db, mock := newMockDB(t)
		// sqlmock không báo truy vấn ngoài dự kiến, nên đặt sẵn câu đọc tên: nó phải còn nguyên.
		expectNames(mock)
		assert.Empty(t, NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: cafeRoot(t)}).RiotMetadataSource())
		assert.Error(t, mock.ExpectationsWereMet(), "không được đọc danh sách game")
	})
	t.Run("không có GAME_ROOT: game tải vào thư mục quán chọn", func(t *testing.T) {
		got := run(t, config.GameConfig{Role: config.GameRoleCafe}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(pluckSQL).WithArgs(true).
				WillReturnRows(sqlmock.NewRows(cols).
					AddRow("Audition", "local", "", nil, 0, "ready", "").
					AddRow("Riot Games", "hub", cafeRoot(t), `{"client_root":"F:\\Games"}`, 198, "ready", "ab"))
		})
		assert.Equal(t, `F:\Games\Riot Games\_vnet\ProgramData\Riot Games`, got, "máy trạm thấy theo gốc riêng của game")
	})
	t.Run("lỗi DB: rỗng", func(t *testing.T) {
		got := run(t, config.GameConfig{Role: config.GameRoleCafe, Root: cafeRoot(t)}, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(pluckSQL).WithArgs(true).WillReturnError(errors.New("db down"))
		})
		assert.Empty(t, got)
	})
	// Gói mới tải lần đầu chưa xong (bản chụp _vnet đã có vì torrent ghi tệp từ đầu): chưa dùng, gói cũ giữ metadata.
	t.Run("game Hub chưa tải xong bản đầu: bỏ", func(t *testing.T) {
		db, mock := newMockDB(t)
		mock.ExpectQuery(pluckSQL).WithArgs(true).WillReturnRows(sqlmock.NewRows(cols).
			AddRow("Lien Minh Huyen Thoai", "hub", "", nil, 198, "downloading", "").
			AddRow("Riot Games", "hub", "", nil, 0, "ready", "ab"))
		expectClientRoot(mock, `"E:\\Games"`)
		root := cafeRoot(t)
		require.NoError(t, os.MkdirAll(snapshot(root, "Lien Minh Huyen Thoai"), 0o755))
		got := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: root}).RiotMetadataSource()
		assert.Equal(t, `E:\Games\Riot Games\_vnet\ProgramData\Riot Games`, got)
	})
}

// Tách gói Riot: quán có "Lien Minh Huyen Thoai" (LMHT + ĐTCL) và "VALORANT", mỗi gói một bản chụp. Máy chủ gộp hai bản chụp,
// đã đổi đường dẫn master sang thư mục máy trạm thấy, vào <gốc>\.vnet-riot và gửi thư mục đó cho máy trạm.
func TestGameService_RiotMetadataSource_MergesPackages(t *testing.T) {
	root := t.TempDir()
	put := func(game, rel, data string) {
		p := filepath.Join(root, game, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(data), 0o644))
	}
	const meta = "_vnet/ProgramData/Riot Games/"
	put("Lien Minh Huyen Thoai", "_vnet/master_game_dir.txt", `D:\Lien Minh Huyen Thoai`)
	put("Lien Minh Huyen Thoai", meta+"RiotClientInstalls.json", `{"rc_default": "D:/Lien Minh Huyen Thoai/Riot Client/RiotClientServices.exe"}`)
	put("Lien Minh Huyen Thoai", meta+"Metadata/Riot Client/Riot Client.ok", "rc-lol")
	put("Lien Minh Huyen Thoai", meta+"Metadata/league_of_legends.live/league_of_legends.live.product_settings.yaml",
		"product_install_full_path: \"D:/Lien Minh Huyen Thoai/League of Legends\"\n")
	put("VALORANT", "_vnet/master_game_dir.txt", `D:\VALORANT`)
	put("VALORANT", meta+"RiotClientInstalls.json", `{"rc_default": "D:/VALORANT/Riot Client/RiotClientServices.exe"}`)
	put("VALORANT", meta+"Metadata/Riot Client/Riot Client.ok", "rc-val")
	put("VALORANT", meta+"Metadata/valorant.live/valorant.live.product_settings.yaml", "product_install_full_path: \"D:/VALORANT/VALORANT/live\"\n")
	put("VALORANT", meta+"Metadata/valorant.live/valorant.live.db", "SQLite\x00D:/VALORANT\x00")

	expect := func(mock sqlmock.Sqlmock, valStatus string) {
		mock.ExpectQuery(`SELECT "name","origin","install_root","custom","priority","status","infohash" FROM "games"`).WithArgs(true).
			WillReturnRows(sqlmock.NewRows([]string{"name", "origin", "install_root", "custom", "priority", "status", "infohash"}).
				AddRow("Lien Minh Huyen Thoai", "hub", "", nil, 198, "ready", "a1").
				AddRow("VALORANT", "hub", "", `{"client_root":"F:\\Games"}`, 192, valStatus, "b1"))
		mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs(GamesGroup).
			WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}).AddRow(GamesGroup, GameClientRootKey, `"E:\\Games"`))
	}
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: root})
	expect(mock, "ready")
	got := svc.RiotMetadataSource()
	require.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, `E:\Games\.vnet-riot\_vnet\ProgramData\Riot Games`, got)

	merged := filepath.Join(root, ".vnet-riot", "_vnet", "ProgramData", "Riot Games")
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(merged, filepath.FromSlash(rel)))
		require.NoError(t, err, rel)
		return string(b)
	}
	assert.Equal(t, `{"rc_default": "E:/Games/Lien Minh Huyen Thoai/Riot Client/RiotClientServices.exe"}`, read("RiotClientInstalls.json"),
		"Riot Client của gói đầu (priority cao hơn), đã đổi sang đường dẫn máy trạm")
	assert.Equal(t, "rc-lol", read("Metadata/Riot Client/Riot Client.ok"))
	assert.Contains(t, read("Metadata/league_of_legends.live/league_of_legends.live.product_settings.yaml"), `"E:/Games/Lien Minh Huyen Thoai/League of Legends"`)
	assert.Contains(t, read("Metadata/valorant.live/valorant.live.product_settings.yaml"), `"F:/Games/VALORANT/VALORANT/live"`,
		"VALORANT theo gốc máy trạm riêng của nó")
	assert.Equal(t, "SQLite\x00D:/VALORANT\x00", read("Metadata/valorant.live/valorant.live.db"), "tệp nhị phân chép nguyên")
	assert.NoFileExists(t, filepath.Join(root, ".vnet-riot", "_vnet", "master_game_dir.txt"), "máy trạm không đổi đường dẫn lần nữa")

	// Nhịp tim kế tiếp trong riotMergeEvery: không đọc lại đĩa, cùng giá trị.
	expect(mock, "ready")
	require.NoError(t, os.WriteFile(filepath.Join(root, "VALORANT", "_vnet", "ProgramData", "Riot Games", "Metadata", "valorant.live", "valorant.live.ok"), []byte("moi"), 0o644))
	assert.Equal(t, got, svc.RiotMetadataSource())
	assert.NoFileExists(t, filepath.Join(merged, "Metadata", "valorant.live", "valorant.live.ok"))

	// Gói VALORANT đang tải bản mới: giữ bản gộp như cũ dù đã quá hạn.
	old := riotMergeEvery
	riotMergeEvery = 0
	t.Cleanup(func() { riotMergeEvery = old })
	expect(mock, "downloading")
	assert.Equal(t, got, svc.RiotMetadataSource())
	assert.NoFileExists(t, filepath.Join(merged, "Metadata", "valorant.live", "valorant.live.ok"))

	// Tải xong: gộp lại.
	expect(mock, "ready")
	assert.Equal(t, got, svc.RiotMetadataSource())
	assert.Equal(t, "moi", read("Metadata/valorant.live/valorant.live.ok"))
	require.NoError(t, mock.ExpectationsWereMet())
}

// ---------------------------------------------------------------- vòng tải game ở quán

// expectGameUpdate: GORM bọc mỗi lệnh ghi trong một giao dịch.
func expectGameUpdate(mock sqlmock.Sqlmock, sql string, args ...driver.Value) {
	mock.ExpectBegin()
	e := mock.ExpectExec(sql)
	if len(args) > 0 {
		e = e.WithArgs(args...)
	}
	e.WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

const nextInstallSQL = `SELECT \* FROM "games" WHERE enabled = \$1 AND remote_infohash <> ''`

var gameCols = []string{"id", "name", "enabled", "auto_update", "priority", "infohash", "remote_infohash", "status"}

func gameRow(id, name string, autoUpdate bool, priority int, infohash, remote, status string) []driver.Value {
	return []driver.Value{id, name, true, autoUpdate, priority, infohash, remote, status}
}

// pickInstall chạy nextInstall với các dòng game và khung giờ cho trước.
func pickInstall(t *testing.T, svc *GameService, mock sqlmock.Sqlmock, window string, now time.Time, rows ...[]driver.Value) *model.Game {
	t.Helper()
	r := sqlmock.NewRows(gameCols)
	for _, row := range rows {
		r.AddRow(row...)
	}
	mock.ExpectQuery(nextInstallSQL).WithArgs(true).WillReturnRows(r)
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}).AddRow("games", GameUpdateWindowKey, `"`+window+`"`))
	g := svc.nextInstall(now)
	require.NoError(t, mock.ExpectationsWereMet())
	return g
}

func TestNextInstall_KhungGioVaTuCapNhat(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 10, 7, h, m, 0, 0, time.Local) }
	outdated := func(auto bool, status string) []driver.Value {
		return gameRow("g1", "lol", auto, 0, "old", "new", status)
	}
	upToDate := func(auto bool, status string) []driver.Value {
		return gameRow("g1", "lol", auto, 0, "same", "same", status)
	}
	cases := []struct {
		name   string
		now    time.Time
		row    []driver.Value
		picked bool
	}{
		{"tự cập nhật, trong khung giờ", at(3, 0), outdated(true, model.GameStatusReady), true},
		{"tự cập nhật, NGOÀI khung giờ", at(15, 0), outdated(true, model.GameStatusReady), false},
		{"tắt tự cập nhật", at(3, 0), outdated(false, model.GameStatusReady), false},
		// Người quản trị bấm "tải ngay": bỏ qua cả hai.
		{"queued (bấm tay), ngoài khung giờ", at(15, 0), outdated(true, model.GameStatusQueued), true},
		{"queued (bấm tay), tắt tự cập nhật", at(15, 0), outdated(false, model.GameStatusQueued), true},
		// Lần tải dở bị cắt khi máy chủ dừng được recoverDownloading đưa về not_installed, không phải queued:
		// nó phải theo đúng khung giờ như mọi lần tự cập nhật.
		{"tải dở sau khi khởi động lại, ngoài khung giờ", at(15, 0), outdated(true, model.GameStatusNotInstalled), false},
		{"tải dở sau khi khởi động lại, trong khung giờ", at(3, 0), outdated(true, model.GameStatusNotInstalled), true},
		// Game đã đúng bản master: không có gì để cập nhật, dù tự cập nhật bật và đang trong khung giờ.
		{"đã đúng bản, ready", at(3, 0), upToDate(true, model.GameStatusReady), false},
		{"đã đúng bản, ready, bấm tay", at(15, 0), upToDate(false, model.GameStatusQueued), true},
		// Kiểm tra lại bị lỗi (master tắt, mạng đứt…): failInstall hứa tự thử lại nên phải thử — không lệ thuộc
		// tự cập nhật hay khung giờ vì chẳng có bản mới nào để tải, và lần đó do người quản trị bấm.
		{"đã đúng bản, kiểm tra lại lỗi", at(15, 0), upToDate(false, model.GameStatusError), true},
		// Còn game chờ bản mới mà lỗi thì vẫn theo luật tự cập nhật; tắt tự cập nhật thì chờ người bấm tay
		// (failInstall nói đúng điều đó).
		{"chờ bản mới, lỗi, tự cập nhật bật, trong khung giờ", at(3, 0), outdated(true, model.GameStatusError), true},
		{"chờ bản mới, lỗi, tắt tự cập nhật", at(3, 0), outdated(false, model.GameStatusError), false},
		{"chờ bản mới, lỗi, ngoài khung giờ", at(15, 0), outdated(true, model.GameStatusError), false},
	}
	for _, c := range cases {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
		g := pickInstall(t, svc, mock, "02:00-08:00", c.now, c.row)
		assert.Equal(t, c.picked, g != nil, c.name)
	}
}

func TestNextInstall_UuTienCaoTruoc(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	g := pickInstall(t, svc, mock, "", time.Now(),
		gameRow("g1", "low", true, 1, "a", "b", model.GameStatusReady),
		gameRow("g2", "high", true, 9, "a", "b", model.GameStatusReady))
	require.NotNil(t, g)
	assert.Equal(t, "high", g.Name)
}

// Một game tải lỗi không được tải lại ngay (vòng nóng) mà chờ giãn dần; game khác vẫn được làm;
// bản mới của master hoặc lệnh bấm tay xoá thời gian chờ.
func TestInstallBackoff(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, StallTimeout: 10 * time.Minute})
	now := time.Date(2026, 10, 7, 3, 0, 0, 0, time.Local)

	bad := model.Game{ID: "g1", Name: "bad", RemoteInfohash: "v4"}
	expectGameUpdate(mock, `UPDATE "games" SET`)
	svc.failInstall(bad, gameupdate.ErrStalled, now)
	require.NoError(t, mock.ExpectationsWereMet())

	rows := func() [][]driver.Value {
		return [][]driver.Value{
			gameRow("g1", "bad", true, 9, "v3", "v4", model.GameStatusError),
			gameRow("g2", "other", true, 1, "x", "y", model.GameStatusReady),
		}
	}
	g := pickInstall(t, svc, mock, "", now.Add(time.Minute), rows()...)
	require.NotNil(t, g)
	assert.Equal(t, "other", g.Name, "game lỗi đang chờ, game khác vẫn được tải dù ưu tiên thấp hơn")

	g = pickInstall(t, svc, mock, "", now.Add(retryDelay(1)+time.Second), rows()...)
	require.NotNil(t, g)
	assert.Equal(t, "bad", g.Name, "hết thời gian chờ thì thử lại")

	// Bản mới trên master: tính lại từ đầu.
	r := rows()
	r[0][6] = "v5"
	g = pickInstall(t, svc, mock, "", now.Add(time.Minute), r...)
	require.NotNil(t, g)
	assert.Equal(t, "bad", g.Name, "bản mới thay thế lượt lỗi")

	// Bấm tay bỏ qua thời gian chờ.
	r = rows()
	r[0][7] = model.GameStatusQueued
	g = pickInstall(t, svc, mock, "", now.Add(time.Minute), r...)
	require.NotNil(t, g)
	assert.Equal(t, "bad", g.Name)
}

// Game đã đúng bản master mà lần kiểm tra lại bị lỗi: nextInstall không còn bỏ rơi nó mãi mãi. Đo được trên
// hai quán thật: lỗi một lần là "error" vĩnh viễn dù thông báo hứa "Tự thử lại sau 5 phút".
func TestNextInstall_GameDungBanBiLoiThiThuLaiSauThoiGianCho(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	now := time.Date(2026, 10, 7, 15, 0, 0, 0, time.Local) // ngoài khung giờ 02:00-08:00
	row := gameRow("g1", "big", false, 0, "v6", "v6", model.GameStatusError)

	expectGameUpdate(mock, `UPDATE "games" SET`)
	svc.failInstall(model.Game{ID: "g1", Name: "big", Infohash: "v6", RemoteInfohash: "v6"}, errors.New("tải tệp torrent: connection refused"), now)
	require.NoError(t, mock.ExpectationsWereMet())

	assert.Nil(t, pickInstall(t, svc, mock, "02:00-08:00", now.Add(time.Minute), row), "đang chờ thử lại")
	g := pickInstall(t, svc, mock, "02:00-08:00", now.Add(retryDelay(1)+time.Second), row)
	require.NotNil(t, g, "hết thời gian chờ thì phải thử lại, không để error mãi")
	assert.Equal(t, "big", g.Name)
}

// chuaChuoi khớp tham số chuỗi có (hoặc không có) một đoạn cho trước.
type chuaChuoi struct {
	doan string
	co   bool
}

func (c chuaChuoi) Match(v driver.Value) bool {
	s, ok := v.(string)
	return ok && strings.Contains(s, c.doan) == c.co
}

// Thông báo lỗi chỉ được hứa "tự thử lại" khi nextInstall sẽ thật sự nhặt game đó lên.
func TestFailInstall_ChiHuaTuThuLaiKhiThatSuSeThuLai(t *testing.T) {
	cases := []struct {
		ten string
		g   model.Game
		hua bool
	}{
		{"đã đúng bản", model.Game{ID: "g1", Name: "a", Infohash: "h", RemoteInfohash: "h"}, true},
		{"đã đúng bản, tắt tự cập nhật", model.Game{ID: "g1", Name: "a", Infohash: "h", RemoteInfohash: "h", AutoUpdate: false}, true},
		{"chờ bản mới, tự cập nhật bật", model.Game{ID: "g1", Name: "a", Infohash: "old", RemoteInfohash: "new", AutoUpdate: true}, true},
		{"chưa cài, đã bấm Tải (có thư mục lưu)", model.Game{ID: "g1", Name: "a", RemoteInfohash: "new", AutoUpdate: true, InstallRoot: "/games"}, true},
		{"chưa cài, quán chưa bấm Tải", model.Game{ID: "g1", Name: "a", RemoteInfohash: "new", AutoUpdate: true}, false},
		{"chờ bản mới, tắt tự cập nhật", model.Game{ID: "g1", Name: "a", Infohash: "old", RemoteInfohash: "new"}, false},
	}
	for _, c := range cases {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
		expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`,
			chuaChuoi{"Tự thử lại", c.hua}, model.GameStatusError, anyTime{}, "g1")
		svc.failInstall(c.g, errors.New("lỗi bất kỳ"), time.Now())
		require.NoError(t, mock.ExpectationsWereMet(), c.ten)
		if !c.hua {
			// Không hứa thì phải chỉ đường: người quản trị chỉ còn cách bấm tay.
			db, mock = newMockDB(t)
			svc = NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
			expectGameUpdate(mock, `UPDATE "games" SET`, chuaChuoi{"Tải ngay", true}, model.GameStatusError, anyTime{}, "g1")
			svc.failInstall(c.g, errors.New("lỗi bất kỳ"), time.Now())
			require.NoError(t, mock.ExpectationsWereMet(), c.ten)
		}
	}
}

func TestRetryDelay(t *testing.T) {
	assert.Equal(t, 5*time.Minute, retryDelay(1))
	assert.Equal(t, 10*time.Minute, retryDelay(2))
	assert.Equal(t, 20*time.Minute, retryDelay(3))
	assert.Equal(t, time.Hour, retryDelay(6))
	assert.Equal(t, time.Hour, retryDelay(1000), "không tràn số")
}

// Lỗi treo phải ghi thông báo tiếng Việt rõ ràng, kèm bao lâu sẽ thử lại.
func TestFailInstall_ThongBaoTreo(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, StallTimeout: 10 * time.Minute})
	expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`,
		sqlmock.AnyArg(), model.GameStatusError, anyTime{}, "g1")
	svc.failInstall(model.Game{ID: "g1", Name: "lol", RemoteInfohash: "h"}, gameupdate.ErrStalled, time.Now())
	require.NoError(t, mock.ExpectationsWereMet())
}

// Master publish bản mới trong lúc đang tải bản cũ thì hủy lượt tải cũ; cùng bản hoặc game khác thì không.
func TestSupersede(t *testing.T) {
	db, _ := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	ctx, cancel := context.WithCancelCause(context.Background())
	svc.current = &installJob{name: "lol", infohash: "v4", cancel: cancel}

	svc.supersede("lol", "v4")
	svc.supersede("cs2", "v9")
	assert.NoError(t, ctx.Err(), "cùng bản hoặc game khác không hủy")

	svc.supersede("lol", "v5")
	require.Error(t, ctx.Err())
	assert.ErrorIs(t, context.Cause(ctx), errSuperseded)
}

// ---------------------------------------------------------------- phục hồi sau khi dừng giữa chừng

// Lần tải dở bị cắt không được thành "queued": queued là lệnh bấm tay và bỏ qua khung giờ.
func TestRecoverDownloading(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})

	// Game đã có đúng bản của master (chỉ kiểm tra lại bị ngắt): dữ liệu còn trọn, giữ ready.
	expectGameUpdate(mock, `UPDATE "games" SET "status"=\$1,"updated_at"=\$2 WHERE status = \$3 AND infohash <> '' AND infohash = remote_infohash`,
		model.GameStatusReady, anyTime{}, model.GameStatusDownloading)
	// Còn lại là đang cập nhật dở: thư mục có thể đã bị ghi đè một phần, chưa chạy được.
	expectGameUpdate(mock, `UPDATE "games" SET "progress"=\$1,"status"=\$2,"updated_at"=\$3 WHERE status = \$4`,
		0, model.GameStatusNotInstalled, anyTime{}, model.GameStatusDownloading)
	svc.recoverDownloading()
	assert.NoError(t, mock.ExpectationsWereMet())
}

// publishedTorrent dựng một .torrent thật để loadPublished đọc được.
func publishedTorrent(t *testing.T, dir string) []byte {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.bin"), []byte("hello game"), 0o644))
	mi, err := gameupdate.BuildTorrent(dir, filepath.Base(dir))
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, mi.Write(&buf))
	return buf.Bytes()
}

// master tắt giữa lúc băm để lại "publishing" và không còn gì gỡ: game đã publish phải về "ready".
func TestRecoverPublishing(t *testing.T) {
	raw := publishedTorrent(t, filepath.Join(t.TempDir(), "Game"))
	cols := []string{"id", "name", "version", "status"}
	const publishingSQL = `SELECT \* FROM "games" WHERE status = \$1`

	t.Run("đã có bản publish và .torrent: về ready, xoá lỗi", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
		mock.ExpectQuery(publishingSQL).WithArgs(model.GameStatusPublishing).
			WillReturnRows(sqlmock.NewRows(cols).AddRow("g1", "Game", 3, model.GameStatusPublishing))
		mock.ExpectQuery(`SELECT \* FROM "game_publishes" WHERE game_id = \$1 AND version = \$2`).WithArgs("g1", 3, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "game_id", "version", "torrent"}).AddRow("p1", "g1", 3, raw))
		expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`,
			"", model.GameStatusReady, anyTime{}, "g1")
		svc.recoverPublishing()
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("chưa từng publish: not_installed để publishTick làm như thường", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
		mock.ExpectQuery(publishingSQL).WithArgs(model.GameStatusPublishing).
			WillReturnRows(sqlmock.NewRows(cols).AddRow("g1", "Game", 0, model.GameStatusPublishing))
		expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`,
			"", model.GameStatusNotInstalled, anyTime{}, "g1")
		svc.recoverPublishing()
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("thiếu .torrent: lỗi CÓ lời giải thích, không để error rỗng", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
		mock.ExpectQuery(publishingSQL).WithArgs(model.GameStatusPublishing).
			WillReturnRows(sqlmock.NewRows(cols).AddRow("g1", "Game", 3, model.GameStatusPublishing))
		mock.ExpectQuery(`SELECT \* FROM "game_publishes"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1,"status"=\$2`,
			sqlmock.AnyArg(), model.GameStatusError, anyTime{}, "g1")
		svc.recoverPublishing()
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// Lỗi đọc thư mục tạm thời: thư mục trở lại như bản đã publish thì game phải về "ready".
func TestPublishTick_GoLoiTamThoi(t *testing.T) {
	root := t.TempDir()
	publishedTorrent(t, filepath.Join(root, "Game"))
	fp, err := gameupdate.Fingerprint(filepath.Join(root, "Game"))
	require.NoError(t, err)
	cols := []string{"id", "name", "enabled", "version", "fingerprint", "status", "error"}
	const unsetSQL = `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4 AND status = \$5`

	run := func(t *testing.T, version int, fingerprint, status string) error {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root, StableFor: time.Hour})
		mock.ExpectQuery(`SELECT \* FROM "games" WHERE enabled = \$1`).WithArgs(true).
			WillReturnRows(sqlmock.NewRows(cols).AddRow("g1", "Game", true, version, fingerprint, status, "không đọc được thư mục: x"))
		expectGameUpdate(mock, unsetSQL, "", model.GameStatusReady, anyTime{}, "g1", model.GameStatusError)
		svc.publishTick(context.Background(), time.Now())
		return mock.ExpectationsWereMet()
	}

	assert.NoError(t, run(t, 2, fp, model.GameStatusError), "trùng bản đã publish: gỡ lỗi")
	assert.Error(t, run(t, 2, "khac", model.GameStatusError), "thư mục đã đổi: để publish xử lý, không gỡ")
	assert.Error(t, run(t, 0, fp, model.GameStatusError), "chưa từng publish thì không có gì để về")
	assert.Error(t, run(t, 2, fp, model.GameStatusReady), "đang tốt thì không cần chạm vào")
}

// riotMasterRoot dựng GAME_ROOT của master có game "Riot Games" (có RiotClientServices.exe nên
// publishTick chụp ProgramData) và trỏ %ProgramData% vào một thư mục tạm còn trống.
func riotMasterRoot(t *testing.T) (root, programData string) {
	t.Helper()
	root, programData = t.TempDir(), t.TempDir()
	exe := filepath.Join(root, "Riot Games", "Riot Client", "RiotClientServices.exe")
	require.NoError(t, os.MkdirAll(filepath.Dir(exe), 0o755))
	require.NoError(t, os.WriteFile(exe, []byte("exe"), 0o644))
	t.Setenv("ProgramData", programData)
	// Trên Windows thiếu classic thì chụp từ chối trước cả khi đọc ProgramData. Biến môi trường chỉ
	// được đọc lúc nạp gói, nên đặt thẳng cờ.
	classic := torrentFileIOClassic
	torrentFileIOClassic = true
	t.Cleanup(func() { torrentFileIOClassic = classic })
	return root, programData
}

func expectRiotGameRow(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`SELECT \* FROM "games" WHERE enabled = \$1`).WithArgs(true).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "enabled", "version", "status"}).
			AddRow("g1", "Riot Games", true, 0, model.GameStatusNotInstalled))
}

// Chụp ProgramData lỗi: game báo lỗi đọc được, và lượt này không fingerprint, không Observe, không publish.
func TestPublishTick_RiotCaptureErrorSetsError(t *testing.T) {
	root, _ := riotMasterRoot(t) // ProgramData không có "Riot Games"
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root, StableFor: time.Hour})
	expectRiotGameRow(mock)
	expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`,
		chuaChuoi{"không thấy", true}, model.GameStatusError, anyTime{}, "g1")

	svc.publishTick(context.Background(), time.Now())
	assert.NoError(t, mock.ExpectationsWereMet())
	assert.Nil(t, svc.stabilizers["Riot Games"], "chụp lỗi thì không Observe")
	assert.NoDirExists(t, filepath.Join(root, "Riot Games", "_vnet"), "chụp lỗi thì không ghi gì")
}

// Chụp xong thì bản chụp và bản ghi nằm trong thư mục game, rồi lượt đó fingerprint và Observe như thường.
func TestPublishTick_RiotCaptureThenObserve(t *testing.T) {
	root, programData := riotMasterRoot(t)
	installs := filepath.Join(programData, "Riot Games", "RiotClientInstalls.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(installs), 0o755))
	require.NoError(t, os.WriteFile(installs, []byte(`{}`), 0o644))
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root, StableFor: time.Hour})
	expectRiotGameRow(mock)

	now := time.Now()
	svc.publishTick(context.Background(), now)
	assert.NoError(t, mock.ExpectationsWereMet(), "chỉ có câu SELECT: không lỗi, chưa đứng yên đủ lâu để publish")
	game := filepath.Join(root, "Riot Games")
	assert.FileExists(t, filepath.Join(game, "_vnet", gameupdate.MasterDirRecord))
	assert.FileExists(t, filepath.Join(game, "_vnet", "ProgramData", "Riot Games", "RiotClientInstalls.json"))
	require.NotNil(t, svc.stabilizers["Riot Games"])
	// Chụp TRƯỚC fingerprint: lượt vừa rồi đã Observe dấu vân tay có bản chụp, nên sau StableFor nó
	// đứng yên. Đảo thứ tự thì dấu vân tay này là mới, Stabilizer đếm lại từ đầu.
	fp, err := gameupdate.Fingerprint(game)
	require.NoError(t, err)
	assert.True(t, svc.stabilizers["Riot Games"].Observe(fp, now.Add(time.Hour)))
}

// Riot chạy từ thư mục khác và chưa có bản chụp: không phải lỗi, thư mục vẫn đi tiếp như game thường.
func TestPublishTick_RiotElsewhereStillObserves(t *testing.T) {
	root, programData := riotMasterRoot(t)
	installs := filepath.Join(programData, "Riot Games", "RiotClientInstalls.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(installs), 0o755))
	require.NoError(t, os.WriteFile(installs, []byte(`{"rc_default": "E:/Other/Riot Client/RiotClientServices.exe"}`), 0o644))
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root, StableFor: time.Hour})
	expectRiotGameRow(mock)

	svc.publishTick(context.Background(), time.Now())
	assert.NoError(t, mock.ExpectationsWereMet(), "chỉ có câu SELECT: không ghi lỗi")
	assert.NoDirExists(t, filepath.Join(root, "Riot Games", "_vnet"))
	assert.NotNil(t, svc.stabilizers["Riot Games"], "vẫn fingerprint và Observe")
}

// Publish ngay cũng chụp trước tiên: chụp lỗi thì game báo đúng lỗi đó, không băm, không publish.
func TestPublishNow_RiotCaptureErrorSetsError(t *testing.T) {
	root, _ := riotMasterRoot(t) // ProgramData không có "Riot Games"
	db, mock := newMockDB(t)
	mock.MatchExpectationsInOrder(false) // luồng nền ghi lỗi song song với lần đọc lại cuối của PublishNow
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root})
	svc.runCtx, svc.engine = context.Background(), &gameupdate.Engine{} // lối lỗi không dùng tới engine
	const id = "11111111-1111-1111-1111-111111111111"
	const updateSQL = `UPDATE "games" SET "error"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4`
	load := func() {
		mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "enabled", "version", "status"}).
				AddRow(id, "Riot Games", true, 0, model.GameStatusNotInstalled))
	}
	load()
	expectGameUpdate(mock, updateSQL, "", model.GameStatusPublishing, anyTime{}, id)
	expectGameUpdate(mock, updateSQL, chuaChuoi{"không thấy", true}, model.GameStatusError, anyTime{}, id)
	load()

	_, err := svc.PublishNow(context.Background(), id)
	require.NoError(t, err)
	assert.Eventually(t, func() bool { return mock.ExpectationsWereMet() == nil }, 5*time.Second, 10*time.Millisecond)
	assert.NoDirExists(t, filepath.Join(root, "Riot Games", "_vnet"))
}

// Lần chụp gần nhất lỗi (có thể đã ghi/xoá dở bản chụp) thì publish() không băm, kể cả khi lượt kia
// đã chụp xong và fingerprint trước lỗi đó. Chụp thành công lại thì publish đi tiếp như thường.
func TestPublish_RefusesAfterFailedCapture(t *testing.T) {
	root, programData := riotMasterRoot(t) // ProgramData chưa có "Riot Games": chụp lỗi
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root})
	dir := filepath.Join(root, "Riot Games")
	g := model.Game{ID: "g1", Name: "Riot Games"}

	require.Error(t, svc.captureLauncherState(dir))
	err := svc.publish(context.Background(), g, dir, "fp")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "chưa trọn")
	assert.NoError(t, mock.ExpectationsWereMet(), "từ chối trước cả lần đọc lại DB, không băm")

	installs := filepath.Join(programData, "Riot Games", "RiotClientInstalls.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(installs), 0o755))
	require.NoError(t, os.WriteFile(installs, []byte(`{}`), 0o644))
	require.NoError(t, svc.captureLauncherState(dir))
	// Đi tiếp tới lần đọc lại DB; bản này đã publish nên dừng ở đó, không băm.
	mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "version", "fingerprint"}).AddRow("g1", "Riot Games", 1, "fp"))
	assert.NoError(t, svc.publish(context.Background(), g, dir, "fp"))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Riot chạy từ thư mục khác: thư mục là game thường, không cần classic, nên thiếu classic không được
// chặn nó. runtime.GOOS không giả được nên chỉ trên Windows test này kiểm thứ tự; nơi khác lời từ
// chối classic không bao giờ chạy và test chỉ còn kiểm đường ErrRiotElsewhere.
func TestCaptureLauncherState_RiotElsewhereBeforeClassic(t *testing.T) {
	root, programData := riotMasterRoot(t)
	torrentFileIOClassic = false // riotMasterRoot đã hẹn trả lại giá trị cũ
	installs := filepath.Join(programData, "Riot Games", "RiotClientInstalls.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(installs), 0o755))
	require.NoError(t, os.WriteFile(installs, []byte(`{"rc_default": "E:/Other/Riot Client/RiotClientServices.exe"}`), 0o644))
	db, _ := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: root})
	dir := filepath.Join(root, "Riot Games")

	assert.NoError(t, svc.captureLauncherState(dir))
	assert.NoDirExists(t, filepath.Join(dir, "_vnet"))
}

func TestSetError_KhongBaoGioRong(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{})
	expectGameUpdate(mock, `UPDATE "games" SET "error"=\$1`,
		"lỗi không rõ nguyên nhân, xem nhật ký máy chủ", model.GameStatusError, anyTime{}, "g1")
	svc.setError("g1", "  ")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// ---------------------------------------------------------------- id không hợp lệ

func TestGameService_IdKhongPhaiUUID(t *testing.T) {
	db, mock := newMockDB(t)
	master := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
	cafe := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})

	_, err := master.Update("abc", &UpdateGameRequest{})
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	assert.ErrorIs(t, master.Delete("abc"), gorm.ErrRecordNotFound)
	_, err = master.PublishNow(context.Background(), "abc")
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	assert.ErrorIs(t, cafe.SyncNow("abc"), gorm.ErrRecordNotFound)
	assert.NoError(t, mock.ExpectationsWereMet(), "không được chạm DB")
}

// Game Hub mới vào catalog không tự tải: quán phải bấm Tải (chọn thư mục lưu). Đã bấm rồi thì như game đã có.
func TestNextInstall_GameChuaBamTaiKhongTuTai(t *testing.T) {
	cols := append(append([]string{}, gameCols...), "install_root")
	pick := func(installRoot string, status string) *model.Game {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
		mock.ExpectQuery(nextInstallSQL).WithArgs(true).WillReturnRows(sqlmock.NewRows(cols).
			AddRow("g1", "moi", true, true, 0, "", "new", status, installRoot))
		mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
			WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}))
		g := svc.nextInstall(time.Now())
		require.NoError(t, mock.ExpectationsWereMet())
		return g
	}
	assert.Nil(t, pick("", model.GameStatusNotInstalled), "chưa bấm Tải: chờ quán chọn, dù tự cập nhật bật")
	assert.NotNil(t, pick(`E:\Games`, model.GameStatusNotInstalled), "đã bấm Tải rồi bị ngắt: tải tiếp")
	assert.NotNil(t, pick("", model.GameStatusQueued), "bấm Tải ngay thì chạy")
}

// Bấm Tải chọn thư mục lưu: tự tạo thư mục, không ghi đè thư mục đã có dữ liệu hay liên kết, không dời game đã tải.
func TestSyncNowTo_ThuMucLuu(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	const syncSQL = `UPDATE "games" SET "install_root"=\$1,"status"=\$2,"updated_at"=\$3 WHERE id = \$4 AND status <> \$5`
	cafe := func(root string) (*GameService, sqlmock.Sqlmock) {
		db, mock := newMockDB(t)
		return NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, Root: root}), mock
	}
	game := func(mock sqlmock.Sqlmock, infohash, installRoot string) {
		mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).WillReturnRows(
			sqlmock.NewRows([]string{"id", "name", "origin", "infohash", "install_root"}).AddRow(id, "Dota 2", model.GameOriginHub, infohash, installRoot))
	}
	real := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		require.NoError(t, err)
		return r
	}

	t.Run("không có thư mục chung, không chọn: báo chọn thư mục", func(t *testing.T) {
		svc, mock := cafe("")
		game(mock, "", "")
		assert.ErrorIs(t, svc.SyncNowTo(id, ""), ErrGameNoFolder)
		assert.NoError(t, mock.ExpectationsWereMet(), "không được xếp hàng")
	})
	t.Run("thư mục chưa có thì tạo rồi lưu", func(t *testing.T) {
		svc, mock := cafe("")
		dest := filepath.Join(t.TempDir(), "Games moi")
		game(mock, "", "")
		expectGameUpdate(mock, syncSQL, real(filepath.Dir(dest))+string(filepath.Separator)+"Games moi", model.GameStatusQueued, anyTime{}, id, model.GameStatusDownloading)
		require.NoError(t, svc.SyncNowTo(id, " "+dest+" "))
		assert.DirExists(t, dest)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("đường dẫn tương đối hay gốc ổ đĩa: từ chối", func(t *testing.T) {
		for _, p := range []string{"Games", string(filepath.Separator)} {
			svc, mock := cafe("")
			game(mock, "", "")
			assert.Error(t, svc.SyncNowTo(id, p), p)
			assert.NoError(t, mock.ExpectationsWereMet())
		}
	})
	t.Run("thư mục game ở chỗ mới đã có dữ liệu: từ chối", func(t *testing.T) {
		svc, mock := cafe("")
		root := t.TempDir()
		writeEmpty(t, root, "Dota 2/_kz/KZ_Dota2.exe")
		game(mock, "", "")
		assert.ErrorContains(t, svc.SyncNowTo(id, root), "đã có dữ liệu")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("thư mục game ở chỗ mới là liên kết: từ chối", func(t *testing.T) {
		svc, mock := cafe("")
		root, kz := t.TempDir(), t.TempDir()
		if err := os.Symlink(kz, filepath.Join(root, "Dota 2")); err != nil {
			t.Skipf("không tạo được liên kết: %v", err)
		}
		game(mock, "", "")
		assert.ErrorContains(t, svc.SyncNowTo(id, root), "không phải thư mục thường")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("vẫn chỗ cũ: tải tiếp dù thư mục game đã có dữ liệu", func(t *testing.T) {
		root := real(t.TempDir())
		writeEmpty(t, root, "Dota 2/game/dota.exe")
		svc, mock := cafe("")
		game(mock, "", root)
		expectGameUpdate(mock, syncSQL, root, model.GameStatusQueued, anyTime{}, id, model.GameStatusDownloading)
		require.NoError(t, svc.SyncNowTo(id, root))
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("game đã tải xong trong thư mục chung từ trước khi có install_root: chọn đúng thư mục chung là kiểm lại", func(t *testing.T) {
		root := real(t.TempDir())
		writeEmpty(t, root, "Dota 2/game/dota.exe")
		svc, mock := cafe(root)
		game(mock, "h", "")
		expectGameUpdate(mock, syncSQL, root, model.GameStatusQueued, anyTime{}, id, model.GameStatusDownloading)
		require.NoError(t, svc.SyncNowTo(id, root))
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	t.Run("game chưa tải bao giờ, chọn thư mục chung mà đã có thư mục cùng tên: từ chối", func(t *testing.T) {
		// Thư mục đó có thể là bản Kzone hay thư mục của game cục bộ: engine xoá mọi tệp không thuộc game.
		root := real(t.TempDir())
		writeEmpty(t, root, "Dota 2/_kz/KZ_Dota2.exe")
		svc, mock := cafe(root)
		game(mock, "", "")
		assert.ErrorContains(t, svc.SyncNowTo(id, root), "đã có dữ liệu")
		assert.NoError(t, mock.ExpectationsWereMet(), "không được xếp hàng")
	})
	t.Run("game đã tải xong ở chỗ khác: không dời", func(t *testing.T) {
		svc, mock := cafe("")
		game(mock, "h", real(t.TempDir()))
		assert.ErrorContains(t, svc.SyncNowTo(id, t.TempDir()), "không dời")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
	// Tách gói Riot ở quán tải qua relay: quán dời thư mục VALORANT của gói cũ sang E:\Games\VALORANT rồi tích "Dùng dữ liệu có
	// sẵn". Engine băm lại và chỉ tải phần lệch.
	const localSQL = `SELECT "name","custom" FROM "games" WHERE origin = \$1`
	t.Run("đã có dữ liệu, tích Dùng dữ liệu có sẵn: nhận", func(t *testing.T) {
		svc, mock := cafe("")
		root := real(t.TempDir())
		writeEmpty(t, root, "Dota 2/game/dota.exe")
		game(mock, "", "")
		mock.ExpectQuery(localSQL).WithArgs(model.GameOriginLocal).WillReturnRows(sqlmock.NewRows([]string{"name", "custom"}).
			AddRow("Audition", `{"folder":"Audition VN"}`))
		expectGameUpdate(mock, syncSQL, root, model.GameStatusQueued, anyTime{}, id, model.GameStatusDownloading)
		require.NoError(t, svc.SyncNowWith(id, root, true))
		assert.NoError(t, mock.ExpectationsWereMet())
		assert.FileExists(t, filepath.Join(root, "Dota 2", "game", "dota.exe"), "không xoá gì lúc nhận")
	})
	t.Run("thư mục của game cục bộ: từ chối dù đã tích", func(t *testing.T) {
		svc, mock := cafe("")
		root := real(t.TempDir())
		writeEmpty(t, root, "Dota 2/_kz/KZ_Dota2.exe")
		game(mock, "", "")
		mock.ExpectQuery(localSQL).WithArgs(model.GameOriginLocal).WillReturnRows(sqlmock.NewRows([]string{"name", "custom"}).
			AddRow("Dota 2 KZ", `{"folder":"dota 2"}`))
		assert.ErrorContains(t, svc.SyncNowWith(id, root, true), "game cục bộ Dota 2 KZ")
		assert.NoError(t, mock.ExpectationsWereMet(), "không được xếp hàng")
	})
	t.Run("liên kết: từ chối dù đã tích", func(t *testing.T) {
		svc, mock := cafe("")
		root, kz := t.TempDir(), t.TempDir()
		if err := os.Symlink(kz, filepath.Join(root, "Dota 2")); err != nil {
			t.Skipf("không tạo được liên kết: %v", err)
		}
		game(mock, "", "")
		assert.ErrorContains(t, svc.SyncNowWith(id, root, true), "không phải thư mục thường")
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// Menu máy trạm: game Hub tải vào thư mục khác thư mục chung thì máy trạm mở đúng đường dẫn đó; quán đặt riêng thì thắng.
func TestGocMayTram(t *testing.T) {
	svc := NewGameService(nil, config.GameConfig{Role: config.GameRoleCafe, Root: "/srv/games"})
	assert.Empty(t, svc.gocMayTram(&model.Game{}), "game cũ: theo ổ chung")
	assert.Empty(t, svc.gocMayTram(&model.Game{InstallRoot: "/srv/games"}), "chọn đúng thư mục chung: theo ổ chung")
	assert.Equal(t, "/data/games", svc.gocMayTram(&model.Game{InstallRoot: "/data/games"}))
	assert.Equal(t, `F:\Games`, svc.gocMayTram(&model.Game{InstallRoot: "/data/games", Custom: model.GameCustom{ClientRoot: `F:\Games`}}))
	noRoot := NewGameService(nil, config.GameConfig{Role: config.GameRoleCafe})
	assert.Equal(t, "/data/games", noRoot.gocMayTram(&model.Game{InstallRoot: "/data/games"}), "không có thư mục chung")
}

// SyncNow trên id hợp lệ nhưng không có game: 404, không phải thành công im lặng.
func TestSyncNow_IdKhongTonTai(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
	err := svc.SyncNow("11111111-1111-1111-1111-111111111111")
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	assert.True(t, errors.Is(err, gorm.ErrRecordNotFound))
	assert.NoError(t, mock.ExpectationsWereMet())
}

// ---------------------------------------------------------------- tên game hỏng bảng mã

// DB đang có tên "Li\uFFFDn Minh Huy?n Tho?i (Riot)": mất dấu tiếng Việt lúc tạo game qua đường mã hoá sai.
const tenHong = "Li\uFFFDn Minh Huy?n Tho?i (Riot)"

func TestKiemTraChuGame(t *testing.T) {
	for _, ok := range []string{
		"", "League of Legends", "Liên Minh Huyền Thoại (Riot)", "Đột Kích", "🎮 CS2", "Ắằẳẵặ ếềểễệ",
		"Lie\u0302n Minh", // dấu rời (NFD) là ký tự kết hợp, không phải ký tự điều khiển
		"  Game\n",        // khoảng trắng thừa khi dán bị cắt trước khi lưu
		"--launch-product=league_of_legends --patchlineoverride=live",
	} {
		assert.NoError(t, kiemTraChuGame("tên hiển thị", ok), ok)
	}
	for _, bad := range []string{tenHong, "\uFFFD", "a\xffb", "a\x00b", "a\tb", "a\x1bb", "a\x7fb", "a\u0085b"} {
		err := kiemTraChuGame("tên hiển thị", bad)
		require.Error(t, err, "%q", bad)
		assert.Contains(t, err.Error(), "tên hiển thị", "lỗi phải chỉ đúng trường")
	}
	err := kiemTraChuGame("tên hiển thị", tenHong)
	assert.Contains(t, err.Error(), "ký tự lỗi (mất dấu tiếng Việt do sai bảng mã), vui lòng nhập lại")
}

// masterRootCoGame dựng GAME_ROOT thật có sẵn thư mục "Game", vì Create kiểm thư mục trước khi ghi DB.
func masterRootCoGame(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "Game"), 0o755))
	return root
}

func TestGameService_Create_ChanTenHong(t *testing.T) {
	for _, c := range []struct {
		ten string
		req CreateGameRequest
		loi string
	}{
		{"tên hiển thị", CreateGameRequest{Name: "Game", DisplayName: tenHong}, "tên hiển thị có ký tự lỗi"},
		{"nhóm", CreateGameRequest{Name: "Game", Category: "Tr\uFFFD chơi"}, "nhóm có ký tự lỗi"},
		{"launcher", CreateGameRequest{Name: "Game", Launcher: "Bin/G\uFFFDme.exe"}, "launcher có ký tự lỗi"},
		{"tham số chạy", CreateGameRequest{Name: "Game", LaunchArgs: "--x=\uFFFD"}, "tham số chạy có ký tự lỗi"},
		{"không phải UTF-8", CreateGameRequest{Name: "Game", DisplayName: "a\xffb"}, "ký tự lỗi"},
		{"ký tự điều khiển", CreateGameRequest{Name: "Game", DisplayName: "a\x00b"}, "ký tự điều khiển"},
		{"tên game (slug) đã bị tenGameHopLe chặn", CreateGameRequest{Name: "G\uFFFDme"}, "tên game chỉ gồm"},
	} {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: masterRootCoGame(t)})
		_, err := svc.Create(&c.req)
		require.Error(t, err, c.ten)
		assert.Contains(t, err.Error(), c.loi, c.ten)
		assert.NoError(t, mock.ExpectationsWereMet(), c.ten+": không được ghi DB")
	}
}

func TestGameService_Create_TenTiengVietHopLeVanQua(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster, Root: masterRootCoGame(t)})
	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO "games"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(testUUID))
	mock.ExpectCommit()

	g, err := svc.Create(&CreateGameRequest{
		Name: "Game", DisplayName: "  Liên Minh Huyền Thoại (Riot) 🎮 ", Category: "Đột Kích",
		Launcher: "Bin/Game.exe", LaunchArgs: "--lang=vi_VN",
	})
	require.NoError(t, err)
	assert.Equal(t, "Liên Minh Huyền Thoại (Riot) 🎮", g.DisplayName)
	assert.Equal(t, "Đột Kích", g.Category)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGameService_Update_ChanTenHong(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	expectLoad := func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name"}).AddRow(id, "Game", "Game"))
	}
	for _, c := range []struct {
		ten string
		req UpdateGameRequest
		loi string
	}{
		{"tên hiển thị", UpdateGameRequest{DisplayName: strPtr(tenHong)}, "tên hiển thị có ký tự lỗi"},
		{"nhóm", UpdateGameRequest{Category: strPtr("Tr\uFFFD chơi")}, "nhóm có ký tự lỗi"},
		{"launcher", UpdateGameRequest{Launcher: strPtr("Bin/G\uFFFDme.exe")}, "launcher có ký tự lỗi"},
		{"tham số chạy", UpdateGameRequest{LaunchArgs: strPtr("--x=\uFFFD")}, "tham số chạy có ký tự lỗi"},
		{"ký tự điều khiển", UpdateGameRequest{DisplayName: strPtr("a\x00b")}, "ký tự điều khiển"},
	} {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
		expectLoad(mock)
		_, err := svc.Update(id, &c.req)
		require.Error(t, err, c.ten)
		assert.Contains(t, err.Error(), c.loi, c.ten)
		assert.NoError(t, mock.ExpectationsWereMet(), c.ten+": không được UPDATE")
	}

	t.Run("tiếng Việt hợp lệ vẫn lưu được", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
		expectLoad(mock)
		expectGameUpdate(mock, `UPDATE "games" SET "display_name"=\$1,"updated_at"=\$2 WHERE "id" = \$3`,
			"Liên Minh Huyền Thoại", anyTime{}, id)
		expectLoad(mock)
		_, err := svc.Update(id, &UpdateGameRequest{DisplayName: strPtr(" Liên Minh Huyền Thoại ")})
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("quán không sửa được tên nên không kiểm: hành vi cũ giữ nguyên", func(t *testing.T) {
		db, mock := newMockDB(t)
		svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
		expectLoad(mock)
		expectLoad(mock) // không có gì để UPDATE: chỉ đọc lại
		_, err := svc.Update(id, &UpdateGameRequest{DisplayName: strPtr(tenHong)})
		require.NoError(t, err)
		assert.NoError(t, mock.ExpectationsWereMet())
	})
}

// Dữ liệu cũ đã hỏng trong DB: menu hiện slug, không hiện tên có ký tự lỗi, và không đụng DB.
func TestGameService_Menu_TenHongHienSlug(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe})
	mock.ExpectQuery(`SELECT \* FROM "games" ORDER BY priority DESC, display_name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "display_name", "launcher", "enabled", "status"}).
			AddRow("LeagueOfLegends", tenHong, "Riot Client/RiotClientServices.exe", true, model.GameStatusReady).
			AddRow("DotKich", "Đột Kích", "Game.exe", true, model.GameStatusReady))
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}))

	menu, err := svc.Menu()
	require.NoError(t, err)
	require.Len(t, menu.Items, 2)
	assert.Equal(t, "LeagueOfLegends", menu.Items[0].DisplayName, "tên hỏng thì dùng slug")
	assert.Equal(t, "Đột Kích", menu.Items[1].DisplayName, "tên tốt giữ nguyên")
	assert.NoError(t, mock.ExpectationsWereMet(), "không ghi gì vào DB")
}

// pullCatalogVoi chạy pullCatalog với một master giả trả items; setup đặt các truy vấn DB mong đợi.
func pullCatalogVoi(t *testing.T, items []CatalogItem, setup func(mock sqlmock.Sqlmock)) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/game-catalog", r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"code": 0, "data": items})
	}))
	defer srv.Close()
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleCafe, UpstreamURL: srv.URL, CatalogKey: "k"})
	svc.http = http.DefaultClient // master giả nằm trên loopback, client thật của dịch vụ chặn loopback
	setup(mock)
	require.NoError(t, svc.pullCatalog(context.Background()))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestPullCatalog_KhongGhiDeTenTotBangTenHong(t *testing.T) {
	const selectSQL = `SELECT \* FROM "games" WHERE LOWER\(name\) = LOWER\(\$1\)`
	const updateKhongTen = `UPDATE "games" SET "category"=\$1,"icon"=\$2,"launch_args"=\$3,"launcher"=\$4,"menu_entries"=\$5,"remote_infohash"=\$6,"remote_relays"=\$7,"remote_trackers"=\$8,"remote_version"=\$9,"remote_webseeds"=\$10,"run_first"=\$11,"updated_at"=\$12 WHERE "id" = \$13`
	const updateCoTen = `UPDATE "games" SET "category"=\$1,"display_name"=\$2,"icon"=\$3,"launch_args"=\$4,"launcher"=\$5,"menu_entries"=\$6,"remote_infohash"=\$7,"remote_relays"=\$8,"remote_trackers"=\$9,"remote_version"=\$10,"remote_webseeds"=\$11,"run_first"=\$12,"updated_at"=\$13 WHERE "id" = \$14`
	item := func(ten string) []CatalogItem {
		return []CatalogItem{{Name: "lol", DisplayName: ten, Category: "Online", Launcher: "a.exe", Version: 2, Infohash: "h2"}}
	}
	existing := func(mock sqlmock.Sqlmock, ten string) {
		mock.ExpectQuery(selectSQL).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name"}).AddRow("g1", "lol", ten))
	}

	t.Run("master gửi tên hỏng, quán có tên tốt: giữ tên cũ", func(t *testing.T) {
		pullCatalogVoi(t, item(tenHong), func(mock sqlmock.Sqlmock) {
			existing(mock, "Liên Minh Huyền Thoại")
			expectGameUpdate(mock, updateKhongTen, "Online", "", "", "a.exe", nil, "h2", nil, nil, 2, nil, nil, anyTime{}, "g1")
		})
	})
	t.Run("master gửi tên tốt: cập nhật như cũ", func(t *testing.T) {
		pullCatalogVoi(t, item("Liên Minh Huyền Thoại (Riot)"), func(mock sqlmock.Sqlmock) {
			existing(mock, "Liên Minh Huyền Thoại")
			expectGameUpdate(mock, updateCoTen, "Online", "Liên Minh Huyền Thoại (Riot)", "", "", "a.exe", nil, "h2", nil, nil, 2, nil, nil, anyTime{}, "g1")
		})
	})
	t.Run("quán cũng đang có tên hỏng: nhận tên của master", func(t *testing.T) {
		pullCatalogVoi(t, item(tenHong), func(mock sqlmock.Sqlmock) {
			existing(mock, "Li\uFFFDn")
			expectGameUpdate(mock, updateCoTen, "Online", tenHong, "", "", "a.exe", nil, "h2", nil, nil, 2, nil, nil, anyTime{}, "g1")
		})
	})
	t.Run("quán chưa có game đó: nhận như cũ, Menu lo hiển thị", func(t *testing.T) {
		pullCatalogVoi(t, item(tenHong), func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(selectSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectBegin()
			args := make([]driver.Value, 29) // 29 cột của bảng games; chỉ name và display_name cần khớp
			for i := range args {
				args[i] = sqlmock.AnyArg()
			}
			args[0], args[1] = "lol", tenHong
			mock.ExpectQuery(`INSERT INTO "games"`).WithArgs(args...).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("g1"))
			mock.ExpectCommit()
		})
	})
}

// ---------------------------------------------------------------- icon và mục menu riêng

func TestGameService_Menu_MucRiengVaIcon(t *testing.T) {
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})

	mock.ExpectQuery(`SELECT \* FROM "games" ORDER BY priority DESC, display_name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "display_name", "category", "launcher", "launch_args", "icon", "menu_entries", "enabled", "version", "status"}).
			AddRow("Riot Games", "Liên Minh Huyền Thoại", "Online", "Riot Client/RiotClientServices.exe", "--launch-product=league_of_legends",
				"League of Legends/LeagueClient.exe", nil, true, 3, model.GameStatusReady).
			// Mục riêng thay cho launcher của game, kể cả khi game không có launcher; mục thiếu launcher bị bỏ.
			AddRow("LibreOffice", "LibreOffice", "Ứng dụng", "", "", "",
				`[{"display_name":"Word","launcher":"program/swriter.exe"},{"display_name":"Hỏng","launcher":""},{"display_name":"Excel","launcher":"program/scalc.exe","launch_args":"--calc","icon":"program/x.ico"}]`,
				true, 1, model.GameStatusReady))
	mock.ExpectQuery(`SELECT \* FROM "system_settings" WHERE group_name = \$1`).WithArgs("games").
		WillReturnRows(sqlmock.NewRows([]string{"group_name", "key", "value"}))

	menu, err := svc.Menu()
	require.NoError(t, err)
	require.Len(t, menu.Items, 3)
	assert.Equal(t, "Riot Games", menu.Items[0].Key)
	assert.Equal(t, "League of Legends/LeagueClient.exe", menu.Items[0].Icon)
	assert.Equal(t, GameMenuItem{
		Key: "LibreOffice/1", Name: "LibreOffice", DisplayName: "Word", Category: "Ứng dụng",
		Launcher: "program/swriter.exe", Status: model.GameStatusReady, Version: 1,
	}, menu.Items[1])
	assert.Equal(t, GameMenuItem{
		Key: "LibreOffice/3", Name: "LibreOffice", DisplayName: "Excel", Category: "Ứng dụng",
		Launcher: "program/scalc.exe", LaunchArgs: "--calc", Icon: "program/x.ico", Status: model.GameStatusReady, Version: 1,
	}, menu.Items[2], "khoá giữ thứ tự gốc của mục, không đánh lại số khi bỏ mục hỏng")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestChuanHoaMucMenu(t *testing.T) {
	out, err := chuanHoaMucMenu(nil)
	require.NoError(t, err)
	assert.Nil(t, out)
	out, err = chuanHoaMucMenu([]model.GameMenuEntry{})
	require.NoError(t, err)
	assert.Nil(t, out, "danh sách rỗng là bỏ mục riêng")

	out, err = chuanHoaMucMenu([]model.GameMenuEntry{{DisplayName: " Word ", Launcher: " program/swriter.exe ", LaunchArgs: " -n ", Icon: " program/w.ico "}})
	require.NoError(t, err)
	assert.Equal(t, model.GameMenuEntries{{DisplayName: "Word", Launcher: "program/swriter.exe", LaunchArgs: "-n", Icon: "program/w.ico"}}, out)

	for _, c := range []struct {
		ten string
		in  model.GameMenuEntry
		loi string
	}{
		{"thiếu tên", model.GameMenuEntry{Launcher: "a.exe"}, "mục menu 1 cần tên hiển thị và launcher"},
		{"thiếu launcher", model.GameMenuEntry{DisplayName: "A"}, "cần tên hiển thị và launcher"},
		{"launcher ra ngoài", model.GameMenuEntry{DisplayName: "A", Launcher: "../x.exe"}, "launcher là đường dẫn tương đối"},
		{"icon tuyệt đối", model.GameMenuEntry{DisplayName: "A", Launcher: "a.exe", Icon: `C:\x.ico`}, "icon là đường dẫn tương đối"},
		{"tên hỏng", model.GameMenuEntry{DisplayName: tenHong, Launcher: "a.exe"}, "tên hiển thị có ký tự lỗi"},
		{"tên quá dài", model.GameMenuEntry{DisplayName: strings.Repeat("ê", 201), Launcher: "a.exe"}, "tối đa 200"},
	} {
		_, err := chuanHoaMucMenu([]model.GameMenuEntry{c.in})
		require.Error(t, err, c.ten)
		assert.Contains(t, err.Error(), c.loi, c.ten)
	}
	_, err = chuanHoaMucMenu(make([]model.GameMenuEntry, maxGameMenuEntries+1))
	assert.ErrorContains(t, err, "tối đa")
}

func TestKiemTraIcon(t *testing.T) {
	assert.NoError(t, kiemTraIcon(""))
	assert.NoError(t, kiemTraIcon("League of Legends/LeagueClient.exe"))
	for _, bad := range []string{"../x.ico", `\\srv\x.ico`, "D:/x.ico", "Bin/NUL", "a\uFFFD.ico", strings.Repeat("a", 501)} {
		assert.Error(t, kiemTraIcon(bad), bad)
	}
}

func TestGameService_Update_IconVaMucMenu(t *testing.T) {
	const id = "11111111-1111-1111-1111-111111111111"
	db, mock := newMockDB(t)
	svc := NewGameService(db, config.GameConfig{Role: config.GameRoleMaster})
	load := func() {
		mock.ExpectQuery(`SELECT \* FROM "games" WHERE id = \$1`).
			WillReturnRows(sqlmock.NewRows([]string{"id", "name", "display_name"}).AddRow(id, "LibreOffice", "LibreOffice"))
	}
	load()
	expectGameUpdate(mock, `UPDATE "games" SET "icon"=\$1,"menu_entries"=\$2,"updated_at"=\$3 WHERE "id" = \$4`,
		"program/soffice.exe", `[{"display_name":"Word","launcher":"program/swriter.exe","launch_args":"","icon":""}]`, anyTime{}, id)
	load()
	icon := " program/soffice.exe "
	entries := []model.GameMenuEntry{{DisplayName: "Word", Launcher: "program/swriter.exe"}}
	_, err := svc.Update(id, &UpdateGameRequest{Icon: &icon, MenuEntries: &entries})
	require.NoError(t, err)

	// [] bỏ hết mục riêng: cột về NULL.
	load()
	expectGameUpdate(mock, `UPDATE "games" SET "menu_entries"=\$1,"updated_at"=\$2 WHERE "id" = \$3`, nil, anyTime{}, id)
	load()
	empty := []model.GameMenuEntry{}
	_, err = svc.Update(id, &UpdateGameRequest{MenuEntries: &empty})
	require.NoError(t, err)

	// Mục hỏng: từ chối trước khi ghi.
	load()
	bad := []model.GameMenuEntry{{DisplayName: "X", Launcher: "../x.exe"}}
	_, err = svc.Update(id, &UpdateGameRequest{MenuEntries: &bad})
	assert.ErrorContains(t, err, "mục menu 1")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Catalog của master mang icon và mục menu riêng; game thường không có trường menu_entries.
func TestCatalogItem_JSON(t *testing.T) {
	raw, err := json.Marshal(CatalogItem{Name: "a", Icon: "x.ico"})
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"icon":"x.ico"`)
	assert.NotContains(t, string(raw), "menu_entries")
	raw, err = json.Marshal(CatalogItem{Name: "a", MenuEntries: model.GameMenuEntries{{DisplayName: "W", Launcher: "w.exe"}}})
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"menu_entries":[{"display_name":"W","launcher":"w.exe"`)
}

func TestCungMucMenu(t *testing.T) {
	a := model.GameMenuEntries{{DisplayName: "W", Launcher: "w.exe"}}
	assert.True(t, cungMucMenu(nil, model.GameMenuEntries{}))
	assert.True(t, cungMucMenu(a, model.GameMenuEntries{{DisplayName: "W", Launcher: "w.exe"}}))
	assert.False(t, cungMucMenu(a, nil))
	assert.False(t, cungMucMenu(a, model.GameMenuEntries{{DisplayName: "W", Launcher: "w.exe", Icon: "i"}}))
}
