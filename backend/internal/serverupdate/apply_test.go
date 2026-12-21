package serverupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mayGia là một máy Windows giả: dịch vụ "chạy" bằng cách đọc nội dung tệp exe ("exe 1.1.36"), đồng hồ giả, và tắt
// ngang được ở trước hay sau bất kỳ thao tác nào.
type mayGia struct {
	t    *testing.T
	root string
	gio  time.Time
	bat  time.Time // lúc bật máy

	dangChay string // số bản đang chạy, "" là dịch vụ đang dừng
	tinh     map[string]string
	tacVu    bool
	ghiBan   string
	khongTat int // số lần đầu dịch vụ lì, không dừng được

	viec    int
	tatO    int // tắt ngang ở thao tác thứ mấy (0 = không)
	tatSau  bool
	mat     bool // đang mất điện: mọi defer của tiến trình đều không có tác dụng
	nhatKy  []string
	khoiDau time.Time
}

type matDien struct{}

const (
	tot   = "tot"
	chet  = "chet"  // tắt ngay sau khi bật
	treo  = "treo"  // chạy mà không trả lời
	hongB = "hongB" // trả lời nhưng không nâng được database
	nham  = "nham"  // trả lời mà tự nhận là bản khác
)

// lam bọc một thao tác: đếm, và tắt điện ngay trước hoặc ngay sau nó.
func (m *mayGia) lam(ten string, f func() error) error {
	m.viec++
	m.nhatKy = append(m.nhatKy, ten)
	if m.viec == m.tatO && !m.tatSau {
		m.mat = true
		panic(matDien{})
	}
	err := f()
	if m.viec == m.tatO && m.tatSau {
		m.mat = true
		panic(matDien{})
	}
	return err
}

func (m *mayGia) exe() string { return filepath.Join(m.root, ExeName) }

func (m *mayGia) stopService(time.Duration) error {
	return m.lam("dừng", func() error {
		if m.khongTat > 0 {
			m.khongTat--
			return errors.New("dịch vụ lì")
		}
		m.gio = m.gio.Add(2 * time.Second)
		m.dangChay = ""
		return nil
	})
}

func (m *mayGia) batDichVu() error {
	b, err := os.ReadFile(m.exe())
	if err != nil {
		return err
	}
	if m.dangChay == "" {
		m.dangChay = strings.TrimPrefix(string(b), "exe ")
		if m.tinh[m.dangChay] == chet {
			m.dangChay = ""
		}
	}
	return nil
}

func (m *mayGia) startService() error                { return m.lam("bật", m.batDichVu) }
func (m *mayGia) serviceRunning() (bool, error)      { return m.dangChay != "", nil }
func (m *mayGia) bootTime() time.Time                { return m.bat }
func (m *mayGia) setInstalledVersion(v string) error { m.ghiBan = v; return nil }
func (m *mayGia) createTask(string) error            { m.tacVu = true; return nil }
func (m *mayGia) runTask() error                     { return nil }
func (m *mayGia) deleteTask() error {
	if !m.mat {
		m.tacVu = false
	}
	return nil
}

// ghi không fsync như SaveState: test ghi hàng nghìn lần.
func (m *mayGia) ghi(s *State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return os.WriteFile(statePath(m.root), b, 0o600)
}
func (m *mayGia) hoi(context.Context) (*healthInfo, error) {
	switch {
	case m.dangChay == "":
		return nil, errors.New("connection refused")
	case m.tinh[m.dangChay] == treo:
		return nil, errors.New("timeout")
	case m.tinh[m.dangChay] == hongB:
		return &healthInfo{Version: m.dangChay, Schema: "error"}, nil
	case m.tinh[m.dangChay] == nham:
		return &healthInfo{Version: "1.1.35", Schema: "ok"}, nil
	}
	return &healthInfo{Version: m.dangChay, Schema: "ok"}, nil
}

func (m *mayGia) updater() *Updater {
	return &Updater{Root: m.root, sys: m, health: m.hoi,
		sleep: func(d time.Duration) { m.gio = m.gio.Add(d) },
		now:   func() time.Time { return m.gio },
		rename: func(a, b string) error {
			return m.lam("đổi tên "+filepath.Base(b), func() error { return os.Rename(a, b) })
		},
		save: func(s *State) error { return m.lam("ghi "+s.Phase, func() error { return m.ghi(s) }) },
	}
}

