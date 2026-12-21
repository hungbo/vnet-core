package main

import (
	"testing"
	"time"
)

func TestNormalizePolicy(t *testing.T) {
	if got := normalizePolicy(clientPolicy{}); got != (clientPolicy{TamperAction: "restart", OfflineLockSeconds: 30, IdleAction: "shutdown"}) {
		t.Errorf("chính sách rỗng = %+v", got)
	}
	got := normalizePolicy(clientPolicy{TamperAction: "shutdown", OfflineLockSeconds: 60, OfflineRebootSeconds: 70})
	if got.TamperAction != "shutdown" || got.OfflineRebootSeconds != 120 {
		t.Errorf("khởi động lại phải cách bậc khoá ít nhất 60 giây, nhận %+v", got)
	}
	if normalizePolicy(clientPolicy{TamperAction: "gì đó"}).TamperAction != "restart" {
		t.Error("hành động lạ phải về restart")
	}
	if normalizePolicy(clientPolicy{IdleAction: "hibernate"}).IdleAction != "shutdown" {
		t.Error("hành động khi rảnh lạ phải về tắt máy")
	}
	if normalizePolicy(clientPolicy{IdleAction: "standby"}).IdleAction != "standby" {
		t.Error("standby phải giữ nguyên")
	}
}

var t0 = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

func sec(n int) time.Time { return t0.Add(time.Duration(n) * time.Second) }

// Giao diện báo cáo đều thì không làm gì cả.
func TestSupervisor_GiaoDienBaoDeuThiYen(t *testing.T) {
	s := newUISupervisor(t0)
	pol := defaultClientPolicy()
	s.noteUIRunning(t0, true)
	for i := 2; i <= 120; i += 2 {
		s.noteStatus(sec(i), uiStatus{Member: true})
		s.noteServerOK(sec(i))
		if a := s.decide(sec(i), pol, false); a != actNone {
			t.Fatalf("giây %d: hành động %v, mong không làm gì", i, a)
		}
	}
}

// Giao diện im quá 15 giây thì bật lại; lần thứ ba trong năm phút thì khởi động lại.
func TestSupervisor_GiaoDienTreoThiBatLaiRoiKhoiDongLai(t *testing.T) {
	s := newUISupervisor(t0)
	pol := defaultClientPolicy()
	now := 0
	for lan := 1; lan <= 3; lan++ {
		s.noteUIRunning(sec(now), true)
		s.noteStatus(sec(now), uiStatus{Member: true})
		s.noteServerOK(sec(now))
		if a := s.decide(sec(now+10), pol, false); a != actNone {
			t.Fatalf("lần %d: 10 giây im lặng chưa đủ để kết luận, nhận %v", lan, a)
		}
		a := s.decide(sec(now+20), pol, false)
		want := actRestartUI
		if lan == 3 {
			want = actTamperReboot
		}
		if a != want {
			t.Fatalf("lần %d: nhận %v, mong %v", lan, a, want)
		}
		now += 40
	}
}

// Giao diện vừa bật chưa kịp báo cáo: có 30 giây để dựng cửa sổ.
func TestSupervisor_VuaBatThiChoDungCuaSo(t *testing.T) {
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	if a := s.decide(sec(25), defaultClientPolicy(), false); a != actNone {
		t.Fatalf("25 giây đầu: nhận %v", a)
	}
	if a := s.decide(sec(35), defaultClientPolicy(), false); a != actRestartUI {
		t.Fatalf("35 giây không một báo cáo: nhận %v, mong bật lại", a)
	}
}

// Không có giao diện (chưa ai đăng nhập Windows) thì không có gì để chấm.
func TestSupervisor_KhongCoGiaoDienThiYen(t *testing.T) {
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, false)
	if a := s.decide(sec(3600), defaultClientPolicy(), false); a != actNone {
		t.Fatalf("nhận %v", a)
	}
}

