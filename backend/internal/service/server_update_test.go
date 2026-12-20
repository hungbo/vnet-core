package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vnet/core/internal/model"
	"github.com/vnet/core/internal/serverupdate"
)

type nguonGia struct {
	ban    *serverupdate.Available
	loi    error
	loiTai error
	hoi    int
	tai    int
	cho    chan struct{} // khác nil: đợi trước khi trả lời
	nhan   chan struct{}
}

func (n *nguonGia) Latest(context.Context, string) (*serverupdate.Available, error) {
	n.hoi++
	if n.cho != nil {
		n.nhan <- struct{}{}
		<-n.cho
	}
	return n.ban, n.loi
}

func (n *nguonGia) Download(_ context.Context, a *serverupdate.Available, dir string, bao func(int64)) (string, error) {
	n.tai++
	bao(a.Size / 2)
	bao(a.Size)
	return filepath.Join(dir, "moi.exe"), n.loiTai
}

// tacVuGia thay cho tác vụ Windows: ghi lại lượt được giao.
type tacVuGia struct {
	mu   sync.Mutex
	giao *serverupdate.State
	loi  error
	root string
	// xong là trạng thái trình cập nhật để lại; nil là nó không hề chạy.
	xong func(*serverupdate.State)
}

func (l *tacVuGia) Launch(st *serverupdate.State) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.loi != nil {
		return l.loi
	}
	cp := *st
	l.giao = &cp
	st.Phase = serverupdate.PhaseReady
	if l.xong != nil {
		l.xong(st)
	}
	return serverupdate.SaveState(l.root, st)
}

func (l *tacVuGia) Cancel(st *serverupdate.State, reason error) error {
	st.Phase, st.Error = serverupdate.PhaseFailed, reason.Error()
	return serverupdate.SaveState(l.root, st)
}

func banMoi(v string) *serverupdate.Available {
	return &serverupdate.Available{Manifest: serverupdate.Manifest{Version: v, Size: 20 << 20, Notes: "Sửa lỗi", ExeSHA256: "abc"}}
}

func datPhienBan(t *testing.T, v string) {
	t.Helper()
	cu := CoreVersion
	CoreVersion = v
	t.Cleanup(func() { CoreVersion = cu })
}

type thuCapNhat struct {
	*ServerUpdateService
	nguon  *nguonGia
	tacVu  *tacVuGia
	saoLuu int
	loiSao error
	loiThu error
	trong  uint64
}

func moiCapNhat(t *testing.T) *thuCapNhat {
	t.Helper()
	datPhienBan(t, "1.1.35")
	// Nhật ký ghi vào database giả không có kỳ vọng nào: lỗi ghi chỉ ra log, đúng như lúc database trục trặc.
	db, _ := newMockDB(t)
	root := t.TempDir()
	h := &thuCapNhat{nguon: &nguonGia{ban: banMoi("1.1.36")}, tacVu: &tacVuGia{root: root}, trong: 10 << 30}
	h.ServerUpdateService = &ServerUpdateService{
		src: h.nguon, audit: NewAuditService(db), errs: NewErrorReportService(db), root: root, supported: true, launcher: h.tacVu,
		tryExe:    func(context.Context, string, string) error { return h.loiThu },
		freeSpace: func(string) (uint64, error) { return h.trong, nil },
		backup: func(notes string, _ *string) (*model.BackupLog, error) {
			h.saoLuu++
			return &model.BackupLog{FilePath: "/sao/luu.sql"}, h.loiSao
		},
	}
	return h
}

func (h *thuCapNhat) doiBuoc(t *testing.T, phase string) ServerUpdateStatus {
	t.Helper()
	var st ServerUpdateStatus
	require.Eventually(t, func() bool {
		st = h.Status()
		return st.Job != nil && st.Job.Phase == phase
	}, 5*time.Second, 5*time.Millisecond, "chờ bước %s", phase)
	return st
}

func TestServerUpdate_MatMangVanGiuBanDaBiet(t *testing.T) {
	svc := moiCapNhat(t)
	st := svc.Status()
	assert.Nil(t, st.CheckedAt, "chưa kiểm lần nào")
	require.NoError(t, svc.Check(context.Background()))
	st = svc.Status()
	require.NotNil(t, st.Available)
	assert.Equal(t, "1.1.36", st.Available.Version)
	assert.Equal(t, "https://github.com/hungbo/vnet-core/releases/tag/server-1.1.36", st.Available.PageURL)
	assert.NotNil(t, st.CheckedAt)

	svc.nguon.ban, svc.nguon.loi = nil, errors.New("không nối được GitHub")
	assert.Error(t, svc.Check(context.Background()))
	st = svc.Status()
	assert.Equal(t, "không nối được GitHub", st.CheckErr)
	require.NotNil(t, st.Available, "mất mạng không được làm thông báo biến mất")

	svc.nguon.loi = nil
	require.NoError(t, svc.Check(context.Background()))
	st = svc.Status()
	assert.Nil(t, st.Available, "bản bị rút lại thì thôi mời")
	assert.Empty(t, st.CheckErr)
}