// chay chạy trình cập nhật; true là chạy tới cùng, false là mất điện giữa chừng.
func (m *mayGia) chay() (xong bool, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(matDien); !ok {
				panic(r)
			}
			xong = false
		}
	}()
	return true, m.updater().Run()
}

// batLaiMay: mất điện rồi có lại. Windows tự bật dịch vụ bằng exe đang nằm ở đó, nếu có.
func (m *mayGia) batLaiMay() {
	m.gio = m.gio.Add(5 * time.Minute)
	m.bat = m.gio
	m.gio = m.gio.Add(20 * time.Second)
	m.dangChay = ""
	m.tatO, m.mat = 0, false
	_ = m.batDichVu()
}

func mayMoi(t *testing.T, tinhBanMoi string) *mayGia {
	t.Helper()
	gio := time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)
	m := &mayGia{t: t, root: t.TempDir(), gio: gio, khoiDau: gio, bat: gio.Add(-24 * time.Hour), dangChay: "1.1.35", tacVu: true,
		tinh: map[string]string{"1.1.35": tot, "1.1.36": tinhBanMoi}}
	require.NoError(t, os.WriteFile(m.exe(), []byte("exe 1.1.35"), 0o755))
	require.NoError(t, os.MkdirAll(Dir(m.root), 0o755))
	require.NoError(t, os.WriteFile(stagedExe(m.root, "1.1.36"), []byte("exe 1.1.36"), 0o755))
	require.NoError(t, SaveState(m.root, &State{From: "1.1.35", To: "1.1.36", ExeSHA256: hexSum([]byte("exe 1.1.36")),
		Phase: PhaseReady, StartedAt: gio.Add(-time.Second), BackupFile: "backup.sql"}))
	return m
}

func (m *mayGia) ketQua() *State {
	m.t.Helper()
	st, err := LoadState(m.root)
	require.NoError(m.t, err)
	return st
}

func (m *mayGia) exeTrenDia() string {
	b, _ := os.ReadFile(m.exe())
	return string(b)
}

func TestApply_BanMoiKhoe(t *testing.T) {
	m := mayMoi(t, tot)
	for _, v := range []string{"1.1.9", "1.1.33", "1.1.34"} {
		require.NoError(t, os.WriteFile(m.exe()+".bak-"+v, nil, 0o600))
	}
	require.NoError(t, os.WriteFile(m.exe()+".bak-truoc-v1130", nil, 0o600))
	xong, err := m.chay()
	require.True(t, xong)
	require.NoError(t, err)

	st := m.ketQua()
	assert.Equal(t, PhaseDone, st.Phase)
	assert.Empty(t, st.Error)
	assert.Equal(t, "1.1.36", m.dangChay)
	assert.Equal(t, "1.1.36", m.ghiBan)
	assert.False(t, m.tacVu)
	con, _ := filepath.Glob(m.exe() + ".bak-*")
	for i := range con {
		con[i] = filepath.Base(con[i])
	}
	assert.Equal(t, []string{"vnet-server.exe.bak-1.1.34", "vnet-server.exe.bak-1.1.35", "vnet-server.exe.bak-truoc-v1130"}, con,
		"giữ hai bản gần nhất, không đụng bản sao lưu tay")

	viec := m.viec
	_, err = m.chay()
	require.NoError(t, err)
	assert.Equal(t, viec, m.viec, "chạy lại sau khi xong thì không làm gì nữa")
}