// Phiên kết thúc: giao diện về màn hình khoá trong 10 giây thì yên, không thì bật lại.
func TestSupervisor_PhienKetThucPhaiVeManHinhKhoa(t *testing.T) {
	pol := defaultClientPolicy()

	ngoan := newUISupervisor(t0)
	ngoan.noteUIRunning(t0, true)
	ngoan.noteStatus(sec(1), uiStatus{Member: true})
	ngoan.noteSessionEnded(sec(2))
	ngoan.noteStatus(sec(4), uiStatus{Locked: true})
	// Khách đăng nhập lại ngay: giao diện mở khoá hợp lệ, không được phạt.
	ngoan.noteStatus(sec(8), uiStatus{Member: true})
	ngoan.noteStatus(sec(13), uiStatus{Member: true})
	if a := ngoan.decide(sec(13), pol, false); a != actNone {
		t.Fatalf("đã khoá rồi đăng nhập lại: nhận %v", a)
	}

	li := newUISupervisor(t0)
	li.noteUIRunning(t0, true)
	li.noteStatus(sec(1), uiStatus{Member: true})
	li.noteSessionEnded(sec(2))
	for i := 3; i <= 13; i += 2 {
		li.noteStatus(sec(i), uiStatus{Member: true})
	}
	if a := li.decide(sec(13), pol, false); a != actRestartUI {
		t.Fatalf("không về màn hình khoá: nhận %v, mong bật lại giao diện", a)
	}
}

// Nhân viên đang đăng nhập thì phiên của máy kết thúc không liên quan tới họ.
func TestSupervisor_NhanVienThiKhongBatLai(t *testing.T) {
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(sec(1), uiStatus{Admin: true})
	s.noteSessionEnded(sec(2))
	s.noteStatus(sec(13), uiStatus{Admin: true})
	if a := s.decide(sec(13), defaultClientPolicy(), false); a != actNone {
		t.Fatalf("nhận %v", a)
	}
}

// Mất kết nối: khoá ở giây 60, khởi động lại ở giây 300 nếu có hội viên.
func TestSupervisor_MatKetNoi(t *testing.T) {
	pol := defaultClientPolicy()
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)

	baoCao := func(n int, st uiStatus) superviseAction {
		s.noteStatus(sec(n), st)
		return s.decide(sec(n), pol, false)
	}
	if s.offlineLock(sec(59), pol) {
		t.Error("59 giây: chưa được khoá")
	}
	if !s.offlineLock(sec(60), pol) {
		t.Error("60 giây: phải khoá")
	}
	if a := baoCao(298, uiStatus{Member: true, Locked: true}); a != actNone {
		t.Fatalf("298 giây: nhận %v", a)
	}
	if a := baoCao(300, uiStatus{Member: true, Locked: true}); a != actReboot {
		t.Fatalf("300 giây có hội viên: nhận %v, mong khởi động lại", a)
	}
	// Đã ra lệnh rồi thì không ra lệnh lần nữa.
	if a := baoCao(302, uiStatus{Member: true, Locked: true}); a != actNone {
		t.Fatalf("sau lệnh khởi động lại: nhận %v", a)
	}

	// Có mạng lại trước ngưỡng thì hết khoá.
	s2 := newUISupervisor(t0)
	s2.noteServerOK(sec(90))
	if s2.offlineLock(sec(100), pol) {
		t.Error("vừa nói chuyện được với máy chủ mà vẫn khoá")
	}
}