func TestServerUpdate_MotLuotHoiMotLuc(t *testing.T) {
	svc := moiCapNhat(t)
	svc.nguon.cho, svc.nguon.nhan = make(chan struct{}), make(chan struct{})
	xong := make(chan error)
	go func() { xong <- svc.Check(context.Background()) }()
	<-svc.nguon.nhan
	assert.ErrorIs(t, svc.Check(context.Background()), errDangKiemBanMoi)
	_ = svc.Status() // không bị lượt đang hỏi chặn
	close(svc.nguon.cho)
	assert.NoError(t, <-xong)
}

func TestServerUpdate_BanDungRiengKhongHoiGitHub(t *testing.T) {
	svc := moiCapNhat(t)
	datPhienBan(t, "dev")
	assert.Equal(t, "custom_build", svc.Status().Blocked)
	require.NoError(t, svc.RunCheck(context.Background()))
	assert.Zero(t, svc.nguon.hoi)
}

func TestServerUpdate_CaiDat(t *testing.T) {
	svc := moiCapNhat(t)
	// Trình cập nhật bắt tay vào việc: từ đây dịch vụ thật sẽ bị dừng.
	svc.tacVu.xong = func(st *serverupdate.State) { st.Phase, st.Touched = serverupdate.PhaseSwapping, true }
	require.NoError(t, svc.Check(context.Background()))
	require.NoError(t, svc.Install("1.1.36", "u1"))
	svc.doiBuoc(t, JobRestarting)
	require.Eventually(t, func() bool { svc.tacVu.mu.Lock(); defer svc.tacVu.mu.Unlock(); return svc.tacVu.giao != nil }, time.Second, time.Millisecond)

	assert.Equal(t, 2, svc.nguon.hoi, "hỏi lại GitHub ngay trước khi tải")
	assert.Equal(t, 1, svc.saoLuu)
	g := svc.tacVu.giao
	assert.Equal(t, serverupdate.State{From: "1.1.35", To: "1.1.36", ExeSHA256: "abc", BackupFile: "/sao/luu.sql", UserID: "u1"}, *g)
	assert.ErrorContains(t, svc.Install("1.1.36", "u2"), "chưa xong")

	// Kết thúc vòng chờ của lượt này để không để lại goroutine.
	require.NoError(t, serverupdate.SaveState(svc.root, &serverupdate.State{Phase: serverupdate.PhaseFailed, Error: "dừng test"}))
	svc.doiBuoc(t, JobFailed)
}

func TestServerUpdate_TuChoiCai(t *testing.T) {
	svc := moiCapNhat(t)
	assert.ErrorContains(t, svc.Install("1.1.36", ""), "không còn là bản mới nhất", "chưa kiểm lần nào")
	require.NoError(t, svc.Check(context.Background()))
	assert.ErrorContains(t, svc.Install("1.1.37", ""), "không còn là bản mới nhất")

	svc.trong = 500 << 20
	assert.ErrorContains(t, svc.Install("1.1.36", ""), "chỉ còn 500 MB")
	svc.trong = 10 << 30

	svc.nguon.ban.NeedsInstaller = true
	assert.ErrorContains(t, svc.Install("1.1.36", ""), "bộ cài đầy đủ")
	svc.nguon.ban.NeedsInstaller = false

	svc.supported = false
	assert.ErrorContains(t, svc.Install("1.1.36", ""), "không tự cập nhật được")
	svc.supported = true

	require.NoError(t, serverupdate.SaveState(svc.root, &serverupdate.State{Phase: serverupdate.PhaseVerifying, To: "1.1.36"}))
	assert.ErrorContains(t, svc.Install("1.1.36", ""), "chưa xong")
	assert.Equal(t, JobVerifying, svc.Status().Job.Phase)
	require.NoError(t, serverupdate.SaveState(svc.root, &serverupdate.State{Phase: serverupdate.PhaseRolledBack, To: "1.1.36"}))
	assert.ErrorContains(t, svc.Install("1.1.36", ""), "chưa xong", "đã xong nhưng chưa kịp ghi kết quả")
	assert.Zero(t, svc.nguon.tai)

	// Lượt mới đang chạy thì việc dọn của lượt trước không được xoá tệp nó vừa tải.
	moi := filepath.Join(serverupdate.Dir(svc.root), "vnet-server-1.1.36.exe")
	require.NoError(t, os.WriteFile(moi, nil, 0o600))
	svc.job = &ServerUpdateJob{Phase: JobDownloading}
	svc.cleanLeftovers()
	assert.FileExists(t, moi)
}