func TestApply_BanMoiHong_TuVeBanCu(t *testing.T) {
	for tinh, chu := range map[string]string{
		chet:  "tắt ngay sau khi bật",
		treo:  "không trả lời sau 45 giây",
		hongB: "không nâng được database",
		nham:  "không trả lời sau 45 giây", // có tiếng trả lời chưa đủ, phải đúng bản mới
	} {
		m := mayMoi(t, tinh)
		xong, err := m.chay()
		require.True(t, xong, tinh)
		assert.Error(t, err, tinh)
		st := m.ketQua()
		assert.Equal(t, PhaseRolledBack, st.Phase, tinh)
		assert.Contains(t, st.Error, chu)
		assert.Equal(t, "1.1.35", m.dangChay, tinh)
		assert.Equal(t, "exe 1.1.35", m.exeTrenDia(), tinh)
		assert.Empty(t, m.ghiBan)
		assert.False(t, m.tacVu)
		// Phiên của khách bị đóng ở 120 giây; phần giả lập tính dừng mỗi lần 2 giây, thật tối đa 45 giây.
		assert.Less(t, m.gio.Sub(m.khoiDau), 60*time.Second, tinh)
	}
	assert.Less(t, stopTimeout+healthTimeout, 100*time.Second, "xem chú thích ở các hằng số thời gian")
}

// Bản đang chạy cũng không nâng được database thì không lấy lỗi đó để chê bản mới.
func TestApply_BanCuCungHongDatabase(t *testing.T) {
	m := mayMoi(t, hongB)
	st := m.ketQua()
	st.SchemaBad = true
	require.NoError(t, SaveState(m.root, st))
	_, err := m.chay()
	require.NoError(t, err)
	assert.Equal(t, "1.1.36", m.dangChay)
}

func TestApply_TepBiTrao_KhongDungMayChu(t *testing.T) {
	m := mayMoi(t, tot)
	require.NoError(t, os.WriteFile(stagedExe(m.root, "1.1.36"), []byte("mã lạ"), 0o755))
	_, err := m.chay()
	assert.ErrorContains(t, err, "không còn đúng như lúc tải về")
	st := m.ketQua()
	assert.Equal(t, PhaseFailed, st.Phase)
	assert.False(t, st.Touched)
	assert.NotContains(t, m.nhatKy, "dừng")
	assert.Equal(t, "1.1.35", m.dangChay)
}

func TestApply_KhongDungDuocDichVu(t *testing.T) {
	m := mayMoi(t, tot)
	m.khongTat = 99
	_, err := m.chay()
	assert.ErrorContains(t, err, "dịch vụ lì")
	assert.Equal(t, PhaseFailed, m.ketQua().Phase)
	assert.Equal(t, "exe 1.1.35", m.exeTrenDia())
	assert.Equal(t, "1.1.35", m.dangChay)
}

// Một .bak cùng số bản còn lại từ lượt trước không được lấy làm bản để quay lui.
func TestApply_BakCuCungSoBan(t *testing.T) {
	for _, li := range []int{0, 1} { // 1: lần dừng đầu hỏng nên chưa kịp cất exe, quay lui thì dừng được
		m := mayMoi(t, chet)
		m.khongTat = li
		require.NoError(t, os.WriteFile(m.exe()+".bak-1.1.35", []byte("exe 1.1.35 bản dựng khác"), 0o755))
		_, _ = m.chay()
		assert.Equal(t, PhaseRolledBack, m.ketQua().Phase)
		assert.Equal(t, "exe 1.1.35", m.exeTrenDia())
	}
}

func TestApply_TatMayTruocKhiKipCai(t *testing.T) {
	m := mayMoi(t, tot)
	m.batLaiMay()
	_, err := m.chay()
	assert.ErrorContains(t, err, "chưa thay đổi gì")
	assert.Equal(t, PhaseFailed, m.ketQua().Phase)
	assert.Equal(t, "1.1.35", m.dangChay)
	assert.False(t, m.tacVu)
}

// Mất điện ở trước hay sau MỌI thao tác, với mọi kiểu bản mới: bật máy lại là máy chủ chạy được, đúng một trong hai
// bản, và không bao giờ là bản hỏng.
func TestApply_MatDienOMoiBuoc(t *testing.T) {
	for _, tinh := range []string{tot, chet, treo, hongB} {
		mau := mayMoi(t, tinh)
		_, _ = mau.chay()
		require.Greater(t, mau.viec, 5)
		for buoc := 1; buoc <= mau.viec; buoc++ {
			for _, sau := range []bool{false, true} {
				ten := fmt.Sprintf("%s, thao tác %d (%s), sau=%v", tinh, buoc, mau.nhatKy[buoc-1], sau)
				m := mayMoi(t, tinh)
				m.tatO, m.tatSau = buoc, sau
				xong, _ := m.chay()
				require.False(t, xong, ten)
				require.True(t, m.tacVu, "%s: tác vụ phải còn để chạy lúc bật máy", ten)

				m.batLaiMay()
				xong, _ = m.chay()
				require.True(t, xong, ten)
				st := m.ketQua()
				assert.True(t, st.Final(), ten)
				assert.False(t, m.tacVu, ten)
				if tinh == tot && st.Phase == PhaseDone {
					assert.Equal(t, "1.1.36", m.dangChay, ten)
				} else {
					assert.Equal(t, "1.1.35", m.dangChay, ten)
					assert.Equal(t, "exe 1.1.35", m.exeTrenDia(), ten)
				}
			}
		}
	}
}