// Những trường hợp mất kết nối KHÔNG được khởi động lại.
func TestSupervisor_MatKetNoiKhongKhoiDongLaiOan(t *testing.T) {
	pol := defaultClientPolicy()
	cases := map[string]struct {
		st        uiStatus
		maintFlag bool
		pol       clientPolicy
	}{
		"không ai đăng nhập":    {st: uiStatus{Locked: true}, pol: pol},
		"nhân viên":             {st: uiStatus{Admin: true}, pol: pol},
		"bảo trì bằng PIN":      {st: uiStatus{Member: true, Maint: true}, pol: pol},
		"tệp maintenance.flag":  {st: uiStatus{Member: true}, maintFlag: true, pol: pol},
		"chính sách tắt reboot": {st: uiStatus{Member: true}, pol: clientPolicy{TamperAction: "restart", OfflineLockSeconds: 60}},
	}
	for ten, c := range cases {
		s := newUISupervisor(t0)
		s.noteUIRunning(t0, true)
		s.noteStatus(sec(3600), c.st)
		if a := s.decide(sec(3600), c.pol, c.maintFlag); a != actNone {
			t.Errorf("%s: nhận %v, mong không làm gì", ten, a)
		}
	}
}

// Màn hình khoá không ai đăng nhập đủ số phút thì tắt máy, đúng một lần.
func TestSupervisor_KhongAiDangNhapThiTatMay(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	for i := 2; i < 300; i += 2 {
		s.noteStatus(sec(i), uiStatus{Locked: true})
		s.noteServerOK(sec(i))
		if a := s.decide(sec(i), pol, false); a != actNone {
			t.Fatalf("giây %d: chưa đủ 5 phút mà đã %v", i, a)
		}
	}
	s.noteStatus(sec(302), uiStatus{Locked: true})
	s.noteServerOK(sec(302))
	if a := s.decide(sec(302), pol, false); a != actShutdown {
		t.Fatalf("đủ 5 phút không ai đăng nhập: nhận %v, mong tắt máy", a)
	}
	if a := s.decide(sec(304), pol, false); a != actNone {
		t.Fatalf("đã ra lệnh tắt rồi thì không ra lần nữa, nhận %v", a)
	}
}

// Có người đăng nhập rồi thoát thì đồng hồ đếm lại từ lúc thoát, không cộng dồn.
func TestSupervisor_DangNhapThiDemLai(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(sec(0), uiStatus{Locked: true})
	s.noteStatus(sec(240), uiStatus{Member: true}) // 4 phút thì có khách vào
	s.noteStatus(sec(600), uiStatus{Locked: true}) // khách thoát
	s.noteServerOK(sec(800))
	s.noteStatus(sec(800), uiStatus{Locked: true})
	if a := s.decide(sec(800), pol, false); a != actNone {
		t.Fatalf("mới thoát hơn 3 phút mà đã %v", a)
	}
	s.noteServerOK(sec(900))
	s.noteStatus(sec(900), uiStatus{Locked: true})
	if a := s.decide(sec(900), pol, false); a != actShutdown {
		t.Fatalf("thoát được 5 phút: nhận %v, mong tắt máy", a)
	}
}

// Những trường hợp KHÔNG được tự tắt máy dù đã quá giờ.
func TestSupervisor_KhongTatMayOan(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	cases := map[string]struct {
		st        uiStatus
		maintFlag bool
		pol       clientPolicy
	}{
		"hội viên đang chơi":      {st: uiStatus{Member: true}, pol: pol},
		"khoá từ quầy, còn khách": {st: uiStatus{Locked: true, Member: true}, pol: pol},
		"nhân viên":               {st: uiStatus{Locked: true, Admin: true}, pol: pol},
		"bảo trì bằng PIN":        {st: uiStatus{Locked: true, Maint: true}, pol: pol},
		"tệp maintenance.flag":    {st: uiStatus{Locked: true}, maintFlag: true, pol: pol},
		"chính sách tắt (0)":      {st: uiStatus{Locked: true}, pol: defaultClientPolicy()},
	}
	for ten, c := range cases {
		s := newUISupervisor(t0)
		s.noteUIRunning(t0, true)
		for i := 2; i <= 3600; i += 2 {
			s.noteStatus(sec(i), c.st)
			s.noteServerOK(sec(i))
			if a := s.decide(sec(i), c.pol, c.maintFlag); a != actNone {
				t.Errorf("%s: giây %d nhận %v, mong không làm gì", ten, i, a)
				break
			}
		}
	}
}