// Hỏng ở bất kỳ bước nào trước khi giao cho tác vụ: máy chủ không bị đụng tới, nói rõ lý do, và bấm lại được.
func TestServerUpdate_HongTruocKhiDungMayChu(t *testing.T) {
	for ten, hong := range map[string]func(*thuCapNhat){
		"vừa được rút lại":      func(h *thuCapNhat) { h.nguon.ban = nil },
		"tải bản mới: đứt mạng": func(h *thuCapNhat) { h.nguon.loiTai = errors.New("đứt mạng") },
		"exe không chạy được":   func(h *thuCapNhat) { h.loiThu = errors.New("exe không chạy được") },
		"pg_dump hết chỗ":       func(h *thuCapNhat) { h.loiSao = errors.New("pg_dump hết chỗ") },
		"không tạo được tác vụ": func(h *thuCapNhat) { h.tacVu.loi = errors.New("không tạo được tác vụ") },
		"máy tắt trước khi kịp": func(h *thuCapNhat) {
			h.tacVu.xong = func(st *serverupdate.State) {
				st.Phase, st.Error = serverupdate.PhaseFailed, "máy tắt trước khi kịp"
			}
		},
	} {
		svc := moiCapNhat(t)
		require.NoError(t, svc.Check(context.Background()))
		hong(svc)
		// "rút lại" xảy ra sau khi bấm: Install đã nhận, lúc hỏi lại mới thấy.
		require.NoError(t, svc.Install("1.1.36", ""), ten)
		st := svc.doiBuoc(t, JobFailed)
		assert.Contains(t, st.Job.Error, ten)
		assert.False(t, svc.job.running(), "bấm lại được")
		if cur, _ := serverupdate.LoadState(svc.root); cur != nil {
			assert.True(t, cur.Reported, "lần khởi động sau không báo lại")
		}
	}
}

func TestServerUpdate_BaoKetQuaLucKhoiDong(t *testing.T) {
	chay := func(svc *thuCapNhat) func() {
		ctx, cancel := context.WithCancel(context.Background())
		xong := make(chan struct{})
		go func() { svc.ReportLastRun(ctx); close(xong) }()
		return func() { cancel(); <-xong }
	}
	docLai := func(t *testing.T, svc *thuCapNhat) *serverupdate.State {
		t.Helper()
		var st *serverupdate.State
		require.Eventually(t, func() bool {
			st, _ = serverupdate.LoadState(svc.root)
			return st != nil && st.Reported
		}, 5*time.Second, 5*time.Millisecond)
		return st
	}

	// Còn "ready": dịch vụ khởi động lại trước khi trình cập nhật kịp làm.
	svc := moiCapNhat(t)
	require.NoError(t, serverupdate.SaveState(svc.root, &serverupdate.State{From: "1.1.35", To: "1.1.36", Phase: serverupdate.PhaseReady}))
	dung := chay(svc)
	st := docLai(t, svc)
	dung()
	assert.Equal(t, serverupdate.PhaseFailed, st.Phase)
	assert.Contains(t, svc.Status().Last.Error, "chưa thay đổi gì")

	// Trình cập nhật còn đang kiểm: đợi nó kết luận.
	svc = moiCapNhat(t)
	kiem := &serverupdate.State{From: "1.1.35", To: "1.1.36", Phase: serverupdate.PhaseVerifying, Touched: true}
	require.NoError(t, serverupdate.SaveState(svc.root, kiem))
	dung = chay(svc)
	assert.Equal(t, JobVerifying, svc.Status().Job.Phase)
	kiem.Phase, kiem.Error = serverupdate.PhaseRolledBack, "bản 1.1.36 tắt ngay sau khi bật"
	require.NoError(t, serverupdate.SaveState(svc.root, kiem))
	docLai(t, svc)
	dung()
	last := svc.Status().Last
	assert.Equal(t, "rolled_back", last.Result)
	assert.Contains(t, last.Error, "tắt ngay sau khi bật")

	// Đã báo rồi thì chỉ dọn tệp thừa.
	thua := filepath.Join(serverupdate.Dir(svc.root), "vnet-updater.exe")
	require.NoError(t, os.WriteFile(thua, nil, 0o600))
	svc.ReportLastRun(context.Background())
	assert.NoFileExists(t, thua)
}