// Mất điện hai lần liền, ở mọi cặp vị trí.
func TestApply_MatDienHaiLan(t *testing.T) {
	for _, tinh := range []string{tot, chet} {
		for a := 1; a <= 14; a++ {
			for b := 1; b <= 14; b++ {
				ten := fmt.Sprintf("%s %d rồi %d", tinh, a, b)
				m := mayMoi(t, tinh)
				m.tatO = a
				if xong, _ := m.chay(); !xong {
					m.batLaiMay()
					m.viec, m.tatO = 0, b
					if xong, _ := m.chay(); !xong {
						m.batLaiMay()
						xong, _ := m.chay()
						require.True(t, xong, ten)
					}
				}
				assert.True(t, m.ketQua().Final(), ten)
				assert.Contains(t, []string{"1.1.35", "1.1.36"}, m.dangChay, ten)
				if tinh == chet {
					assert.Equal(t, "1.1.35", m.dangChay, ten)
				}
			}
		}
	}
}

// Máy cứ tắt ngang mãi trong lúc chờ bản mới khoẻ thì thôi thử, về bản cũ.
func TestApply_TatNgangMai(t *testing.T) {
	m := mayMoi(t, tot)
	st := m.ketQua()
	st.Phase, st.Touched, st.Runs = PhaseVerifying, true, maxRuns
	require.NoError(t, os.Rename(m.exe(), m.exe()+".bak-1.1.35"))
	require.NoError(t, os.Rename(stagedExe(m.root, "1.1.36"), m.exe()))
	require.NoError(t, SaveState(m.root, st))
	m.batLaiMay()
	_, err := m.chay()
	assert.ErrorContains(t, err, "quá nhiều lần")
	assert.Equal(t, PhaseRolledBack, m.ketQua().Phase)
	assert.Equal(t, "1.1.35", m.dangChay)
}

func TestTaskXML(t *testing.T) {
	x := taskXML(`C:\VNET & Co\update\vnet-updater.exe`)
	assert.Contains(t, x, `<Command>C:\VNET &amp; Co\update\vnet-updater.exe</Command>`)
	assert.Contains(t, x, "<Arguments>--cap-nhat</Arguments>")
	assert.Contains(t, x, "<BootTrigger>")
	assert.Contains(t, x, "<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>")
	assert.Equal(t, []byte{0xFF, 0xFE, 'A', 0}, utf16BOM("A"))
	assert.Greater(t, 30*time.Minute, 3*bootHealthTimeout, "ExecutionTimeLimit PT30M phải dài hơn trường hợp xấu nhất")
}

func TestTryExe(t *testing.T) {
	// Tệp chạy giả là một tập lệnh: sh, còn trên Windows là .cmd vì Windows không chạy tệp không có đuôi.
	p, dau, cuoi := filepath.Join(t.TempDir(), "gia"), "#!/bin/sh\n", "\n"
	if runtime.GOOS == "windows" {
		p, dau, cuoi = p+".cmd", "@echo off\r\n", "\r\n"
	}
	viet := func(s string) {
		t.Helper()
		require.NoError(t, os.WriteFile(p, []byte(dau+s+cuoi), 0o755))
	}
	viet("echo 1.1.36")
	assert.NoError(t, TryExe(context.Background(), p, "1.1.36"))
	assert.ErrorContains(t, TryExe(context.Background(), p, "1.1.37"), `tự nhận là bản "1.1.36"`)
	viet("exit 3")
	assert.ErrorContains(t, TryExe(context.Background(), p, "1.1.36"), "không chạy được trên máy này")
}