// Giao diện chết thì không biết có ai ngồi máy hay không: quên đồng hồ đi.
func TestSupervisor_GiaoDienChetThiQuenDongHo(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(sec(0), uiStatus{Locked: true})
	s.noteUIRunning(sec(200), false)
	s.noteUIRunning(sec(210), true)
	s.noteServerOK(sec(320))
	s.noteStatus(sec(320), uiStatus{Locked: true})
	if a := s.decide(sec(320), pol, false); a != actNone {
		t.Fatalf("đồng hồ phải tính lại từ lần báo cáo đầu sau khi giao diện lên lại, nhận %v", a)
	}
}

// Ngủ chờ: máy chưa ai đăng nhập từ lúc bật thì cho ngủ, không khởi động lại; thức
// dậy mà vẫn không ai đăng nhập thì đủ thời gian nữa mới ngủ lại.
func TestSupervisor_NguChoMayChuaAiDung(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	pol.IdleAction = "standby"
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	for i := 2; i < 300; i += 2 {
		s.noteStatus(sec(i), uiStatus{Locked: true})
		s.noteServerOK(sec(i))
		if a := s.decide(sec(i), pol, false); a != actNone {
			t.Fatalf("giây %d: chưa đủ 5 phút mà đã %v", i, a)
		}
	}
	s.noteStatus(sec(302), uiStatus{Locked: true})
	s.noteServerOK(sec(302))
	if a := s.decide(sec(302), pol, false); a != actSleep {
		t.Fatalf("đủ 5 phút, máy chưa ai dùng: nhận %v, mong ngủ chờ", a)
	}
	// Ngủ không làm máy "đang khởi động lại": thức dậy vẫn giám sát như thường,
	// và không ra lệnh ngủ dồn dập mỗi hai giây.
	for i := 304; i < 600; i += 2 {
		s.noteStatus(sec(i), uiStatus{Locked: true})
		s.noteServerOK(sec(i))
		if a := s.decide(sec(i), pol, false); a != actNone {
			t.Fatalf("giây %d: vừa cho ngủ ở giây 302 mà đã %v", i, a)
		}
	}
	s.noteStatus(sec(604), uiStatus{Locked: true})
	s.noteServerOK(sec(604))
	if a := s.decide(sec(604), pol, false); a != actSleep {
		t.Fatalf("thêm 5 phút nữa vẫn không ai đăng nhập: nhận %v, mong ngủ lại", a)
	}
}

// Ngủ chờ: máy đã có người dùng thì KHÔNG được cho ngủ — người bấm nút tiếp theo
// sẽ thấy tài khoản và game của khách trước. Phải khởi động lại cho sạch, đúng một lần.
func TestSupervisor_NguChoMayDaDungThiKhoiDongLai(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	pol.IdleAction = "standby"
	for ten, st := range map[string]uiStatus{
		"hội viên":  {Member: true},
		"nhân viên": {Locked: true, Admin: true},
		"bảo trì":   {Locked: true, Maint: true},
	} {
		s := newUISupervisor(t0)
		s.noteUIRunning(t0, true)
		s.noteStatus(sec(0), uiStatus{Locked: true})
		s.noteStatus(sec(60), st)
		s.noteStatus(sec(120), uiStatus{Locked: true}) // người đó thoát
		s.noteServerOK(sec(422))
		s.noteStatus(sec(422), uiStatus{Locked: true})
		if a := s.decide(sec(422), pol, false); a != actIdleRestart {
			t.Errorf("%s: máy đã có người dùng, nhận %v, mong khởi động lại", ten, a)
			continue
		}
		if a := s.decide(sec(424), pol, false); a != actNone {
			t.Errorf("%s: đã ra lệnh khởi động lại rồi thì thôi, nhận %v", ten, a)
		}
	}
}

// noteStatus báo "vừa có người dùng" đúng một lần để dịch vụ ghi dấu ra đĩa; dấu đọc
// lại sau khi dịch vụ khởi động lại (danhDauDaDung) cũng chặn việc cho ngủ.
func TestSupervisor_DauDaDung(t *testing.T) {
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	if s.noteStatus(sec(2), uiStatus{Locked: true}) {
		t.Fatal("màn khoá không ai đăng nhập không phải là đã dùng")
	}
	if !s.noteStatus(sec(4), uiStatus{Member: true}) {
		t.Fatal("lần đầu có hội viên phải báo")
	}
	if s.noteStatus(sec(6), uiStatus{Member: true}) || s.noteStatus(sec(8), uiStatus{Admin: true}) {
		t.Fatal("chỉ báo lần đầu")
	}

	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	pol.IdleAction = "standby"
	s2 := newUISupervisor(t0)
	s2.danhDauDaDung()
	s2.noteUIRunning(t0, true)
	s2.noteStatus(sec(0), uiStatus{Locked: true})
	s2.noteServerOK(sec(302))
	s2.noteStatus(sec(302), uiStatus{Locked: true})
	if a := s2.decide(sec(302), pol, false); a != actIdleRestart {
		t.Fatalf("dấu đã dùng từ trước khi dịch vụ khởi động lại: nhận %v, mong khởi động lại", a)
	}
}

// Ngủ chờ: giao diện mất đi mà bộ giám sát không bảo nó tắt là desktop đã lộ ra —
// coi như đã dùng. Còn bộ giám sát tự bật lại giao diện (treo) thì máy vẫn sạch.
func TestSupervisor_NguChoGiaoDienMat(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	pol.IdleAction = "standby"

	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(sec(2), uiStatus{Locked: true})
	s.noteUIRunning(sec(10), false) // bị tắt từ bên ngoài
	s.noteUIRunning(sec(12), true)
	s.noteStatus(sec(14), uiStatus{Locked: true})
	s.noteServerOK(sec(320))
	s.noteStatus(sec(320), uiStatus{Locked: true})
	if a := s.decide(sec(320), pol, false); a != actIdleRestart {
		t.Fatalf("giao diện bị tắt từ bên ngoài: nhận %v, mong khởi động lại", a)
	}

	s2 := newUISupervisor(t0)
	s2.noteUIRunning(t0, true)
	s2.noteStatus(sec(2), uiStatus{Locked: true})
	if a := s2.decide(sec(20), pol, false); a != actRestartUI { // im quá 15 giây
		t.Fatalf("giao diện im lặng: nhận %v, mong bật lại", a)
	}
	s2.noteUIRunning(sec(21), false) // chính bộ giám sát tắt nó
	s2.noteUIRunning(sec(22), true)
	s2.noteStatus(sec(24), uiStatus{Locked: true})
	s2.noteServerOK(sec(330))
	s2.noteStatus(sec(330), uiStatus{Locked: true})
	if a := s2.decide(sec(330), pol, false); a != actSleep {
		t.Fatalf("bộ giám sát tự bật lại giao diện, máy vẫn sạch: nhận %v, mong ngủ chờ", a)
	}
}

// Ngủ chờ: tệp maintenance.flag từng có mặt là máy đã có người dùng, kể cả khi tệp
// bị xoá trước lúc hết giờ rảnh.
func TestSupervisor_NguChoTepBaoTri(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	pol.IdleAction = "standby"
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(sec(2), uiStatus{Locked: true})
	s.noteServerOK(sec(2))
	if a := s.decide(sec(2), pol, true); a != actNone {
		t.Fatalf("đang bảo trì: nhận %v", a)
	}
	s.noteServerOK(sec(400))
	s.noteStatus(sec(400), uiStatus{Locked: true})
	if a := s.decide(sec(400), pol, false); a != actIdleRestart {
		t.Fatalf("tệp bảo trì đã bị xoá: nhận %v, mong khởi động lại", a)
	}
}

// Ngủ chờ rồi thức dậy (khách bấm nút): đủ thời gian rảnh TÍNH TỪ LÚC THỨC mới ngủ lại.
func TestSupervisor_NguChoThucDayDemLai(t *testing.T) {
	pol := defaultClientPolicy()
	pol.IdleShutdownMinutes = 5
	pol.IdleAction = "standby"
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(sec(2), uiStatus{Locked: true})
	s.noteServerOK(sec(302))
	s.noteStatus(sec(302), uiStatus{Locked: true})
	if a := s.decide(sec(302), pol, false); a != actSleep {
		t.Fatalf("nhận %v, mong ngủ chờ", a)
	}
	// Thức dậy ở giây 500 (đồng hồ thức; khoảng ngủ không tính).
	s.noteResume(sec(500))
	s.noteStatus(sec(500), uiStatus{Locked: true})
	s.noteServerOK(sec(798))
	s.noteStatus(sec(798), uiStatus{Locked: true})
	if a := s.decide(sec(798), pol, false); a != actNone {
		t.Fatalf("mới thức chưa đủ 5 phút mà đã %v", a)
	}
	s.noteServerOK(sec(802))
	s.noteStatus(sec(802), uiStatus{Locked: true})
	if a := s.decide(sec(802), pol, false); a != actSleep {
		t.Fatalf("thức đủ 5 phút vẫn không ai đăng nhập: nhận %v, mong ngủ lại", a)
	}
}

// Khách đang trả tiền bằng QR ở màn hình khoá (giao diện báo QR): không tắt, không ngủ,
// không khởi động lại. Hết giữ thì đếm lại từ đầu rồi vẫn tắt.
func TestSupervisor_DangTraQRThiKhongTatMay(t *testing.T) {
	for _, c := range []struct {
		ten      string
		idle     string
		daDung   bool
		cuoiCung superviseAction
	}{
		{"tắt máy", "shutdown", false, actShutdown},
		{"ngủ chờ", "standby", false, actSleep},
		{"khởi động lại cho sạch", "standby", true, actIdleRestart},
	} {
		t.Run(c.ten, func(t *testing.T) {
			s := newUISupervisor(t0)
			s.daDung = c.daDung
			pol := defaultClientPolicy()
			pol.IdleShutdownMinutes, pol.IdleAction = 5, c.idle
			s.noteUIRunning(t0, true)
			// Khách tới ở phút thứ 4 của lượt đếm, màn QR mở tới phút 16.
			const moQR, hetGiu = 240, 960
			for i := 0; i <= hetGiu+600; i += 2 {
				s.noteServerOK(sec(i))
				s.noteStatus(sec(i), uiStatus{Locked: true, QR: i >= moQR && i < hetGiu})
				a := s.decide(sec(i), pol, false)
				if a == actNone {
					continue
				}
				if i < hetGiu+5*60-2 {
					t.Fatalf("giây %d: %v khi khách còn trả QR hoặc chưa đếm lại đủ 5 phút", i, a)
				}
				if a != c.cuoiCung {
					t.Fatalf("hết giữ: %v, mong %v", a, c.cuoiCung)
				}
				return
			}
			t.Fatal("bỏ màn QR rồi mà máy không bao giờ tắt")
		})
	}
}

// Giao diện treo lặp lại: làm đúng lựa chọn của quán.
func TestSupervisor_TreoLapLaiLamTheoLuaChon(t *testing.T) {
	for chon, want := range map[string]superviseAction{"restart": actTamperReboot, "shutdown": actTamperShutdown} {
		s := newUISupervisor(t0)
		pol := defaultClientPolicy()
		pol.TamperAction = chon
		var a superviseAction
		for lan := 0; lan < 3; lan++ {
			luc := lan * 40
			s.noteUIRunning(sec(luc), true)
			s.noteStatus(sec(luc), uiStatus{Member: true})
			s.noteServerOK(sec(luc))
			a = s.decide(sec(luc+20), pol, false)
		}
		if a != want {
			t.Errorf("chọn %s: treo lần ba ra %v, mong %v", chon, a, want)
		}
	}
}

// choiTroGiaoDien chạy đúng luồng của superviseUI (nhipGiamSat, noteUIRunning, decide,
// noteUILaunched) với một vòng lệnh tắt giao diện sau khi nó sống được songMs, trong
// phut phút. truocDo chạy trước để dựng trạng thái. Trả các hành động và giây xảy ra.
type suKienPhat struct {
	giay int
	act  superviseAction
}

func choiTroGiaoDien(s *uiSupervisor, pol clientPolicy, maint bool, songMs, phut int) (phat []suKienPhat, lanBat int) {
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	const loopMs = 200
	lanCuoi, batLuc, song := -1<<30, 0, true // đang chạy từ trước
	for now := 0; now < phut*60000; {
		if song && now-batLuc >= songMs {
			song = false
		}
		s.noteServerOK(ms(now))
		s.noteUIRunning(ms(now), song)
		launch, cho := nhipGiamSat(song, time.Duration(now-lanCuoi)*time.Millisecond, nil)
		act := actNone
		if !song {
			if launch {
				lanCuoi, batLuc, song = now, now, true
				lanBat++
				act = s.noteUILaunched(ms(now), pol, maint)
			}
		} else {
			if now-batLuc > 1500 {
				s.noteStatus(ms(now), uiStatus{Locked: true})
			}
			act = s.decide(ms(now), pol, maint)
		}
		if act != actNone {
			phat = append(phat, suKienPhat{now / 1000, act})
		}
		now += max(int(cho/time.Millisecond), loopMs)
	}
	return phat, lanBat
}

// S56: hội viên đăng nhập rồi chạy một vòng lệnh tắt giao diện liên tục. Tắt nhanh hay
// chậm đều phải bị phạt, đúng lựa chọn của quán.
func TestSupervisor_TatGiaoDienLienTucThiPhat(t *testing.T) {
	for chon, want := range map[string]superviseAction{"restart": actTamperReboot, "shutdown": actTamperShutdown} {
		for _, songMs := range []int{50, 1000, 3000, 20000} {
			s := newUISupervisor(t0)
			s.noteUIRunning(t0, true)
			s.noteStatus(t0, uiStatus{Member: true})
			pol := defaultClientPolicy()
			pol.TamperAction = chon
			phat, _ := choiTroGiaoDien(s, pol, false, songMs, 5)
			if len(phat) == 0 {
				t.Errorf("chọn %s, tắt sau %d ms: 5 phút không phạt lần nào", chon, songMs)
				continue
			}
			if phat[0].act != want {
				t.Errorf("chọn %s, tắt sau %d ms: %v, mong %v", chon, songMs, phat[0].act, want)
			}
			if gioi := 60 + 5*songMs/1000; phat[0].giay > gioi {
				t.Errorf("tắt sau %d ms: tới giây %d mới phạt, mong trong %d giây", songMs, phat[0].giay, gioi)
			}
		}
	}
}

// Lối thoát: giao diện hỏng ngay từ lúc bật máy (bản lỗi trong image) thì không ai đăng
// nhập được. Không được khởi động lại hay tắt máy mãi; vẫn bật lại giao diện và báo quầy
// đúng một lần.
func TestSupervisor_HongTuLucBatMayThiKhongPhat(t *testing.T) {
	for _, chon := range []string{"restart", "shutdown"} {
		pol := defaultClientPolicy()
		pol.TamperAction, pol.IdleShutdownMinutes = chon, 0

		// Sập liên tục.
		s := newUISupervisor(t0)
		phat, lanBat := choiTroGiaoDien(s, pol, false, 1000, 60)
		if len(phat) != 0 {
			t.Errorf("chọn %s, sập từ lúc bật: %v", chon, phat[0])
		}
		if lanBat < 100 {
			t.Errorf("phải vẫn bật lại giao diện, chỉ bật %d lần trong 60 phút", lanBat)
		}
		cuoi := t0.Add(time.Hour)
		if !s.canBaoHong(cuoi) || s.canBaoHong(cuoi) {
			t.Error("phải báo quầy đúng một lần")
		}

		// Treo liên tục: chạy mà không bao giờ báo cáo.
		s = newUISupervisor(t0)
		for i := 0; i < 1800; i += 2 {
			s.noteServerOK(sec(i))
			s.noteUIRunning(sec(i), true)
			if a := s.decide(sec(i), pol, false); a != actNone && a != actRestartUI {
				t.Fatalf("chọn %s, treo từ lúc bật: giây %d ra %v", chon, i, a)
			}
		}
	}
}

// Những lần giao diện mất đi mà không phải phá hoại: không phạt.
func TestSupervisor_KhongPhatOan(t *testing.T) {
	pol := defaultClientPolicy()
	moi := func(st uiStatus) *uiSupervisor {
		s := newUISupervisor(t0)
		s.noteUIRunning(t0, true)
		s.noteStatus(t0, uiStatus{Member: true})
		s.noteStatus(t0, st)
		return s
	}
	// Kỹ thuật viên (tài khoản quản trị máy trạm, hay nhân viên) tắt đi tắt lại để sửa.
	for ten, st := range map[string]uiStatus{"bảo trì": {Maint: true}, "nhân viên": {Admin: true}} {
		if phat, _ := choiTroGiaoDien(moi(st), pol, false, 3000, 10); len(phat) != 0 {
			t.Errorf("%s: %v", ten, phat[0])
		}
	}
	if phat, _ := choiTroGiaoDien(moi(uiStatus{Member: true}), pol, true, 3000, 10); len(phat) != 0 {
		t.Errorf("có tệp maintenance.flag: %v", phat[0])
	}
	// Khách tắt bốn lần trong năm phút: chưa tới ngưỡng.
	s := moi(uiStatus{Member: true})
	for i := 1; i <= 4; i++ {
		s.noteUIRunning(sec(i*60), false)
		if a := s.noteUILaunched(sec(i*60+1), pol, false); a != actNone {
			t.Fatalf("lần tắt thứ %d: %v", i, a)
		}
		s.noteUIRunning(sec(i*60+2), true)
	}
	// Dịch vụ tự tắt giao diện treo thì lần bật lại không tính thêm vào số lần biến mất.
	s = moi(uiStatus{Member: true})
	for i := 0; i < 10; i++ {
		s.tuTat = true
		if a := s.noteUILaunched(sec(i), pol, false); a != actNone {
			t.Fatalf("dịch vụ tự tắt, lần %d: %v", i, a)
		}
	}
	// Lần bật đầu tiên của lần bật máy không phải một lần biến mất.
	s = newUISupervisor(t0)
	s.noteUILaunched(t0, pol, false)
	if len(s.gone) != 0 {
		t.Error("lần bật đầu tiên bị tính là giao diện biến mất")
	}
}

// Lệnh tắt máy bị huỷ ("shutdown /a"): vòng tắt tiếp thì phạt lần nữa.
func TestSupervisor_HuyLenhTatMayThiPhatLai(t *testing.T) {
	s := newUISupervisor(t0)
	s.noteUIRunning(t0, true)
	s.noteStatus(t0, uiStatus{Member: true})
	if phat, _ := choiTroGiaoDien(s, defaultClientPolicy(), false, 1000, 5); len(phat) < 3 {
		t.Errorf("phạt %d lần trong 5 phút, mong nhiều lần", len(phat))
	}
}
